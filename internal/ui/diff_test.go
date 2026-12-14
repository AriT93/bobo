package ui

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

func diffTestModel(t *testing.T, width int) Model {
	t.Helper()
	body := []byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\ndiff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n-before\n+after\n")
	html, info, err := docs.Load(docs.Diff, body, &url.URL{Scheme: "file", Path: "stdin.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := reader.ParseDocument(html, "file:///stdin.diff", "stdin", info)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Config{MaxWidth: width})
	m.width = width
	m.height = 24
	m.layout()
	m.cur = &entry{parsed: p, res: p.Render(reader.Reader, width, false), mode: reader.Reader, url: "file:///stdin.diff"}
	m.refresh()
	return m
}

func TestDiffKeys(t *testing.T) {
	m := diffTestModel(t, 160)
	m, _ = sendFollowKey(m, tea.KeyPressMsg{Code: 'F', Text: "F"})
	if m.inputKind != inputDiffFiles {
		t.Fatal("F did not open file picker")
	}
	if len(m.followMatches()) != 2 {
		t.Fatalf("file picker did not restrict the list: %#v", m.followMatches())
	}
	m.input.SetValue("b.go")
	matches := m.followMatches()
	if len(matches) != 1 || matches[0].Text != "b.go" {
		t.Fatalf("file filter: %#v", matches)
	}
	m.closeFollow()
	m.diffUnified = false
	m = diffKey(m, 's')
	if !m.diffUnified {
		t.Fatal("s did not toggle to unified")
	}
	m = diffKey(m, 'W')
	if !m.diffHideWhitespace {
		t.Fatal("W did not toggle whitespace filtering")
	}
	m = diffTestModel(t, 100)
	m = diffKey(m, 's')
	if m.diffUnified || m.status != "split view needs at least 140 columns" {
		t.Fatalf("narrow split request: unified=%v status=%q", m.diffUnified, m.status)
	}
}

func diffKey(m Model, key rune) Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
	return next.(Model)
}

func TestDiffHunkJumpKey(t *testing.T) {
	m := diffTestModel(t, 100)
	m = diffKey(m, '}')
	if m.vp.YOffset() == 0 {
		t.Fatal("} did not jump to a hunk")
	}
	m = diffTestModel(t, 100)
	m.bracketKey = "]"
	m.bracketUntil = time.Now().Add(time.Second)
	m = diffKey(m, ']')
	if m.vp.YOffset() == 0 {
		t.Fatal("]] did not jump to a file")
	}
}

func TestDiffPageScrollingKeys(t *testing.T) {
	body := "diff --git a/long.go b/long.go\n--- a/long.go\n+++ b/long.go\n@@ -1,80 +1,80 @@\n"
	for i := 1; i <= 80; i++ {
		body += fmt.Sprintf(" line %d\n", i)
	}
	m := diffTestModel(t, 100)
	html, info, err := docs.Load(docs.Diff, []byte(body), &url.URL{Scheme: "file", Path: "long.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := reader.ParseDocument(html, "file:///long.diff", "long", info)
	if err != nil {
		t.Fatal(err)
	}
	m.cur = &entry{parsed: p, res: p.Render(reader.Reader, 100, false), mode: reader.Reader, url: "file:///long.diff"}
	m.refresh()
	m = diffKey(m, 'G')
	if m.vp.YOffset() == 0 {
		t.Fatal("G did not scroll to the bottom")
	}
	m = diffKey(m, 'g')
	if m.vp.YOffset() != 0 {
		t.Fatalf("g offset = %d", m.vp.YOffset())
	}
	m = diffKey(m, ' ')
	if m.vp.YOffset() == 0 {
		t.Fatal("space did not page down")
	}
}

func TestDiffLinkSelectionUsesFilePath(t *testing.T) {
	m := diffTestModel(t, 100)
	if len(m.cur.res.Links) == 0 {
		t.Fatal("diff has no file links")
	}
	m.selectLink(1)
	if strings.Contains(m.status, "bobo-diff-") {
		t.Fatalf("internal link target in status: %q", m.status)
	}
	if got := m.yankTarget(); strings.Contains(got, "bobo-diff-") || !strings.Contains(got, ".go") {
		t.Fatalf("copy target = %q", got)
	}
}
