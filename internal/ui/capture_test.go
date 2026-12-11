package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/reader"
)

// fakeRunner records each argv it is asked to run. It never starts a
// process, so these tests do not need Emacs.
type fakeRunner struct {
	calls [][]string
	err   error
}

func (f *fakeRunner) run(_ context.Context, argv []string) error {
	f.calls = append(f.calls, append([]string(nil), argv...))
	return f.err
}

// captureModel returns a model with a loaded page and the given runner.
func captureModel(t *testing.T, run Runner) Model {
	t.Helper()
	m := New(Config{RunClient: run})
	parsed, err := reader.Parse(`<p>Captured body</p>`, "https://example.org/a", "Title")
	if err != nil {
		t.Fatal(err)
	}
	m.cur = &entry{url: "https://example.org/a", parsed: parsed, mode: reader.Page}
	return m
}

func TestCaptureKeyRunsClientOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_EMACSCLIENT", "emacsclient -s deck")
	fake := &fakeRunner{}
	m, cmd := press(captureModel(t, fake.run), "C")
	if cmd == nil {
		t.Fatal("C returned no command")
	}
	if len(fake.calls) != 0 {
		t.Fatal("the client ran during Update; it must run in the command")
	}
	msg := cmd().(capturedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("client ran %d times, want 1", len(fake.calls))
	}
	want := []string{"emacsclient", "-s", "deck", "-n", msg.path}
	if !reflect.DeepEqual(fake.calls[0], want) {
		t.Fatalf("argv %q, want %q", fake.calls[0], want)
	}
	if filepath.Dir(msg.path) != dir {
		t.Fatalf("saved to %s, want under %s", msg.path, dir)
	}
	data, err := os.ReadFile(msg.path)
	if err != nil || !strings.Contains(string(data), "Captured body") {
		t.Fatalf("saved file %q: %v", data, err)
	}
	mm, _ := m.Update(msg)
	got := mm.(Model)
	if got.statusErr || got.status != "sent to Emacs: "+msg.path {
		t.Fatalf("status %q err=%v", got.status, got.statusErr)
	}
}

func TestCaptureKeyClientFailureStatus(t *testing.T) {
	t.Setenv("BOBO_EXPORT_DIR", t.TempDir())
	t.Setenv("BOBO_EMACSCLIENT", "emacsclient")
	fake := &fakeRunner{err: errors.New("exit status 1: no server")}
	_, cmd := press(captureModel(t, fake.run), "C")
	msg := cmd().(capturedMsg)
	mm, _ := captureModel(t, fake.run).Update(msg)
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, "no server") || !strings.Contains(got.status, msg.path) {
		t.Fatalf("status %q err=%v", got.status, got.statusErr)
	}
	if _, err := os.Stat(msg.path); err != nil {
		t.Fatalf("saved file missing after client failure: %v", err)
	}
}

func TestCaptureKeyUnsetExplainsAndDoesNotExport(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_EMACSCLIENT", "   ")
	fake := &fakeRunner{}
	m, cmd := press(captureModel(t, fake.run), "C")
	if cmd != nil {
		t.Fatal("unset variable returned a command")
	}
	if !m.statusErr || !strings.Contains(m.status, "BOBO_EMACSCLIENT") {
		t.Fatalf("status %q err=%v", m.status, m.statusErr)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 || len(fake.calls) != 0 {
		t.Fatalf("exported %d files, ran client %d times", len(entries), len(fake.calls))
	}
}

// TestCaptureKeyRealExecNoShell runs the default runner against a fake
// client script. The path holds spaces, ';' and '$()', so any shell
// evaluation would change it or run the command.
func TestCaptureKeyRealExecNoShell(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a b; c$(echo x)")
	rec := filepath.Join(root, "argv.txt")
	script := filepath.Join(root, "fake-emacsclient")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + rec + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_EMACSCLIENT", script+" -s deck")
	m, cmd := press(captureModel(t, nil), "C")
	msg := cmd().(capturedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("client did not run: %v", err)
	}
	want := "-s\ndeck\n-n\n" + msg.path + "\n"
	if string(got) != want {
		t.Fatalf("argv lines %q, want %q", got, want)
	}
	mm, _ := m.Update(msg)
	if mm.(Model).statusErr {
		t.Fatalf("status %q", mm.(Model).status)
	}
}

func TestCaptureKeyRealExecFailures(t *testing.T) {
	t.Setenv("BOBO_EXPORT_DIR", t.TempDir())
	root := t.TempDir()
	script := filepath.Join(root, "failing-emacsclient")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'no server' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"nonzero exit":   script,
		"missing binary": filepath.Join(root, "no-such-emacsclient"),
	}
	for name, client := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("BOBO_EMACSCLIENT", client)
			m, cmd := press(captureModel(t, nil), "C")
			msg := cmd().(capturedMsg)
			if msg.err == nil {
				t.Fatal("client failure not reported")
			}
			mm, _ := m.Update(msg)
			got := mm.(Model)
			if !got.statusErr || !strings.Contains(got.status, "saved ") {
				t.Fatalf("status %q err=%v", got.status, got.statusErr)
			}
		})
	}
}

func TestCaptureArgv(t *testing.T) {
	fake := &fakeRunner{}
	if err := Capture(fake.run, ClientArgv("  emacsclient   -s  deck "), "/x y;z"); err != nil {
		t.Fatal(err)
	}
	want := []string{"emacsclient", "-s", "deck", "-n", "/x y;z"}
	if len(fake.calls) != 1 || !reflect.DeepEqual(fake.calls[0], want) {
		t.Fatalf("calls %q, want %q", fake.calls, want)
	}
	if err := Capture(fake.run, nil, "/x"); err == nil || len(fake.calls) != 1 {
		t.Fatalf("empty client: err %v, calls %d", err, len(fake.calls))
	}
}

func TestOrgProtocolURLEncoding(t *testing.T) {
	for _, tc := range []struct{ in, want string }{{"a b", "a%20b"}, {"&=#?+", "%26%3D%23%3F%2B"}, {"café", "caf%C3%A9"}, {"a\nb", "a%0Ab"}} {
		if got := OrgProtocolURL("roam-ref", "r", tc.in, "", "", false); !strings.Contains(got, "ref="+tc.want) {
			t.Errorf("%q: %s", tc.in, got)
		}
	}
	got := OrgProtocolURL("capture", "r", "https://x/?a=b", "a & b", "line1\nline2", true)
	want := "org-protocol://capture?template=r&url=https%3A%2F%2Fx%2F%3Fa%3Db&title=a%20%26%20b&body=line1%0Aline2"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestOrgProtocolKeysRunExpectedArgv(t *testing.T) {
	for _, protocol := range []string{"roam-ref", "capture"} {
		t.Run(protocol, func(t *testing.T) {
			fake := &fakeRunner{}
			m := captureModel(t, fake.run)
			m.cfg.OrgProtocol = protocol
			m.cfg.OrgProtocolTemplate = "x"
			m.cur.res = m.cur.parsed.Render(reader.Reader, 80, false)
			m.cfg.EmacsClient = "emacsclient -s deck"
			m, _ = press(m, "g")
			t.Logf("after g prefix=%v visual=%+v status=%q", len(m.pendingSeq) > 0 && m.pendingSeq[0] == "g", m.visual, m.status)
			m, cmd := press(m, "c")
			if cmd == nil {
				t.Fatal("gc produced no command")
			}
			msg := cmd().(orgProtocolMsg)
			wantURL := OrgProtocolURL(protocol, "x", "https://example.org/a", "Title", "", false)
			want := []string{"emacsclient", "-s", "deck", "-n", wantURL}
			if msg.err != nil || len(fake.calls) != 1 || !reflect.DeepEqual(fake.calls[0], want) {
				t.Fatalf("msg=%+v calls=%q want=%q", msg, fake.calls, want)
			}
			m = captureModel(t, fake.run)
			m.cfg.OrgProtocol = protocol
			m.cfg.OrgProtocolTemplate = "x"
			m.cur.res = m.cur.parsed.Render(reader.Reader, 80, false)
			m.cfg.EmacsClient = "emacsclient -s deck"
			m.visual = visualSelection{active: true, selecting: true, anchor: textPoint{0, 0}, cursor: textPoint{0, 7}}
			m, cmd = press(m, "c")
			if cmd == nil {
				t.Fatal("visual c produced no command")
			}
			msg = cmd().(orgProtocolMsg)
			wantURL = OrgProtocolURL(protocol, "x", "https://example.org/a", "Title", "Captured", true)
			want = []string{"emacsclient", "-s", "deck", "-n", wantURL}
			if msg.err != nil || !reflect.DeepEqual(fake.calls[1], want) {
				t.Fatalf("visual argv=%q want=%q err=%v", fake.calls[1], want, msg.err)
			}
		})
	}
}

func TestOrgProtocolRejectsNonWeb(t *testing.T) {
	fake := &fakeRunner{}
	m := captureModel(t, fake.run)
	m.cur.url = "home:"
	m, _ = press(m, "g")
	m, _ = press(m, "c")
	if !m.statusErr || !strings.Contains(m.status, "needs a web page") || len(fake.calls) != 0 {
		t.Fatalf("status=%q calls=%v", m.status, fake.calls)
	}
}
