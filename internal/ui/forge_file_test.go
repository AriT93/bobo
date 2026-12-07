package ui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/browser"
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
