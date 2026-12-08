package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/browser"
	diffdoc "git.turetzky.org/ari/bobo/internal/diff"
	"git.turetzky.org/ari/bobo/internal/forge"
	"git.turetzky.org/ari/bobo/internal/reader"
)

type forgeFileClient struct {
	navForgeClient
	got forge.Ref
}

func (c *forgeFileClient) FileCommits(_ context.Context, r forge.Ref) ([]forge.Commit, error) {
	c.got = r
	return []forge.Commit{{SHA: "0123456789abcdef", Short: "0123456", Subject: "Fix docs", Author: "Ari"}}, nil
}

type recordingLoader struct{ got string }

func (l *recordingLoader) Load(_ context.Context, u string) (*browser.Page, error) {
	l.got = u
	return page(u, "<html><body><p>forge source page</p></body></html>"), nil
}

type redirectingLoader struct{ got string }

func (l *redirectingLoader) Load(_ context.Context, u string) (*browser.Page, error) {
	l.got = u
	return page("https://github.com/user/login", "<html><body><p>Sign in</p></body></html>"), nil
}

func TestOpenPromptLoadsForgeFileURL(t *testing.T) {
	loader := &recordingLoader{}
	m := New(Config{Loader: loader})
	m.width, m.height = 100, 30
	mm, _ := m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	m = mm.(Model)
	for _, r := range "https://github.com/o/r/blob/main/docs/a.md" {
		mm, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = mm.(Model)
	}
	mm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mm.(Model)
	if cmd == nil {
		t.Fatal("open prompt did not start loading")
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if loader.got != "https://github.com/o/r/blob/main/docs/a.md" || m.cur == nil {
		t.Fatalf("loaded %q current=%v", loader.got, m.cur)
	}
}

func TestChangesViewShowsForgeFileHistory(t *testing.T) {
	client := &forgeFileClient{}
	m := New(Config{ForgeClient: client, Mode: reader.Reader})
	m.width, m.height = 100, 30
	m.cur = mustEntry(t, "https://github.com/o/r/blob/main/docs/a.md", "<p>source</p>")
	mm, cmd := m.Update(tea.KeyPressMsg{Code: 'D', Text: "D"})
	m = mm.(Model)
	if cmd == nil {
		t.Fatal("D returned no history command")
	}
	result := cmd()
	if client.got.Ref != "main" || client.got.Path != "docs/a.md" {
		t.Fatalf("FileCommits ref: %+v", client.got)
	}
	mm, _ = m.Update(result)
	m = mm.(Model)
	if m.cur == nil || m.cur.page == nil || !strings.Contains(m.cur.page.HTML, "Fix docs") || !strings.Contains(m.cur.page.HTML, "path=docs%2Fa.md") {
		t.Fatalf("history page not loaded: %#v", m.cur)
	}
}

func TestChangesViewUsesRequestedForgeURLAfterLoginRedirect(t *testing.T) {
	loader := &redirectingLoader{}
	client := &forgeFileClient{}
	m := New(Config{Loader: loader, ForgeClient: client, Mode: reader.Reader})
	m.width, m.height = 100, 30
	requested := "https://github.com/o/r/blob/main/docs/a.md"
	mm, cmd := m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	m = mm.(Model)
	for _, r := range requested {
		mm, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = mm.(Model)
	}
	mm, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mm.(Model)
	if cmd == nil {
		t.Fatal("open prompt did not start loading")
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if m.cur == nil || m.cur.url != "https://github.com/user/login" || m.cur.requested != requested {
		t.Fatalf("redirect entry: %#v", m.cur)
	}
	mm, cmd = m.Update(tea.KeyPressMsg{Code: 'D', Text: "D"})
	m = mm.(Model)
	if cmd == nil {
		t.Fatalf("D did not start forge history: %q", m.status)
	}
	cmd()
	if client.got.Ref != "main" || client.got.Path != "docs/a.md" {
		t.Fatalf("FileCommits ref: %+v", client.got)
	}
}

func TestStdinPipeLoadsAfterSlowAndTricklingWrites(t *testing.T) {
	lines := []string{"diff --git a/out.txt b/out.txt", "index 1111111..2222222 100644", "--- a/out.txt", "+++ b/out.txt", "@@ -1,158 +1,158 @@", "-old", "+new"}
	for i := 1; i <= 157; i++ {
		lines = append(lines, fmt.Sprintf(" line %03d", i))
	}
	if _, err := diffdoc.Parse([]byte(strings.Join(lines, "\n") + "\n")); err != nil {
		t.Fatalf("invalid test diff: %v", err)
	}
	for _, tc := range []struct {
		name  string
		first int
		delay time.Duration
	}{{"slow start", 0, 100 * time.Millisecond}, {"trickle", 20, 10 * time.Millisecond}} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			m := New(Config{StdinReader: r, StdinDir: dir})
			m.width, m.height = 100, 20
			if screen := m.View().Content; !strings.Contains(screen, "reading from stdin…") {
				t.Fatalf("initial screen lacks loading page: %s", screen)
			}
			read := m.readStdin()
			go func() {
				for i := 0; i < tc.first; i++ {
					_, _ = fmt.Fprintln(w, lines[i])
				}
				time.Sleep(tc.delay)
				for i := tc.first; i < len(lines); i++ {
					_, _ = fmt.Fprintln(w, lines[i])
					if tc.name == "trickle" {
						time.Sleep(tc.delay)
					}
				}
				_ = w.Close()
			}()
			readMsg := read()
			mm, load := m.Update(readMsg)
			m = mm.(Model)
			if load == nil {
				t.Fatal("stdin document did not start loading")
			}
			loaded := load()
			mm, _ = m.Update(loaded)
			m = mm.(Model)
			if m.cur == nil || m.cur.page == nil || m.cur.page.Doc.Diff == nil || len(m.cur.page.Doc.Diff.Files) != 1 || len(m.cur.page.Doc.Diff.Files[0].Hunks[0].Lines) != 159 || m.cur.page.Doc.Diff.Files[0].Hunks[0].Lines[158].Text != "line 157" {
				got := 0
				last := ""
				if m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Diff != nil && len(m.cur.page.Doc.Diff.Files) > 0 && len(m.cur.page.Doc.Diff.Files[0].Hunks) > 0 {
					ls := m.cur.page.Doc.Diff.Files[0].Hunks[0].Lines
					got = len(ls)
					if got > 0 {
						last = ls[len(ls)-1].Text
					}
				}
				t.Fatalf("document was truncated: kind=%v info=%+v lines=%d last=%q status=%q", m.cur.page.Doc.Kind, m.cur.page.Doc, got, last, m.status)
			}
			_ = r.Close()
		})
	}
}

func TestIdleStdinPipeCanBeCancelled(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	m := New(Config{StdinReader: r, StdinDir: t.TempDir()})
	m.width, m.height = 100, 20
	read := m.readStdin()
	done := make(chan tea.Msg, 1)
	go func() { done <- read() }()
	mm, _ := m.Update(key("esc"))
	m = mm.(Model)
	if m.loading || m.status != "cancelled" {
		t.Fatalf("cancel state: loading=%v status=%q", m.loading, m.status)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("closing stdin did not unblock reader")
	}
	_ = w.Close()
}
