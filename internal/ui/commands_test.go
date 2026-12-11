//go:build unix

package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/browser"
)

func TestExpandPlaceholdersQuotes(t *testing.T) {
	title := `it's "$(touch PWNED)" ` + "`id`" + ` {file} $HOME`
	script := expandPlaceholders(`printf '%s\n' {title} {url}`, "https://e.test/?a=1&b='2'", title, "/tmp/f")
	dir := t.TempDir()
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := title + "\nhttps://e.test/?a=1&b='2'\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "PWNED")); err == nil {
		t.Error("command substitution in the title ran")
	}
}

// runCmd runs the tea.Cmd and feeds its message back to the model.
func runCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatalf("no command; status %q", m.status)
	}
	mm, _ := m.Update(cmd())
	return mm.(Model)
}

func TestPipeSelection(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	m := keys(visualModel("alpha beta", "gamma"), "v", "v", "e")
	m, _ = press(m, "|")
	if m.inputKind != inputPipe || !strings.Contains(m.input.Prompt, "selection") {
		t.Fatalf("pipe prompt not open: %v %q", m.inputKind, m.input.Prompt)
	}
	m = typeText(m, "cat > "+out+"; echo \"$BOBO_URL\"")
	m, cmd := press(m, "enter")
	if m.visual.active {
		t.Error("selection still active after the pipe")
	}
	if m.cmdRun == nil || !strings.HasPrefix(m.status, "running ") {
		t.Fatalf("not running: %q", m.status)
	}
	m = runCmd(t, m, cmd)
	if m.cmdRun != nil {
		t.Error("command still marked running")
	}
	if got, _ := os.ReadFile(out); string(got) != "alpha" {
		t.Errorf("stdin = %q, want the selection", got)
	}
	if !strings.HasSuffix(m.status, "exit 0 · https://example.org/") || m.statusErr {
		t.Errorf("status = %q err=%v", m.status, m.statusErr)
	}
}

func TestPipeViewTextAndExitStatus(t *testing.T) {
	m := visualModel("one [1]", "two")
	m.cur.res.Links = nil
	m, _ = press(m, "|")
	m = typeText(m, "wc -l; echo oops >&2; exit 3")
	m, cmd := press(m, "enter")
	m = runCmd(t, m, cmd)
	if !strings.Contains(m.status, "exit 3 · oops") || !m.statusErr {
		t.Errorf("status = %q err=%v", m.status, m.statusErr)
	}
}

func TestCommandAsyncAndCancel(t *testing.T) {
	m := visualModel("text")
	m.cfg.Commands = map[int]Command{1: {Name: "slow", Run: "sleep 30 & wait"}}
	m, _ = press(m, "!")
	m, cmd := press(m, "1")
	if cmd == nil || m.cmdRun == nil {
		t.Fatalf("not started: %q", m.status)
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	// Scrolling still works while the command runs.
	m, _ = press(m, "j")
	m, _ = press(m, "!")
	m, again := press(m, "1")
	if again != nil || !strings.Contains(m.status, "still running") {
		t.Errorf("second run: %q", m.status)
	}

	mm, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = mm.(Model)
	select {
	case msg := <-done:
		mm, _ = m.Update(msg)
		m = mm.(Model)
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the command")
	}
	if m.status != "slow: cancelled" || m.cmdRun != nil {
		t.Errorf("status = %q running=%v", m.status, m.cmdRun != nil)
	}
}

func TestCommandFileAndSelectionInput(t *testing.T) {
	dir := t.TempDir()
	m := visualModel("first", "second")
	m.cfg.Commands = map[int]Command{
		2: {Name: "sel", Run: "cat > " + dir + "/sel", Input: InputSelection},
		3: {Name: "file", Run: "cp {file} " + dir + "/copy; ls -l {file} | cut -c1-10; echo {file} > " + dir + "/name", Input: InputNone},
	}
	m, _ = press(m, "!")
	m, cmd := press(m, "2")
	if cmd != nil || !strings.Contains(m.status, "select text with v") {
		t.Fatalf("selection command without a selection: %q", m.status)
	}
	m = keys(m, "V", "!")
	m, cmd = press(m, "2")
	m = runCmd(t, m, cmd)
	if got, _ := os.ReadFile(dir + "/sel"); string(got) != "first" {
		t.Errorf("selection stdin = %q", got)
	}

	m, _ = press(m, "!")
	m, cmd = press(m, "3")
	m = runCmd(t, m, cmd)
	if got, _ := os.ReadFile(dir + "/copy"); string(got) != "first\nsecond" {
		t.Errorf("{file} = %q", got)
	}
	if !strings.Contains(m.status, "-rw-------") {
		t.Errorf("temp file mode: %q", m.status)
	}
	name, _ := os.ReadFile(dir + "/name")
	if _, err := os.Stat(strings.TrimSpace(string(name))); err == nil {
		t.Error("temp file not removed")
	}
}

// pwLoader serves a sign-in form with a prefilled password.
type pwLoader struct{}

func (pwLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	return page(url, `<html><body><p>Sign in to continue reading this page today.</p>
<form><input name="user" value="alice"><input type="password" name="pw" value="hunter2"></form></body></html>`), nil
}

func TestPipeOmitsPasswordValues(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	m := New(Config{Loader: pwLoader{}})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), "https://a.test/")
	m, _ = press(m, "|")
	m = typeText(m, "cat > "+out)
	m, cmd := press(m, "enter")
	runCmd(t, m, cmd)
	got, _ := os.ReadFile(out)
	if !strings.Contains(string(got), "Sign in") {
		t.Fatalf("page text missing: %q", got)
	}
	if strings.Contains(string(got), "hunter2") {
		t.Errorf("password value reached the command: %q", got)
	}
}

func TestCommandHelpAndPrefix(t *testing.T) {
	m := visualModel("x")
	m, _ = press(m, "!")
	if !m.statusErr || !strings.Contains(m.status, "[commands]") {
		t.Errorf("no commands: %q", m.status)
	}
	m.cfg.Commands = map[int]Command{1: {Name: "speak", Run: "piper", Input: InputSelection}, 4: {Run: "$EDITOR {file}", Interactive: true}}
	help := m.commandHelp()
	for _, want := range []string{"!1  speak (selection)", "!4  $EDITOR {file} (text, interactive)"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	m, _ = press(m, "!")
	m, cmd := press(m, "j")
	if cmd != nil || len(m.pendingSeq) > 0 && m.pendingSeq[0] == "!" {
		t.Error("non-digit after ! did not cancel the prefix")
	}
	m, _ = press(m, "!")
	m, cmd = press(m, "5")
	if cmd != nil || !strings.Contains(m.status, "no command 5") {
		t.Errorf("unbound digit: %q", m.status)
	}
	m, _ = press(m, "!")
	if _, cmd = press(m, "4"); cmd == nil {
		t.Error("interactive command gave no exec command")
	}
}

func TestOpener(t *testing.T) {
	t.Setenv("BOBO_OPENER", "")
	m := visualModel("x")
	if _, cmd := press(m, "x"); cmd != nil {
		t.Fatal("opener ran without a setting")
	}
	m, _ = press(m, "x")
	if !strings.Contains(m.status, "BOBO_OPENER") {
		t.Errorf("hint = %q", m.status)
	}
	var got []string
	m.cfg.Opener = "firefox --new-tab"
	m.cfg.StartOpener = func(argv []string) error { got = argv; return nil }
	m, cmd := press(m, "x")
	m = runCmd(t, m, cmd)
	if want := []string{"firefox", "--new-tab", "https://example.org/"}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %q", got)
	}
	if m.status != "opened https://example.org/" {
		t.Errorf("status = %q", m.status)
	}
	t.Setenv("BOBO_OPENER", "xdg-open")
	m.cfg.Opener = ""
	m, cmd = press(m, "x")
	runCmd(t, m, cmd)
	if got[0] != "xdg-open" {
		t.Errorf("env opener: %q", got)
	}
}

func TestStartDetachedRunsCommand(t *testing.T) {
	out := filepath.Join(t.TempDir(), "opened")
	script := filepath.Join(t.TempDir(), "opener.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s' \"$1\" > \""+out+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := StartDetached([]string{script, "https://example.com/"}); err != nil {
		t.Fatalf("StartDetached: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(out)
		if err == nil && string(b) == "https://example.com/" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("opener did not run: %q, %v", b, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
