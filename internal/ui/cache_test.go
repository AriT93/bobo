package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/pagecache"
)

func TestCachedNavigationAndReload(t *testing.T) {
	const url = "https://example.test/"
	cache := pagecache.Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: 4 * time.Hour, MaxBytes: 64 << 10}
	cache.Save(url, "", &browser.Page{
		URL: url, HTML: "<p>Stored body</p>", HTTPStatus: 200, FetchedAt: time.Now().Add(-3 * time.Hour),
	})
	started := 0
	cfg := Config{Cache: cache, StartLoader: func() (Loader, error) {
		started++
		return urlLoader{}, nil
	}}
	model, _ := New(cfg).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m := visit(model.(Model), url)
	if started != 0 || !m.cur.page.Cached || !strings.Contains(m.View().Content, "cached 3h ago") {
		t.Fatalf("cached navigation unexpectedly used browser or hid status: %d %s", started, m.View().Content)
	}
	model, cmd := m.Update(key("R"))
	model, _ = model.Update(cmd())
	if started != 1 || model.(Model).cur.page.Cached {
		t.Fatal("R did not load through the live browser loader")
	}

	cfg.Cache.Offline = true
	cfg.Images = ImagesOn
	offline := visit(New(cfg), url)
	if offline.img != nil {
		t.Fatal("offline mode can still fetch images")
	}
	if offline.cur == nil || !offline.cur.page.Cached {
		t.Fatalf("offline cache navigation failed: %s", offline.status)
	}
	model, cmd = offline.Update(key("R"))
	if cmd != nil || !strings.Contains(model.(Model).status, "offline") {
		t.Fatal("offline reload did not report its status")
	}
	offline = visit(offline, "https://example.test/missing")
	if started != 1 || !strings.Contains(offline.status, "not in cache") {
		t.Fatalf("offline miss used browser or hid the error: %d %s", started, offline.status)
	}
}
