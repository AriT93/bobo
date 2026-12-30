package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagecache"
)

type chromeProbe struct {
	urls   []string
	closed int
}

func (p *chromeProbe) Load(_ context.Context, target string) (*engine.Page, error) {
	p.urls = append(p.urls, target)
	return &engine.Page{URL: target, Title: "Chrome page", HTML: "<html><body>Chrome page</body></html>", HTTPStatus: 200, FetchedAt: time.Now(), Doc: docs.Info{Kind: docs.HTML}}, nil
}

func (p *chromeProbe) Close() { p.closed++ }

func chromeSource(t *testing.T, cfg Config) Model {
	t.Helper()
	cfg.EngineName = "bobo"
	m := New(cfg)
	m.cur = mustEntry(t, "https://source.test/current", "<html><body>source</body></html>")
	m.tabs[0].cur = m.cur
	return m
}

func TestOpenChromeCommandIsBoundAndInPalette(t *testing.T) {
	bindings := currentUIKeymap().mapping.Bindings(modeReading)
	found := false
	for _, b := range bindings {
		if b.Command == "page.open-chrome" && len(b.Keys) == 3 && b.Keys[0] == "," && b.Keys[1] == "p" && b.Keys[2] == "c" {
			found = true
		}
	}
	if !found {
		t.Fatal("page.open-chrome is not bound to , p c")
	}
	m := New(Config{})
	m.palette = &commandPalette{mode: modeReading}
	for _, row := range m.paletteRows("Chrome") {
		if row.command.ID == "page.open-chrome" {
			return
		}
	}
	t.Fatal("page.open-chrome is absent from the command palette")
}

func TestOpenChromeOnlyForOnlineWebPages(t *testing.T) {
	called := 0
	open := func(uint64) (Loader, error) { called++; return &chromeProbe{}, nil }
	for _, tc := range []struct {
		name   string
		change func(*Model)
		want   string
	}{
		{"offline", func(m *Model) { m.cfg.Cache.Offline = true }, "offline"},
		{"file", func(m *Model) { m.cur.url = "file:///tmp/page" }, "HTTP and HTTPS"},
		{"chrome", func(m *Model) { m.cfg.EngineName = "chrome" }, "already"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := chromeSource(t, Config{OpenChrome: open})
			tc.change(&m)
			mm, cmd := m.cmdOpenChrome()
			got := mm.(Model)
			if cmd != nil || len(got.tabs) != 1 || !strings.Contains(got.status, tc.want) || called != 0 {
				t.Fatalf("tabs=%d status=%q called=%d", len(got.tabs), got.status, called)
			}
		})
	}
}

func TestOpenChromeFailureKeepsPage(t *testing.T) {
	m := chromeSource(t, Config{OpenChrome: func(uint64) (Loader, error) { return nil, errors.New("no Chrome found") }})
	mm, cmd := m.cmdOpenChrome()
	m = mm.(Model)
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if len(m.tabs) != 1 || m.cur.url != "https://source.test/current" || !strings.Contains(m.status, "no Chrome found") {
		t.Fatalf("tabs=%d page=%q status=%q", len(m.tabs), m.cur.url, m.status)
	}
}

func TestOpenChromeTabsKeepTheirLoadersAndClose(t *testing.T) {
	var probes []*chromeProbe
	m := chromeSource(t, Config{OpenChrome: func(uint64) (Loader, error) {
		p := &chromeProbe{}
		probes = append(probes, p)
		return p, nil
	}})
	for i := 0; i < 2; i++ {
		mm, cmd := m.cmdOpenChrome()
		m = mm.(Model)
		mm, load := m.Update(cmd())
		m = mm.(Model)
		if load == nil {
			t.Fatal("Chrome tab did not start loading")
		}
		mm, _ = m.Update(load())
		m = mm.(Model)
		if m.currentEngineName() != "chrome" {
			t.Fatalf("engine = %s", m.currentEngineName())
		}
		m.switchTab(0)
	}
	if len(probes) != 2 || len(m.tabs) != 3 {
		t.Fatalf("probes=%d tabs=%d", len(probes), len(m.tabs))
	}
	for _, p := range probes {
		if len(p.urls) != 1 || p.urls[0] != "https://source.test/current" {
			t.Fatalf("Chrome loads = %v", p.urls)
		}
	}
	m.switchTab(2)
	m.closeTab()
	if probes[1].closed != 1 || probes[0].closed != 0 {
		t.Fatalf("close counts = %d, %d", probes[0].closed, probes[1].closed)
	}
	m.closeTab()
	if probes[0].closed != 1 {
		t.Fatalf("first Chrome tab close count = %d", probes[0].closed)
	}
}

func TestOpenChromePrivateDoesNotWritePageCache(t *testing.T) {
	dir := t.TempDir()
	m := chromeSource(t, Config{Private: true, Cache: pagecache.Policy{Dir: dir, MaxAge: time.Hour, MaxBytes: 1 << 20}, OpenChrome: func(uint64) (Loader, error) { return &chromeProbe{}, nil }})
	mm, cmd := m.cmdOpenChrome()
	m = mm.(Model)
	mm, load := m.Update(cmd())
	m = mm.(Model)
	mm, _ = m.Update(load())
	if _, err := os.ReadDir(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("private page cache wrote %v", entries)
	}
}

func TestOpenChromeCommandRunsFromDefaultKey(t *testing.T) {
	m := chromeSource(t, Config{OpenChrome: func(uint64) (Loader, error) { return &chromeProbe{}, nil }})
	for _, r := range []rune{',', 'p', 'c'} {
		mm, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = mm.(Model)
		if r == 'c' && cmd == nil {
			t.Fatal("default key did not open Chrome")
		}
	}
}

func TestOpenChromeRefusalUsesConfiguredKey(t *testing.T) {
	km, err := ConfiguredKeymap(nil, map[string]map[string]string{"normal": {", p c": "none", "ctrl+alt+x": "page.open-chrome"}})
	if err != nil {
		t.Fatal(err)
	}
	m := chromeSource(t, Config{Keymap: km})
	if got := m.chromeKeyHint(); got != "ctrl+alt+x" {
		t.Fatalf("key hint = %q", got)
	}
}
