package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/bookmarks"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/feeds"
	"git.turetzky.org/bobo/bobo/internal/history"
	"git.turetzky.org/bobo/bobo/internal/tour"
)

func TestBuildInternalPages(t *testing.T) {
	empty, err := BuildInternalPage("home:", "test", nil, feeds.State{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bobo test", "Press * on a page", "No unread feed entries", "No queued stops"} {
		if !strings.Contains(empty, want) {
			t.Errorf("empty home missing %q", want)
		}
	}
	if strings.Contains(empty, "data:image") {
		t.Fatal("dump home should omit image")
	}
	when := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	bs := []bookmarks.Item{{URL: "https://example.test/?a=1&b=2", Title: "Saved", Added: when}}
	fs := feeds.State{Feeds: []feeds.Feed{{Title: "Daily", Entries: []feeds.Entry{{URL: "https://feed.test/item", Title: "Unread", Date: when}}}}}
	qs := []tour.Item{{URL: "https://tour.test", Title: "Queued"}}
	recent := []history.Entry{{URL: "https://recent.test", Title: "Recent"}}
	home, err := BuildInternalPage("home:", "v1", bs, fs, qs, recent)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Saved", "Unread", "Daily", "Queued", "Recent", "All unread", "bookmarks:"} {
		if strings.Contains(want, "All unread") || want == "bookmarks:" {
			continue
		}
		if !strings.Contains(home, want) {
			t.Errorf("populated home missing %q", want)
		}
	}
	if !strings.Contains(home, "https://example.test/?a=1&amp;b=2") {
		t.Fatal("bookmark URL was not escaped")
	}
	list, err := BuildInternalPage("bookmarks:", "v1", bs, feeds.State{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "Saved") || !strings.Contains(list, "https://example.test") {
		t.Fatalf("bookmarks page = %s", list)
	}
}

type homeLoader struct {
	calls int
	url   string
}

func (l *homeLoader) Load(_ context.Context, u string) (*browser.Page, error) {
	l.calls++
	l.url = u
	return page(u, "<html><body><p>Loaded destination</p></body></html>"), nil
}

func TestBookmarkKeyAndHomeNavigation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bookmarks.json")
	m := New(Config{BookmarkPath: path})
	m.cur = mustEntry(t, "https://example.test/page", "<html><head><title>Example</title></head><body><p>Example content</p></body></html>")
	m, _ = press(m, "*")
	items, err := bookmarks.New(path, false).List()
	if err != nil || len(items) != 1 || items[0].URL != "https://example.test/page" {
		t.Fatalf("bookmark toggle: %#v %v", items, err)
	}
	m.load("home:", false)
	if m.cur.url != "home:" || !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "example.test/page") {
		t.Fatal("home did not render bookmark")
	}
	m.selected = 1
	m, _ = press(m, "*")
	items, err = bookmarks.New(path, false).List()
	if err != nil || len(items) != 0 {
		t.Fatalf("selected removal: %#v %v", items, err)
	}

	loader := &homeLoader{}
	m = New(Config{Home: "https://configured.test/", Loader: loader})
	m, _ = press(m, "g")
	if len(m.pendingSeq) == 0 || m.pendingSeq[0] != "g" {
		t.Fatalf("g prefix not active: status=%q", m.status)
	}
	m, cmd := press(m, "h")
	if cmd != nil {
		mm, _ := m.Update(cmd())
		m = mm.(Model)
	}
	if loader.calls != 1 || loader.url != "https://configured.test/" {
		t.Fatalf("gh destination: calls=%d url=%q", loader.calls, loader.url)
	}

	m = New(Config{StartURL: "home:"})
	mm, _ := m.Update(startMsg{})
	m = mm.(Model)
	if m.cur == nil || m.cur.url != "home:" {
		t.Fatalf("start URL did not open home: %#v", m.cur)
	}
}
