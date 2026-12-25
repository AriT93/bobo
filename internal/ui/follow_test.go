package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/reader"
)

func followModel(t *testing.T) Model {
	t.Helper()
	m := New(Config{Mode: reader.Page, Loader: &fakeBrowser{}})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 4})
	m = mm.(Model)
	const addr = "https://example.com/start"
	raw := `<head><link rel="next" href="/next"><link rel="prev" href="/prev"></head>
		<body><p><a href="/alpha">Alpha</a> <a href="/beta">Alpha Two</a> <a href="/third">Alpha Three</a></p></body>`
	p, err := reader.Parse(raw, addr, "")
	if err != nil {
		t.Fatal(err)
	}
	m.show(&entry{url: addr, page: page(addr, raw), parsed: p, mode: reader.Page}, 0)
	return m
}

func sendFollowKey(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	next, cmd := m.Update(k)
	return next.(Model), cmd
}

func TestPaginationKeys(t *testing.T) {
	for _, tt := range []struct{ bracket, path, status string }{
		{"]", "/next", "next page"}, {"[", "/prev", "previous page"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			m, cmd := sendFollowKey(followModel(t), key(tt.bracket))
			if cmd != nil || m.selected == 0 || m.loading {
				t.Fatal("single bracket should select a link")
			}
			m, cmd = sendFollowKey(m, key(tt.bracket))
			if cmd == nil || m.loadingTo != "https://example.com"+tt.path {
				t.Fatalf("double bracket target = %q", m.loadingTo)
			}
			m = run(m, cmd)
			if !strings.Contains(m.status, tt.status) || !strings.Contains(m.status, tt.path) {
				t.Fatalf("status = %q", m.status)
			}
		})
	}
}

func TestPaginationKeyExpiresAndClears(t *testing.T) {
	m, _ := sendFollowKey(followModel(t), key("]"))
	m.bracketUntil = time.Now().Add(-time.Second)
	m, cmd := sendFollowKey(m, key("]"))
	if cmd != nil || m.selected != 2 {
		t.Fatalf("expired sequence should select link 2, got %d", m.selected)
	}
	m, _ = sendFollowKey(m, key("j"))
	m, cmd = sendFollowKey(m, key("]"))
	if cmd != nil || m.selected != 3 {
		t.Fatalf("interrupted sequence should select link 3, got %d", m.selected)
	}
	m.cur.res.NextURL = ""
	m, cmd = sendFollowKey(m, key("]"))
	if cmd != nil || m.status != "no next page" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestEPUBChapterKeys(t *testing.T) {
	testChapterKeys(t, docs.Info{Kind: docs.EPUB, Meta: docs.Meta{Chapters: 3}}, "EPUB · 3 chapters")
}

func TestPDFPaginationKeys(t *testing.T) {
	testChapterKeys(t, docs.Info{Kind: docs.PDF, Meta: docs.Meta{Pages: 3}}, "PDF · 3 pages")
}

func testChapterKeys(t *testing.T, info docs.Info, status string) {
	m := New(Config{Loader: &fakeBrowser{}})
	resized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = resized.(Model)
	const addr = "file:///book.pdf"
	raw := `<h2>Page 1</h2><p>one</p><h2>Page 2</h2><p>two</p>
		<h2>Page 3</h2><p><a href="https://example.com/">three</a></p>`
	if info.Kind == docs.EPUB {
		raw = strings.ReplaceAll(raw, "<h2>", `<h2 data-chapter="true">`)
	}
	parsed, err := reader.ParseDocument(raw, addr, "Book", info)
	if err != nil {
		t.Fatal(err)
	}
	m.show(&entry{url: addr, page: page(addr, raw), parsed: parsed}, 0)
	var cmd tea.Cmd
	for i, bracket := range []string{"]", "]", "]", "[", "["} {
		m, _ = sendFollowKey(m, key(bracket))
		m, cmd = sendFollowKey(m, key(bracket))
		want := []string{"Page 1", "Page 2", "Page 3", "Page 2", "Page 1"}[i]
		top := m.vp.YOffset() - m.headerLines()
		if cmd != nil || top < 0 || m.cur.res.Plain[top] != "## "+want {
			t.Fatalf("step %d: viewport at %d, want %s", i, top, want)
		}
		if !strings.Contains(m.View().Content, status) {
			t.Fatal("document count missing from status")
		}
	}
}

func TestFollowPrompt(t *testing.T) {
	m, _ := sendFollowKey(followModel(t), key("f"))
	for _, c := range "aLpHa" {
		m, _ = sendFollowKey(m, key(string(c)))
	}
	if view := m.View().Content; !strings.Contains(view, "1 Alpha") || !strings.Contains(view, "2 Alpha Two") || strings.Contains(view, "3 Alpha Three") {
		t.Fatalf("initial results = %q", view)
	}
	m, _ = sendFollowKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = sendFollowKey(m, key("down"))
	if view := m.View().Content; !strings.Contains(view, "3 Alpha Three") || strings.Contains(view, "1 Alpha") {
		t.Fatalf("scrolled results = %q", view)
	}
	m, cmd := sendFollowKey(m, key("enter"))
	if cmd == nil || m.loadingTo != "https://example.com/third" {
		t.Fatalf("selected target = %q", m.loadingTo)
	}
}

func TestFollowShiftEnterOpensInBackground(t *testing.T) {
	m := followModel(t)
	m.cfg.Loader = urlLoader{}
	m.rootLoader = urlLoader{}
	m.loader = urlLoader{}
	m.tabs[0].loader = urlLoader{}
	m.newTab("")
	m.inputKind = inputNone
	if cmd := m.switchTab(0); cmd != nil {
		t.Fatal("switching back to the source tab unexpectedly loaded")
	}
	m.startInput(inputFollow, "follow: ", "alpha")
	m.followCursor = 1
	m, cmd := sendFollowKey(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	if cmd == nil || m.activeTab != 0 || len(m.tabs) != 3 {
		t.Fatalf("follow opened in foreground: active=%d tabs=%d cmd=%v", m.activeTab, len(m.tabs), cmd != nil)
	}
	if m.status != "opened in tab 3" {
		t.Fatalf("status = %q, want opened in tab 3", m.status)
	}
	m = run(m, cmd)
	if m.activeTab != 0 || m.tabs[2].cur == nil || m.tabs[2].cur.url != "https://example.com/beta" {
		t.Fatalf("background follow result: active=%d entry=%v", m.activeTab, m.tabs[2].cur)
	}
}

func TestFollowPromptURLAndNumber(t *testing.T) {
	m, _ := sendFollowKey(followModel(t), key("f"))
	for _, c := range "/BETA" {
		m, _ = sendFollowKey(m, key(string(c)))
	}
	if m.loading || !strings.Contains(m.View().Content, "2 Alpha Two") {
		t.Fatal("unique URL match should be displayed until confirmed")
	}
	m, cmd := sendFollowKey(m, key("enter"))
	if cmd == nil || m.loadingTo != "https://example.com/beta" {
		t.Fatalf("URL match target = %q", m.loadingTo)
	}

	m, _ = sendFollowKey(followModel(t), key("f"))
	m, _ = sendFollowKey(m, key("z"))
	m, cmd = sendFollowKey(m, key("esc"))
	if cmd != nil || m.loading || m.inputKind != inputNone {
		t.Fatal("Escape should close the follow prompt")
	}
	m, _ = sendFollowKey(m, key("2"))
	m, cmd = sendFollowKey(m, key("enter"))
	if cmd == nil || m.loadingTo != "https://example.com/beta" {
		t.Fatalf("numeric target = %q", m.loadingTo)
	}
}

func TestFollowNumberAltEnterOpensInBackground(t *testing.T) {
	m := followModel(t)
	m.cfg.Loader = urlLoader{}
	m.rootLoader = urlLoader{}
	m.loader = urlLoader{}
	m.tabs[0].loader = urlLoader{}
	m, _ = sendFollowKey(m, key("2"))
	m, cmd := sendFollowKey(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if cmd == nil || m.activeTab != 0 || len(m.tabs) != 2 {
		t.Fatalf("number follow opened in foreground: active=%d tabs=%d cmd=%v", m.activeTab, len(m.tabs), cmd != nil)
	}
	if m.status != "opened in tab 2" {
		t.Fatalf("status = %q, want opened in tab 2", m.status)
	}
	m = run(m, cmd)
	if m.tabs[1].cur == nil || m.tabs[1].cur.url != "https://example.com/beta" {
		t.Fatalf("background follow result: entry=%v", m.tabs[1].cur)
	}
}
