package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagecache"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/siterules"
)

// ssoBrowser is a fake browser with popups and a scripted watch.
type ssoBrowser struct {
	formBrowser
	changes     chan engine.Change
	pages       chan *engine.Page
	waitStarted chan time.Time
	popup       bool // a popup is open
	inPopup     bool
	allowed     []string
	snapshots   int
	loads       []string
}

func newSSOBrowser() *ssoBrowser {
	return &ssoBrowser{changes: make(chan engine.Change, 8), pages: make(chan *engine.Page, 8)}
}

func (f *ssoBrowser) WaitChange(ctx context.Context, textAfter time.Time) (engine.Change, error) {
	if f.waitStarted != nil {
		f.waitStarted <- textAfter
	}
	select {
	case c := <-f.changes:
		return c, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}
func (f *ssoBrowser) next() (*engine.Page, error) {
	select {
	case p := <-f.pages:
		return p, nil
	default:
		return f.after, nil
	}
}
func (f *ssoBrowser) Capture(context.Context, time.Duration) (*engine.Page, error) { return f.next() }
func (f *ssoBrowser) Load(_ context.Context, url string) (*engine.Page, error) {
	f.loads = append(f.loads, url)
	p := *f.after
	p.URL = url
	p.Cached = false
	return &p, nil
}
func (f *ssoBrowser) Snapshot(context.Context, time.Duration, time.Duration) (*engine.Page, error) {
	f.snapshots++
	return f.next()
}
func (f *ssoBrowser) SetTabID(uint64) {}
func (f *ssoBrowser) InPopup() bool   { return f.inPopup }
func (f *ssoBrowser) HasPopup() bool  { return f.popup }
func (f *ssoBrowser) TogglePopup() bool {
	if f.popup {
		f.inPopup = !f.inPopup
	}
	return f.inPopup
}
func (f *ssoBrowser) AllowLocalAccess(origin string) error {
	f.allowed = append(f.allowed, origin)
	return nil
}

func ssoModel(t *testing.T) (Model, *ssoBrowser) {
	t.Helper()
	fb := newSSOBrowser()
	fb.fields = []engine.Field{{Selector: `[data-bobo-id="1"]`, Type: "submit", Visible: true, Origin: "https://example.com", Doc: "doc1"}}
	fb.after = page("https://example.com/login", `<h1>Push sent</h1><p>Approve on your phone.</p>`)
	m := newLoggedModel(t, &fb.fakeBrowser, fakeVault{})
	m.loader = fb
	m.cfg.Events = NewEventBroker()
	return m, fb
}

func startBrowserOnLoad(m *Model, fb *ssoBrowser) {
	m.loader = nil
	m.cfg.StartLoader = func() (Loader, error) { return fb, nil }
}

// step runs cmd and feeds its message to the model. Batches run in order;
// spinner ticks are dropped. It returns the commands still to run.
func step(t *testing.T, m Model, cmd tea.Cmd) (Model, []tea.Cmd) {
	t.Helper()
	var rest []tea.Cmd
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		// Drop commands that wait for the next browser event.
		got := make(chan tea.Msg, 1)
		go func() { got <- c() }()
		var msg tea.Msg
		select {
		case msg = <-got:
		case <-time.After(time.Second):
			continue
		}
		switch msg := msg.(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
			continue
		case watchTickMsg:
			continue
		}
		mm, next := m.Update(msg)
		m = mm.(Model)
		if next != nil {
			rest = append(rest, next)
		}
	}
	return m, rest
}

// startAction submits the form, which starts a watch.
func startAction(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	cmd := m.actControl(m.loader.(*ssoBrowser).fields[0], "", false, true, nil)
	mm, next := m.Update(cmd())
	m = mm.(Model)
	if m.watch == nil {
		t.Fatal("no watch after a form action")
	}
	return m, next
}

func TestWatchFollowsNavigationAfterAction(t *testing.T) {
	m, fb := ssoModel(t)
	m, next := startAction(t, m)
	if !strings.Contains(m.View().Content, "waiting for sign-in") {
		t.Fatalf("no waiting status:\n%s", m.View().Content)
	}
	fb.pages <- page("https://example.com/done", `<h1>Signed in</h1>`)
	fb.changes <- engine.Navigated
	// The first command is the watch step and the spinner.
	m, rest := stepFirst(t, m, next)
	if m.cur.url != "https://example.com/done" || !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "Signed in") {
		t.Fatalf("watch did not show the new page: %s", m.cur.url)
	}
	if m.watch == nil || len(rest) == 0 {
		t.Fatal("watch ended after one change")
	}
	// The next wait limits text re-captures to one per watchTextGap.
	fb.waitStarted = make(chan time.Time, 1)
	defer m.stopWatch()
	done := make(chan struct{})
	go func() {
		defer close(done)
		rest[0]()
	}()
	select {
	case textAfter := <-fb.waitStarted:
		if time.Until(textAfter) < watchTextGap-time.Second {
			t.Errorf("text changes not limited: textAfter in %v", time.Until(textAfter))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not start another wait")
	}
	m, _ = press(m, "esc")
	if m.watch != nil || !strings.Contains(m.status, "stopped waiting") {
		t.Fatalf("esc did not stop the watch: %q", m.status)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not exit after Escape")
	}
}

// stepFirst runs the watch step out of a batch (dropping the spinner).
func stepFirst(t *testing.T, m Model, cmd tea.Cmd) (Model, []tea.Cmd) {
	t.Helper()
	return step(t, m, cmd)
}

func TestWatchTextChangeKeepsPosition(t *testing.T) {
	m, fb := ssoModel(t)
	long := "<h1>Number challenge</h1>" + strings.Repeat("<p>line</p>", 80) + "<p>Loading</p>"
	fb.after = page("https://example.com/login", long)
	m, next := startAction(t, m)
	m.vp.SetYOffset(20)
	fb.pages <- page("https://example.com/login", strings.Replace(long, "Loading", "Tap 42", 1))
	fb.changes <- engine.TextChanged
	backBefore := len(m.back)
	m, _ = step(t, m, next)
	if !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "Tap 42") {
		t.Fatal("number not shown")
	}
	if m.vp.YOffset() != 20 || len(m.back) != backBefore {
		t.Errorf("text change moved the view: y=%d back=%d", m.vp.YOffset(), len(m.back))
	}
}

func TestLiveWatchKeepsAbsoluteLineWhenDocumentGrows(t *testing.T) {
	m, fb := ssoModel(t)
	makeHTML := func(lines int) string {
		var b strings.Builder
		for i := range lines {
			fmt.Fprintf(&b, "<p>line %d</p>", i)
		}
		return b.String()
	}
	initial, err := siteEntry(page("https://example.com/log", makeHTML(160)), m.mode, siterules.Rule{})
	if err != nil {
		t.Fatal(err)
	}
	m.show(initial, 0)
	const top = 50
	m.vp.SetYOffset(top)
	lineAtTop := m.cur.res.Plain[top-m.headerLines()]
	if m.vp.ScrollPercent() >= 0.999 {
		t.Fatal("test setup is at the bottom")
	}

	cmd := m.startPageWatch(true, time.Time{})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatal("live watch did not start")
	}
	fb.pages <- page("https://example.com/log", makeHTML(210))
	fb.changes <- engine.TextChanged
	msg, ok := batch[0]().(watchMsg)
	if !ok {
		t.Fatal("watch did not return a capture")
	}
	m.watched(msg)
	if got := m.vp.YOffset(); got != top {
		t.Fatalf("live update moved absolute viewport line from %d to %d", top, got)
	}
	if got := m.cur.res.Plain[m.vp.YOffset()-m.headerLines()]; got != lineAtTop {
		t.Fatalf("top line changed from %q to %q", lineAtTop, got)
	}
	m.stopWatch()
}

func TestLiveOnCachedPageReloadsAndKeepsPositionAndMode(t *testing.T) {
	m, fb := ssoModel(t)
	startBrowserOnLoad(&m, fb)
	var body strings.Builder
	for i := range 100 {
		fmt.Fprintf(&body, "<p>line %d</p>", i)
	}
	e, err := siteEntry(page("https://example.com/log", body.String()), m.mode, siterules.Rule{})
	if err != nil {
		t.Fatal(err)
	}
	e.page.Cached = true
	e.mode = reader.Page
	m.show(e, 0)
	m.vp.SetYOffset(20)
	fb.after = page(e.url, body.String()+"<p>fresh body</p>")

	mm, cmd := updateSeq(m, ",", "p", "t")
	m = mm.(Model)
	if !m.loading {
		t.Fatal("T did not start a live reload")
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if len(fb.loads) != 1 || m.cur.page.Cached || m.cur.mode != reader.Page || m.vp.YOffset() != 20 {
		t.Fatalf("live reload lost fresh page, mode or position: cached=%v mode=%v y=%d", m.cur.page.Cached, m.cur.mode, m.vp.YOffset())
	}
	if !strings.Contains(m.cur.res.Plain[len(m.cur.res.Plain)-1], "fresh body") || m.watch == nil || !m.watch.live {
		t.Fatal("fresh page was not shown in live mode")
	}
	m.stopWatch()
}

func TestLiveSiteRuleBypassesDiskCache(t *testing.T) {
	const url = "https://example.com/actions/runs/42"
	m, fb := ssoModel(t)
	startBrowserOnLoad(&m, fb)
	m.cfg.Cache = pagecache.Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxAge: time.Hour, MaxBytes: 1 << 20}
	m.cfg.Cache.Save(url, "", page(url, "<p>stale cached body</p>"))
	rules, err := siterules.Compile([]siterules.Spec{{MatchURL: `/actions/runs/`, Live: true}})
	if err != nil {
		t.Fatal(err)
	}
	m.cfg.SiteRules = rules
	fb.after = page(url, "<p>fresh live body</p>")

	load := m.navigate(url, false, false)
	mm, cmd := m.Update(load())
	m = mm.(Model)
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if len(fb.loads) != 1 || m.cur.page.Cached || m.watch == nil || !m.watch.live {
		t.Fatalf("live rule used cached page or did not start: loads=%v cached=%v watch=%+v", fb.loads, m.cur.page.Cached, m.watch)
	}
	if !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "fresh live body") {
		t.Fatal("live rule displayed the stale cache entry")
	}
	m.stopWatch()
}

func TestWatchEndsAtWaitLogin(t *testing.T) {
	m, _ := ssoModel(t)
	m.cfg.WaitLogin = 50 * time.Millisecond
	m, next := startAction(t, m)
	m, _ = step(t, m, next)
	if m.watch != nil || !strings.Contains(m.status, "stopped waiting") {
		t.Fatalf("watch still running: %q", m.status)
	}
}

func ctrlW(m Model) Model {
	mm, _ := m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	return mm.(Model)
}

func TestPopupStatusAndToggle(t *testing.T) {
	m, fb := ssoModel(t)
	m = ctrlW(m)
	if m.status != "no popup open" {
		t.Fatalf("status %q", m.status)
	}
	fb.popup, fb.inPopup = true, true
	fb.pages <- page("https://idp.example.com/popup", `<h1>Identity provider</h1>`)
	mm, cmd := m.Update(browserEventMsg{engine.Event{Kind: engine.EventPopupOpened}})
	m = mm.(Model)
	m, _ = step(t, m, cmd)
	if m.cur.url != "https://idp.example.com/popup" || !strings.Contains(m.View().Content, "[popup]") {
		t.Fatalf("popup not shown: %s\n%s", m.cur.url, m.View().Content)
	}
	m.stopWatch()
	fb.pages <- page("https://example.com/login", `<h1>Opener</h1>`)
	mm2, cmd := m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	m = mm2.(Model)
	m, _ = step(t, m, cmd)
	if fb.inPopup || strings.Contains(m.View().Content, "[popup]") || m.cur.url != "https://example.com/login" {
		t.Fatalf("ctrl+w did not switch back: %s", m.cur.url)
	}
}

func TestPopupEventDuringActionLeavesItAlone(t *testing.T) {
	m, fb := ssoModel(t)
	m.loading = true
	mm, cmd := m.Update(browserEventMsg{engine.Event{Kind: engine.EventPopupOpened}})
	m = mm.(Model)
	if m.loading != true || fb.snapshots != 0 {
		t.Fatal("popup event cancelled the action in flight")
	}
	_ = cmd
}

func TestAppLinkPrompt(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		m, _ := ssoModel(t)
		m.cfg.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
		var got []string
		m.cfg.StartOpener = func(argv []string) error { got = argv; return nil }
		link := "com-okta-authenticator:/deviceChallenge?challenge=SECRET"
		mm, _ := m.Update(browserEventMsg{engine.Event{Kind: engine.EventAppLink, URL: link}})
		m = mm.(Model)
		view := m.View().Content
		if !strings.Contains(view, "open com-okta-authenticator link in another app? y/n") || strings.Contains(view, "SECRET") {
			t.Fatalf("prompt:\n%s", view)
		}
		m, _ = press(m, answer)
		if answer == "y" {
			if len(got) != 2 || got[1] != link || (got[0] != "open" && got[0] != "xdg-open") {
				t.Fatalf("opener argv %q", got)
			}
			if m.watch == nil {
				t.Error("no watch after handing off the link")
			}
		} else if got != nil {
			t.Fatal("opened without confirmation")
		}
		m.stopWatch()
	}
}

func TestLocalAccessPrompt(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		m, fb := ssoModel(t)
		mm, _ := m.Update(browserEventMsg{engine.Event{Kind: engine.EventLocalAccess, URL: "https://acme.example.com"}})
		m = mm.(Model)
		want := "https://acme.example.com wants to reach apps on this computer (Okta FastPass) and your local network. allow"
		if !strings.Contains(m.View().Content, want) {
			t.Fatalf("prompt:\n%s", m.View().Content)
		}
		m, cmd := press(m, answer)
		if answer == "y" {
			if len(fb.allowed) != 1 || fb.allowed[0] != "https://acme.example.com" || !m.loading {
				t.Fatalf("allowed %v, reloading %v", fb.allowed, m.loading)
			}
			_ = cmd
		} else if len(fb.allowed) != 0 {
			t.Fatal("allowed without confirmation")
		}
	}
}

func TestPromptsQueue(t *testing.T) {
	m, _ := ssoModel(t)
	for _, u := range []string{"msauth://a", "okta-verify://b"} {
		mm, _ := m.Update(browserEventMsg{engine.Event{Kind: engine.EventAppLink, URL: u}})
		m = mm.(Model)
	}
	if !strings.Contains(m.View().Content, "open msauth link") {
		t.Fatal("first prompt not shown")
	}
	m, _ = press(m, "n")
	if !strings.Contains(m.View().Content, "open okta-verify link") {
		t.Fatalf("second prompt not shown:\n%s", m.View().Content)
	}
}
