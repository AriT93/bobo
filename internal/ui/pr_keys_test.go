package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/forge"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

type navForgeClient struct {
	last    forge.Ref
	commits []forge.Commit
	diff    []byte
}

func (c *navForgeClient) PR(context.Context, forge.Ref) (*forge.PR, error) {
	return &forge.PR{Title: "PR", State: "open", Author: "A", Base: forge.Branch{Ref: "main"}, Head: forge.Branch{Ref: "topic"}}, nil
}
func (c *navForgeClient) Commits(_ context.Context, r forge.Ref) ([]forge.Commit, error) {
	return c.commits, nil
}
func (c *navForgeClient) FileCommits(context.Context, forge.Ref) ([]forge.Commit, error) {
	return nil, nil
}
func (c *navForgeClient) Versions(context.Context, forge.Ref) ([]forge.Version, error) {
	return nil, nil
}
func (c *navForgeClient) Diff(_ context.Context, r forge.Ref) ([]byte, error) {
	c.last = r
	return c.diff, nil
}
func (c *navForgeClient) DiffRange(context.Context, forge.Ref, string, string) ([]byte, error) {
	return c.diff, nil
}
func (c *navForgeClient) WebURL(r forge.Ref) string { return "https://github.com/o/r/pull/3" }

func TestPRCommitNavigationBoundsAndPicker(t *testing.T) {
	m := New(Config{})
	m.width = 90
	m.height = 20
	m.cur = mustEntry(t, "https://github.com/o/r/pull/3", "<h1>PR</h1>")
	m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
	m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{CommitIndex: -1, Commits: []docs.CommitNav{{URL: "https://github.com/o/r/pull/3/commits/aaaaaaa", Label: "aaaaaaa first"}, {URL: "https://github.com/o/r/pull/3/commits/bbbbbbb", Label: "bbbbbbb second"}}, Versions: []docs.CommitNav{{URL: "https://github.com/o/r/pull/3/files/old..HEAD", Label: "Since version 1"}}}}}
	mm, cmd := m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = mm.(Model)
	if cmd == nil || len(m.followMatches()) != 4 || m.followMatches()[0].Text != "All changes" || m.followMatches()[3].Text != "Since version 1" {
		t.Fatalf("picker: kind=%v prompt=%q page=%v cmd=%v matches=%+v", m.inputKind, m.input.Prompt, m.cur.page != nil, cmd, m.followMatches())
	}
	m.closeFollow()
	m.cur.page.Doc.Meta.CommitIndex = 1
	mm, cmd = m.Update(tea.KeyPressMsg{Code: 'J', Text: "J"})
	m = mm.(Model)
	if cmd != nil || m.status != "last commit" {
		t.Fatalf("last J: cmd=%v status=%q", cmd, m.status)
	}
	m.cur.page.Doc.Meta.CommitIndex = 0
	mm, cmd = m.Update(tea.KeyPressMsg{Code: 'K', Text: "K"})
	m = mm.(Model)
	if cmd != nil || m.status != "first page" {
		t.Fatalf("first K: cmd=%v status=%q", cmd, m.status)
	}
}

func TestPRCommitNavigationOpensFirstAndLast(t *testing.T) {
	client := &navForgeClient{commits: []forge.Commit{{SHA: "aaaaaaa", Short: "aaaaaaa", Subject: "First"}, {SHA: "bbbbbbb", Short: "bbbbbbb", Subject: "Last"}}, diff: []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n")}
	for _, tc := range []struct{ key, want string }{{"J", "aaaaaaa"}} {
		m := New(Config{ForgeClient: client})
		m.width = 90
		m.height = 20
		m.cur = mustEntry(t, "https://github.com/o/r/pull/3", "<h1>PR</h1>")
		m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
		m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{CommitIndex: -1, OverviewURL: "https://github.com/o/r/pull/3", Commits: []docs.CommitNav{{URL: "https://github.com/o/r/pull/3/commits/aaaaaaa"}, {URL: "https://github.com/o/r/pull/3/commits/bbbbbbb"}}}}}
		_, cmd := m.updateKey(tea.KeyPressMsg{Code: rune(tc.key[0]), Text: tc.key})
		if cmd == nil {
			t.Fatalf("%s returned no command", tc.key)
		}
		loaded, ok := cmd().(loadedMsg)
		if !ok || loaded.err != nil || loaded.entry == nil {
			t.Fatalf("%s load: %#v", tc.key, loaded)
		}
		ref, _ := forge.ParseURL(loaded.entry.url)
		if ref.SHA != tc.want {
			t.Fatalf("%s opened %s, want %s", tc.key, ref.SHA, tc.want)
		}
	}
}

func TestCommitNavigationLinearSequenceWithSingleCommit(t *testing.T) {
	const overview = "https://github.com/charmbracelet/bubbletea/pull/1"
	const commitURL = overview + "/commits/abc1234"
	client := &navForgeClient{commits: []forge.Commit{{SHA: "abc1234", Short: "abc1234", Subject: "First"}}, diff: []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n")}
	m := New(Config{ForgeClient: client})
	m.width, m.height = 90, 20
	m.cur = mustEntry(t, commitURL, "<h1>Commit 1/1</h1>")
	m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
	m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{CommitIndex: 0, OverviewURL: overview, Commits: []docs.CommitNav{{URL: commitURL, Label: "abc1234 First"}}}}}
	_, cmd := m.updateKey(tea.KeyPressMsg{Code: 'K', Text: "K"})
	if cmd == nil {
		t.Fatal("K on first commit should load the overview")
	}
	loaded, ok := cmd().(loadedMsg)
	if !ok || loaded.err != nil || loaded.entry == nil || loaded.entry.url != overview {
		t.Fatalf("K on first commit loaded %#v", loaded)
	}
	m.cur = mustEntry(t, overview, "<h1>PR</h1>")
	m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
	m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{CommitIndex: -1, OverviewURL: overview, Commits: []docs.CommitNav{{URL: commitURL, Label: "abc1234 First"}}}}}
	mm, cmd := m.updateKey(tea.KeyPressMsg{Code: 'K', Text: "K"})
	m = mm.(Model)
	if cmd != nil || m.status != "first page" {
		t.Fatalf("K on overview: cmd=%v status=%q", cmd, m.status)
	}
	_, cmd = m.updateKey(tea.KeyPressMsg{Code: 'J', Text: "J"})
	if cmd == nil {
		t.Fatal("J on overview should open commit 1")
	}
	loaded, ok = cmd().(loadedMsg)
	if !ok || loaded.err != nil || loaded.entry == nil || loaded.entry.url != commitURL {
		t.Fatalf("J on overview loaded %#v", loaded)
	}
	m.cur = mustEntry(t, commitURL, "<h1>Commit 1/1</h1>")
	m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
	m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{CommitIndex: 0, OverviewURL: overview, Commits: []docs.CommitNav{{URL: commitURL, Label: "abc1234 First"}}}}}
	mm, cmd = m.updateKey(tea.KeyPressMsg{Code: 'J', Text: "J"})
	m = mm.(Model)
	if cmd != nil || m.status != "last commit" {
		t.Fatalf("J on last commit: cmd=%v status=%q", cmd, m.status)
	}
}

func TestReviewHandoffUsesWebOpenerWhenGHUnavailable(t *testing.T) {
	var got []string
	m := New(Config{Opener: "browser", LookPath: func(string) (string, error) { return "", errors.New("missing") }, StartOpener: func(argv []string) error { got = argv; return nil }})
	m.cur = mustEntry(t, "https://git.example.org/o/r/pulls/9", "<h1>PR</h1>")
	cmd := m.reviewHandoff()
	if cmd == nil {
		t.Fatal("no opener command")
	}
	_ = cmd()
	if len(got) != 2 || got[1] != "https://git.example.org/o/r/pulls/9/files" {
		t.Fatalf("opener argv=%v", got)
	}
	m.cur = mustEntry(t, "https://example.org/", "<p>page</p>")
	if cmd := m.reviewHandoff(); cmd != nil || !strings.Contains(m.status, "not a pull request") {
		t.Fatalf("non PR: cmd=%v status=%q", cmd, m.status)
	}
}

func TestReviewHandoffUsesGHForGitHubEnterprise(t *testing.T) {
	var argv []string
	m := New(Config{Forge: forge.Config{Hosts: map[string]forge.HostConfig{"ghe.example.org": {Type: "github"}}}, LookPath: func(string) (string, error) { return "/fake/gh", nil }, ReviewCommand: func(a []string) tea.Cmd { argv = a; return func() tea.Msg { return nil } }})
	m.cur = mustEntry(t, "https://ghe.example.org/team/repo/pull/18", "<h1>PR</h1>")
	if cmd := m.reviewHandoff(); cmd == nil {
		t.Fatal("no gh command")
	}
	if len(argv) != 6 || argv[1] != "pr" || argv[2] != "review" || argv[3] != "18" || argv[5] != "ghe.example.org/team/repo" {
		t.Fatalf("gh argv=%v", argv)
	}
}

func TestForgeWebToggleUsesForgeURL(t *testing.T) {
	raw := "https://github.com/o/r/pull/4"
	web, ok := toggleForgeURL(raw)
	if !ok || web != "https://github.com/o/r/pull/4#bobo-web" {
		t.Fatalf("web toggle = %q %v", web, ok)
	}
	back, ok := toggleForgeURL(web)
	if !ok || back != raw {
		t.Fatalf("reader toggle = %q %v", back, ok)
	}
	if _, ok := toggleForgeURL("https://example.org"); ok {
		t.Fatal("ordinary URL toggled")
	}
}

func prDiffKeyModel(t *testing.T) Model {
	t.Helper()
	m := diffTestModel(t, 160)
	const overview = "https://github.com/o/r/pull/3"
	m.cur.url = overview
	m.cur.page = &browser.Page{Doc: docs.Info{Kind: docs.Diff, Meta: docs.Meta{
		PR:          &docs.PRMeta{URL: overview},
		OverviewURL: overview,
		CommitIndex: -1,
		Commits: []docs.CommitNav{
			{URL: overview + "/commits/aaaaaaa", Label: "First"},
			{URL: overview + "/commits/bbbbbbb", Label: "Second"},
		},
	}}}
	return m
}
