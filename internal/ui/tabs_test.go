package ui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/reader"
	resumestore "git.turetzky.org/bobo/bobo/internal/resume"
)

type tabFakeState struct{ live int }
type tabFakeLoader struct{ state *tabFakeState }

func (l *tabFakeLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	return &browser.Page{URL: url}, nil
}
func (l *tabFakeLoader) NewTab(uint64) (Loader, error) {
	l.state.live++
	return &tabFakeLoader{l.state}, nil
}
func (l *tabFakeLoader) Close() { l.state.live-- }

func TestTabsOpenSwitchCloseAndReopen(t *testing.T) {
	m := New(Config{})
	press := func(key string, code rune, mod tea.KeyMod) {
		mm, _ := m.Update(tea.KeyPressMsg{Code: code, Text: key, Mod: mod})
		m = mm.(Model)
	}
	press("ctrl+t", 't', tea.ModCtrl)
	if len(m.tabs) != 2 || m.activeTab != 1 {
		t.Fatalf("new tab: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
	m.inputKind = inputNone
	press("z", 'z', 0)
	if m.activeTab != 0 {
		t.Fatalf("next tab active=%d", m.activeTab)
	}
	press("d", 'd', 0)
	if len(m.tabs) != 1 || m.activeTab != 0 {
		t.Fatalf("close: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
	press("u", 'u', 0)
	if len(m.tabs) != 2 || m.activeTab != 1 {
		t.Fatalf("reopen: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
}

func TestTabStripGetsItsOwnLineAndKeepsActiveVisible(t *testing.T) {
	m := New(Config{})
	m.tabs = make([]tabState, 4)
	for i := range m.tabs {
		title := strings.Repeat("Long tab title ", 4)
		e := mustEntry(t, "https://tab.example/", "<html><head><title>"+title+"</title></head><body>page</body></html>")
		e.res = &reader.Result{Title: title, Mode: reader.Reader}
		m.tabs[i] = tabState{id: uint64(i + 1), cur: e, input: textinput.New(), mode: reader.Reader}
	}
	m.activeTab = 3
	m.cur = m.tabs[3].cur
	m.tabs[1].changed = true
	m.width, m.height = 80, 24
	m.layout()
	content := m.View().Content
	lines := strings.Split(content, "\n")
	if len(lines) < 2 || !strings.Contains(lines[1], "[4:") || !strings.Contains(lines[1], "•") {
		t.Fatalf("tab strip did not get a visible line with active tab and marker: %q", content)
	}
	if m.vp.Height() != 21 {
		t.Fatalf("viewport height=%d, want 21 with a tab strip", m.vp.Height())
	}

	m.tabs = make([]tabState, 15)
	for i := range m.tabs {
		e := mustEntry(t, "https://tab.example/", "<html><body>page</body></html>")
		e.res = &reader.Result{Title: "A long title", Mode: reader.Reader}
		m.tabs[i] = tabState{id: uint64(i + 1), cur: e, input: textinput.New(), mode: reader.Reader}
	}
	m.activeTab = 7
	strip := m.tabStrip(30)
	if len([]rune(strip)) > 30 || !strings.Contains(strip, "[8:") || !strings.Contains(strip, "‹") || !strings.Contains(strip, "›") {
		t.Fatalf("scrolled tab strip = %q", strip)
	}
}

func TestClosingTabSelectsRightOrLeftNeighbour(t *testing.T) {
	makeModel := func() Model {
		m := New(Config{})
		m.tabs = make([]tabState, 4)
		for i := range m.tabs {
			m.tabs[i] = tabState{id: uint64(i + 1), input: textinput.New(), mode: reader.Reader}
		}
		return m
	}
	m := makeModel()
	m.activeTab = 1
	m.closeTab()
	if got := m.tabs[m.activeTab].id; got != 3 {
		t.Fatalf("closing middle tab selected tab %d, want right neighbour 3", got)
	}
	m = makeModel()
	m.activeTab = 3
	m.closeTab()
	if got := m.tabs[m.activeTab].id; got != 3 {
		t.Fatalf("closing last tab selected tab %d, want left neighbour 3", got)
	}
}

func TestLoadedMessageUpdatesBackgroundTab(t *testing.T) {
	m := New(Config{})
	oldID := m.tabs[0].id
	m.newTab("")
	m.inputKind = inputNone
	m.tabs[0].seq, m.tabs[0].loading = 5, true
	activeEntry := mustEntry(t, "https://active.example/", "<html><body>active tab</body></html>")
	mm, _ := m.Update(loadedMsg{seq: m.seq, entry: activeEntry})
	m = mm.(Model)
	background := mustEntry(t, "https://background.example/", "<html><body>loaded in background</body></html>")
	mm, _ = m.Update(loadedMsg{tabID: oldID, seq: 5, entry: background})
	m = mm.(Model)
	if m.activeTab != 1 || m.cur.url != activeEntry.url {
		t.Fatalf("background load changed selected tab: active=%d url=%q", m.activeTab, m.cur.url)
	}
	if m.tabs[0].cur == nil || m.tabs[0].cur.url != background.url {
		t.Fatalf("background tab did not receive its load: %+v", m.tabs[0].cur)
	}
}

func TestHistoryAndScrollPositionArePerTab(t *testing.T) {
	m := New(Config{})
	first := mustEntry(t, "https://first.example/", "<html><body>"+strings.Repeat("<p>first line</p>", 80)+"</body></html>")
	second := mustEntry(t, "https://second.example/", "<html><body>"+strings.Repeat("<p>second line</p>", 80)+"</body></html>")
	m.show(first, 0)
	m.vp.SetYOffset(12)
	m.pushHistory(second)
	m.show(second, 0)
	m.vp.SetYOffset(23)
	m.newTab("")
	m.inputKind = inputNone

	if len(m.back) != 0 || len(m.fwd) != 0 {
		t.Fatalf("new tab inherited history: back=%d forward=%d", len(m.back), len(m.fwd))
	}
	if got := m.switchTab(0); got != nil {
		t.Fatal("switch unexpectedly started a load")
	}
	if m.cur != second || m.vp.YOffset() != 23 {
		t.Fatalf("restored tab page=%v y=%d, want second page at 23", m.cur, m.vp.YOffset())
	}
	m.goBack()
	if m.cur != first || m.vp.YOffset() != 12 || len(m.fwd) != 1 {
		t.Fatalf("back page=%v y=%d forward=%d", m.cur, m.vp.YOffset(), len(m.fwd))
	}
	m.goForward()
	if m.cur != second || m.vp.YOffset() != 23 || len(m.back) != 1 {
		t.Fatalf("forward page=%v y=%d back=%d", m.cur, m.vp.YOffset(), len(m.back))
	}
}

func TestEscapeCancelsOnlyActiveTabLoad(t *testing.T) {
	m := New(Config{})
	backgroundCancelled := false
	m.loading = true
	m.cancel = func() { backgroundCancelled = true }
	m.newTab("")
	m.inputKind = inputNone

	activeCancelled := false
	m.loading = true
	m.cancel = func() { activeCancelled = true }
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if !activeCancelled || backgroundCancelled {
		t.Fatalf("escape cancellations: active=%v background=%v", activeCancelled, backgroundCancelled)
	}
	if !m.tabs[0].loading {
		t.Fatal("escape cleared the background tab's loading state")
	}
	m.restoreTab(0)
	if !m.loading {
		t.Fatal("background tab load did not remain in flight")
	}
}

func TestLiveMessageUpdatesBackgroundTabAndMarksItChanged(t *testing.T) {
	m := New(Config{})
	oldID := m.tabs[0].id
	old := mustEntry(t, "https://live.example/", "<html><body>before</body></html>")
	m.show(old, 0)
	m.watch = &loginWatch{seq: 9, live: true, cancel: func() {}}
	m.newTab("")
	m.inputKind = inputNone
	updated := mustEntry(t, old.url, "<html><body>after</body></html>")
	mm, _ := m.Update(watchMsg{tabID: oldID, seq: 9, entry: updated, change: browser.TextChanged})
	m = mm.(Model)
	if m.activeTab != 1 || m.cur != nil {
		t.Fatalf("background watch changed active display: active=%d cur=%v", m.activeTab, m.cur)
	}
	if !m.tabs[0].changed || m.tabs[0].cur == nil || m.tabs[0].cur.page.HTML == old.page.HTML {
		t.Fatalf("background tab did not update and mark changed: %+v", m.tabs[0])
	}
}

func TestResumeStartupQueuesEveryBackgroundTab(t *testing.T) {
	urls := []string{"https://one.example/", "https://two.example/", "https://three.example/"}
	root := &tabFakeLoader{state: &tabFakeState{live: 1}}
	m := New(Config{Loader: root, ResumeTabs: urls})
	cmd := m.startResumeTabs()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("resume batch=%T %v", cmd(), cmd())
	}
	for i, start := range batch {
		msg, ok := start().(resumeStartMsg)
		if !ok || msg.url != urls[i+1] || msg.tabID != m.tabs[i+1].id {
			t.Fatalf("resume start %d = %+v", i, msg)
		}
	}
}

func TestBrowserTargetLimitEvictsLeastRecentlyUsedTarget(t *testing.T) {
	state := &tabFakeState{live: 1}
	root := &tabFakeLoader{state}
	m := New(Config{Loader: root, Mode: reader.Reader})
	for i := 0; i < 8; i++ {
		input := textinput.New()
		input.Prompt = ""
		m.nextTabID++
		m.tabs = append(m.tabs, tabState{id: m.nextTabID, mode: reader.Reader, input: input})
	}
	for i := 1; i < 8; i++ {
		if err := m.ensureTabLoader(i); err != nil {
			t.Fatal(err)
		}
	}
	entry := mustEntry(t, "https://kept.example/", "<p>captured</p>")
	m.tabs[1].cur = entry
	if err := m.ensureTabLoader(8); err != nil {
		t.Fatal(err)
	}
	if got := m.targetCount(); got > maxBrowserTargets {
		t.Fatalf("target count %d exceeds cap", got)
	}
	if m.tabs[1].loader != nil || m.tabs[1].cur != entry {
		t.Fatalf("LRU tab was not reduced to its captured entry: %#v", m.tabs[1])
	}
	if state.live != maxBrowserTargets {
		t.Fatalf("live fake targets=%d", state.live)
	}
}

func TestResumeRestoresAllTabsAndPrivateDoesNotRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	urls := []string{"https://one.example/", "https://two.example/"}
	root := &tabFakeLoader{state: &tabFakeState{live: 1}}
	m := New(Config{Loader: root, ResumeID: "0123456789abcdef", ResumeDir: dir, ResumeTabs: urls})
	if len(m.tabs) != 2 || m.cur != nil || m.tabs[1].pendingURL != urls[1] {
		t.Fatalf("resume tabs not restored: %+v", m.tabs)
	}
	m.saveResume(0, nil)
	got, err := resumestore.New(dir).LoadTabs("0123456789abcdef")
	if err != nil || !reflect.DeepEqual(got, urls) {
		t.Fatalf("saved resume tabs=%v, %v", got, err)
	}
	privateDir := filepath.Join(t.TempDir(), "private")
	private := New(Config{Private: true, ResumeID: "fedcba9876543210", ResumeDir: privateDir, ResumeTabs: urls})
	private.saveResume(0, nil)
	if _, err := os.Stat(privateDir); !os.IsNotExist(err) {
		t.Fatalf("private resume state exists: %v", err)
	}
}
