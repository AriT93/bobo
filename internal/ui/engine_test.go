package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/enginetest"
	"github.com/AriT93/bobo/internal/secrets"
)

// fakeEngineModel shows https://fake.test/ through an engine that has no
// optional features, started on the first load as in the real program.
func fakeEngineModel(t *testing.T, s *enginetest.Session) Model {
	t.Helper()
	m := New(Config{StartLoader: func() (Loader, error) { return SessionLoader{S: s}, nil },
		Vault: fakeVault{items: []secrets.Item{{ID: "1"}}}, Events: NewEventBroker()})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	mm, _ = m.Update((&m).load("https://fake.test/", false)())
	m = mm.(Model)
	if m.cur == nil || m.cur.url != "https://fake.test/" {
		t.Fatalf("page not shown: %q", m.status)
	}
	return m
}

func TestLoaderReportsOnlySessionFeatures(t *testing.T) {
	for name, l := range map[string]Loader{
		"minimal": SessionLoader{S: &enginetest.Session{}}, "no session": SessionLoader{}, "nil": nil,
	} {
		_, filler := fillerOf(l)
		_, controls := controlsOf(l)
		_, watcher := watcherOf(l)
		_, tabs := tabsOf(l)
		_, popups := optional[engine.Popups](l)
		_, local := optional[engine.LocalAccess](l)
		_, svg := optional[engine.SVGRasterizer](l)
		_, pdf := optional[engine.PDFLayout](l)
		if filler || controls || watcher || tabs || popups || local || svg || pdf {
			t.Errorf("%s loader claims features: %t %t %t %t %t %t %t %t", name, filler, controls, watcher, tabs, popups, local, svg, pdf)
		}
	}
	// The loader itself must not satisfy an optional interface, or a plain
	// type assertion would succeed for every engine.
	var l any = SessionLoader{S: &enginetest.Session{}}
	if _, ok := l.(engine.Forms); ok {
		t.Error("SessionLoader has form methods")
	}
	if _, ok := l.(TabLoader); ok {
		t.Error("SessionLoader has NewTab")
	}
}

func TestMinimalEngineRefusesFeatures(t *testing.T) {
	const field = `[data-bobo-id="1"]`
	for name, tc := range map[string]struct {
		act  func(*Model) tea.Cmd
		want string
	}{
		"password manager": {(*Model).startLogin, "this engine does not support filling forms"},
		"run login": {func(m *Model) tea.Cmd { return m.runLogin(loginPlan{}, secrets.Item{}, "https://fake.test") },
			"this engine does not support filling forms"},
		"control": {func(m *Model) tea.Cmd { return m.openControl(field) }, "this engine does not support form controls"},
		"control action": {func(m *Model) tea.Cmd { return m.actControl(engine.Field{}, "", true, false, nil) },
			"this engine does not support form controls"},
		"live":           {(*Model).toggleLive, "this engine does not support live pages"},
		"popup":          {(*Model).togglePopup, "no popup open"},
		"pdf layout":     {(*Model).togglePDFLayout, "this engine does not support switching the PDF layout"},
		"new tab":        {func(m *Model) tea.Cmd { return m.newTab("https://fake.test/2") }, errSingleTab.Error()},
		"background tab": {func(m *Model) tea.Cmd { return m.newBackgroundTab("https://fake.test/2") }, errSingleTab.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			s := &enginetest.Session{}
			m := fakeEngineModel(t, s)
			m.cur.page.Fields = []engine.Field{{Selector: field, Doc: "d"}}
			if cmd := tc.act(&m); cmd != nil {
				t.Error("refused action returned a command")
			}
			if !strings.Contains(m.status, tc.want) {
				t.Errorf("status %q, want %q", m.status, tc.want)
			}
			if m.loading || len(m.tabs) != 1 || s.Loads() != 1 {
				t.Errorf("loading=%t tabs=%d loads=%d", m.loading, len(m.tabs), s.Loads())
			}
			m.View()
		})
	}
}

func TestMinimalEngineLocalAccessAndWatch(t *testing.T) {
	m := fakeEngineModel(t, &enginetest.Session{})
	if cmd := m.startWatch(); cmd != nil || m.watch != nil {
		t.Error("watching a session that cannot wait")
	}
	m.browserEvent(engine.Event{Kind: engine.EventLocalAccess, URL: "https://fake.test"})
	mm, _ := m.Update(key("y"))
	if m = mm.(Model); !strings.Contains(m.status, "this engine does not support local access") {
		t.Errorf("status %q", m.status)
	}
	// A popup event without a popup session recaptures the page.
	if cmd := m.browserEvent(engine.Event{Kind: engine.EventPopupOpened, TabID: 1}); cmd == nil {
		t.Error("no recapture")
	} else {
		m = run(m, cmd)
	}
	// A popup session without popup support still opens in a tab.
	m = run(m, m.browserEvent(engine.Event{Kind: engine.EventPopupOpened, Session: &enginetest.Session{}}))
	if len(m.tabs) != 2 || m.statusErr {
		t.Errorf("tabs=%d status=%q", len(m.tabs), m.status)
	}
}

// The first tab can close while another waits for the engine's one session.
func TestSingleTabEngineHandsOverItsSession(t *testing.T) {
	s := &enginetest.Session{}
	m := New(Config{Loader: SessionLoader{S: s}, ResumeTabs: []string{"https://fake.test/1", "https://fake.test/2"}})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	m = run(m, m.load("https://fake.test/1", false))
	m.saveTab()
	m.restoreTab(1)
	if cmd := m.load("https://fake.test/2", false); cmd != nil || !strings.Contains(m.status, errSingleTab.Error()) {
		t.Fatalf("second tab loaded in the shared session; status %q", m.status)
	}
	m.restoreTab(0)
	m.closeTab()
	if s.Closed() {
		t.Fatal("closing a tab closed the engine's only session")
	}
	m = run(m, m.load("https://fake.test/2", false))
	if m.cur == nil || m.cur.url != "https://fake.test/2" {
		t.Fatalf("remaining tab did not load: %q", m.status)
	}
}

func TestPrivateSessionSkipsPageCache(t *testing.T) {
	s := &enginetest.Session{IsPrivate: true}
	m := fakeEngineModel(t, s)
	m.cfg.Cache.Dir, m.cfg.Cache.MaxBytes, m.cfg.Cache.MaxAge = filepath.Join(t.TempDir(), "cache"), 1<<20, time.Hour
	const url = "https://fake.test/cached"
	saved := page(url, "<p>from disk</p>")
	saved.HTTPStatus, saved.FetchedAt = 200, m.cur.page.FetchedAt
	m.cfg.Cache.Save(url, "", saved)
	if hit, err := m.cfg.Cache.Lookup(url, "", false); hit == nil || err != nil {
		t.Fatalf("page not cached: %v", err)
	}
	m = run(m, m.load(url, false))
	if m.cur.page.Cached {
		t.Fatal("private session read the disk cache")
	}
}
