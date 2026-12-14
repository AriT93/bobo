package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/export"
)

func inboxEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BOBO_INBOX", "")
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_EMACSCLIENT", "")
	t.Setenv("TMUX", "")
	return dir
}

func TestVisualAppendInbox(t *testing.T) {
	dir := inboxEnv(t)
	m := keys(visualModel("* hello", "world"), "V", "j")
	m, cmd := pressSeq(m, ",", "o", "i")
	if cmd == nil {
		t.Fatal("a returned no command")
	}
	if m.visual.active {
		t.Fatal("visual mode still active")
	}
	msg := cmd().(inboxMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	mm, _ := m.Update(msg)
	m = mm.(Model)
	path := filepath.Join(dir, "inbox.org")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.HasPrefix(got, export.InboxHeader+"\n* Title\n:PROPERTIES:\n:ROAM_REFS: https://example.org/\n:CAPTURED: [") {
		t.Fatalf("inbox:\n%s", got)
	}
	// The quote matches what Y puts on the clipboard.
	_, ycmd := press(keys(visualModel("* hello", "world"), "V", "j"), "Y")
	clip := tea.SetClipboard(export.OrgQuote("* hello\nworld", "https://example.org/", "Title"))()
	if !reflect.DeepEqual(ycmd(), clip) {
		t.Fatal("Y clipboard differs from OrgQuote")
	}
	if !strings.HasSuffix(got, ":END:\n#+begin_quote\n,* hello\nworld\n#+end_quote\n[[https://example.org/][Title]]\n") {
		t.Fatalf("inbox:\n%s", got)
	}
	want := regexp.MustCompile(`^appended \d+ chars to inbox\.org$`)
	if !want.MatchString(m.status) {
		t.Fatalf("status %q", m.status)
	}
	if !strings.Contains(m.status, "appended "+strconv.Itoa(len([]rune(strings.TrimPrefix(got, export.InboxHeader))))+" chars") {
		t.Fatalf("status %q counts the wrong text", m.status)
	}
}

func TestInboxPathPrecedence(t *testing.T) {
	dir := inboxEnv(t)
	m := New(Config{})
	if got, want := m.inboxPath(), filepath.Join(dir, "inbox.org"); got != want {
		t.Fatalf("default %q want %q", got, want)
	}
	t.Setenv("BOBO_INBOX", "/env/inbox.org")
	if got := m.inboxPath(); got != "/env/inbox.org" {
		t.Fatalf("env %q", got)
	}
	m = New(Config{Inbox: "/cfg/inbox.org"})
	if got := m.inboxPath(); got != "/cfg/inbox.org" {
		t.Fatalf("config %q", got)
	}
}

func TestVisualAppendInboxViaEmacs(t *testing.T) {
	dir := inboxEnv(t)
	path := filepath.Join(dir, "notes", "in.org")
	fake := &fakeRunner{}
	m := visualModel("quote me")
	m.cfg.Inbox = path
	m.cfg.InboxViaEmacs = true
	m.cfg.EmacsClient = "emacsclient -s deck"
	m.cfg.RunClient = fake.run
	m, cmd := pressSeq(keys(m, "V"), ",", "o", "i")
	msg := cmd().(inboxMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("client ran %d times", len(fake.calls))
	}
	argv := fake.calls[0]
	if !reflect.DeepEqual(argv[:4], []string{"emacsclient", "-s", "deck", "--eval"}) || len(argv) != 5 {
		t.Fatalf("argv %q", argv)
	}
	if !strings.Contains(argv[4], `(find-file-noselect "`+path+`")`) || !strings.Contains(argv[4], "quote me") {
		t.Fatalf("eval %s", argv[4])
	}
	// bobo creates the file with its header; Emacs does the append.
	b, err := os.ReadFile(path)
	if err != nil || string(b) != export.InboxHeader {
		t.Fatalf("%q %v", b, err)
	}
}

func TestVisualAppendInboxViaEmacsNeedsClient(t *testing.T) {
	dir := inboxEnv(t)
	fake := &fakeRunner{}
	m := visualModel("quote me")
	m.cfg.InboxViaEmacs = true
	m.cfg.RunClient = fake.run
	_, cmd := pressSeq(keys(m, "V"), ",", "o", "i")
	if msg := cmd().(inboxMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
	if len(fake.calls) != 0 {
		t.Fatal("client ran without BOBO_EMACSCLIENT")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "inbox.org")); !strings.Contains(string(b), "quote me") {
		t.Fatalf("%q", b)
	}
}

func TestVisualAppendInboxError(t *testing.T) {
	dir := inboxEnv(t)
	blocker := filepath.Join(dir, "file")
	os.WriteFile(blocker, nil, 0600)
	m := visualModel("x")
	m.cfg.Inbox = filepath.Join(blocker, "inbox.org")
	m, cmd := pressSeq(keys(m, "V"), ",", "o", "i")
	mm, _ := m.Update(cmd())
	m = mm.(Model)
	if !strings.HasPrefix(m.status, "inbox append failed: ") {
		t.Fatalf("status %q", m.status)
	}
}
