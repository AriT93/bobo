package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/browser"
)

// SignIn is what the TUI needs for single sign-on: watching a page that
// changes by itself, popups, and local network access. BrowserLoader
// satisfies it; tests use a fake.
type SignIn interface {
	WaitChange(ctx context.Context, textAfter time.Time) (browser.Change, error)
	Capture(ctx context.Context, settle time.Duration) (*browser.Page, error)
	Snapshot(ctx context.Context, timeout, settle time.Duration) (*browser.Page, error)
	InPopup() bool
	HasPopup() bool
	TogglePopup() bool
	AllowLocalAccess(origin string) error
}

func (l BrowserLoader) WaitChange(ctx context.Context, textAfter time.Time) (browser.Change, error) {
	return l.B.WaitChange(ctx, textAfter)
}
func (l BrowserLoader) Capture(ctx context.Context, settle time.Duration) (*browser.Page, error) {
	return l.B.Capture(ctx, settle)
}
func (l BrowserLoader) InPopup() bool                        { return l.B.InPopup() }
func (l BrowserLoader) HasPopup() bool                       { return l.B.HasPopup() }
func (l BrowserLoader) TogglePopup() bool                    { return l.B.TogglePopup() }
func (l BrowserLoader) AllowLocalAccess(origin string) error { return l.B.AllowLocalAccess(origin) }

// EventBroker carries browser events to the UI. Its Handle method is
// browser.Options.OnEvent.
type EventBroker struct{ ch chan browser.Event }

// NewEventBroker returns a broker to pass to browser.Options and
// Config.Events.
func NewEventBroker() *EventBroker { return &EventBroker{ch: make(chan browser.Event, 16)} }

// Handle queues e without blocking the browser. Events beyond the buffer
// are dropped.
func (b *EventBroker) Handle(e browser.Event) {
	select {
	case b.ch <- e:
	default:
	}
}

type browserEventMsg struct{ ev browser.Event }

func (b *EventBroker) wait() tea.Cmd {
	return func() tea.Msg { return browserEventMsg{<-b.ch} }
}

// watchTextGap is the shortest time between re-captures of a page whose
// text keeps changing.
const watchTextGap = 2 * time.Second

// loginWatch is a running watch of a sign-in page.
type loginWatch struct {
	seq     int
	cancel  context.CancelFunc
	until   time.Time
	frame   int
	live    bool
	changed time.Time
}

type watchMsg struct {
	seq    int
	entry  *entry
	change browser.Change
	err    error
}

type watchTickMsg struct{ seq int }

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) signIn() (SignIn, bool) {
	s, ok := m.loader.(SignIn)
	return s, ok
}

func (m *Model) waitLogin() time.Duration {
	if m.cfg.WaitLogin > 0 {
		return m.cfg.WaitLogin
	}
	return 2 * time.Minute
}

// startWatch watches the live page for navigations and text changes it
// makes by itself, such as an Okta push page after approval, for
// -wait-login. It replaces a running watch.
func (m *Model) startWatch() tea.Cmd {
	if _, ok := m.signIn(); !ok || m.cur == nil {
		return nil
	}
	return m.startPageWatch(false, time.Now().Add(m.waitLogin()))
}

func (m *Model) startPageWatch(live bool, until time.Time) tea.Cmd {
	m.stopWatch()
	m.watchSeq++
	ctx, cancel := context.WithCancel(context.Background())
	m.watch = &loginWatch{seq: m.watchSeq, cancel: cancel, until: until, live: live}
	return tea.Batch(m.watchStep(ctx, time.Now()), m.watchTick())
}

func (m *Model) toggleLive() tea.Cmd {
	if m.watch != nil && m.watch.live {
		m.stopWatch()
		m.setStatus("live stopped", false)
		return nil
	}
	if m.cur == nil || m.cur.page == nil || m.cur.page.Cached || m.cfg.Cache.Offline ||
		!(strings.HasPrefix(m.cur.url, "http://") || strings.HasPrefix(m.cur.url, "https://")) {
		m.setStatus("live unavailable for offline or cached pages", true)
		return nil
	}
	if _, ok := m.signIn(); !ok {
		m.setStatus("live requires an active browser page", true)
		return nil
	}
	m.setStatus("live · waiting for changes", false)
	return m.startPageWatch(true, time.Time{})
}

// stopWatch ends the watch, if any.
func (m *Model) stopWatch() {
	if m.watch != nil {
		if m.watch.live && m.cur != nil && m.cur.page != nil && !m.cur.page.CacheExcluded && !m.cfg.Cache.Offline {
			m.cfg.Cache.Save(m.cur.url, m.cur.rule.WaitFor, m.cur.page)
		}
		m.watch.cancel()
		m.watch = nil
	}
}

func (m *Model) watchTick() tea.Cmd {
	seq := m.watchSeq
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return watchTickMsg{seq} })
}

// watchStep waits for one change and captures the page.
func (m *Model) watchStep(ctx context.Context, textAfter time.Time) tea.Cmd {
	s, _ := m.signIn()
	w := m.watch
	seq, mode := w.seq, m.cur.mode
	site := m.siteSnapshot()
	var cancel context.CancelFunc
	if !w.until.IsZero() {
		ctx, cancel = context.WithDeadline(ctx, w.until)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	return func() tea.Msg {
		defer cancel()
		change, err := s.WaitChange(ctx, textAfter)
		if err != nil {
			return watchMsg{seq: seq, err: err}
		}
		// Navigations are reported immediately by WaitChange, even when its
		// text-change throttle is in effect. Delay their capture too so a
		// burst of reloads is coalesced to at most one capture per second.
		if w.live && !w.changed.IsZero() {
			if delay := time.Until(w.changed.Add(time.Second)); delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return watchMsg{seq: seq, err: ctx.Err()}
				case <-timer.C:
				}
			}
		}
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer ccancel()
		var page *browser.Page
		if change == browser.TabChanged {
			page, err = s.Snapshot(cctx, 30*time.Second, 300*time.Millisecond)
		} else {
			page, err = s.Capture(cctx, 300*time.Millisecond)
		}
		if err != nil {
			return watchMsg{seq: seq, err: err}
		}
		e, err := site.entry(page, mode)
		return watchMsg{seq: seq, entry: e, change: change, err: err}
	}
}

// watched shows a page the watch captured. Text changes keep the scroll
// position, so a number challenge stays in view.
func (m *Model) watched(msg watchMsg) tea.Cmd {
	if m.watch == nil || msg.seq != m.watch.seq {
		return nil
	}
	if msg.err != nil {
		timedOut := errors.Is(msg.err, context.DeadlineExceeded)
		m.stopWatch()
		if timedOut {
			m.setStatus("stopped waiting for sign-in", false)
		}
		return nil
	}
	if m.loading {
		// The user started a load; it wins.
		m.stopWatch()
		return nil
	}
	if m.watch.live && m.cur != nil && msg.entry.page.URL != m.cur.url {
		m.stopWatch()
		m.pushHistory(msg.entry)
		m.show(msg.entry, 0)
		return nil
	}
	if m.cur != nil && msg.entry.page.URL == m.cur.url && msg.change != browser.TabChanged {
		wasBottom := m.vp.ScrollPercent() >= 0.999
		fraction := m.vp.ScrollPercent()
		y := m.vp.YOffset()
		msg.entry.mode = m.cur.mode
		msg.entry.fragment = m.cur.fragment
		m.cur = msg.entry
		m.show(msg.entry, y)
		if wasBottom {
			m.vp.GotoBottom()
		} else if m.watch.live {
			m.vp.SetYOffset(int(fraction * float64(max(0, m.vp.TotalLineCount()-m.vp.Height()))))
		}
	} else {
		m.pushHistory(msg.entry)
		m.show(msg.entry, 0)
	}
	if msg.change == browser.ClientNavigated {
		m.setStatus("client-side navigation captured", false)
	}
	if !m.watch.until.IsZero() && time.Now().After(m.watch.until) {
		m.stopWatch()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.watch.cancel()
	m.watch.cancel = cancel
	gap := watchTextGap
	if m.watch.live {
		gap = time.Second
	}
	if m.watch.live {
		m.watch.changed = time.Now()
		m.setStatus("live · updated just now", false)
	}
	return m.watchStep(ctx, time.Now().Add(gap))
}

// popupState reports the popup marker for the status line.
func (m *Model) popupLabel() string {
	if s, ok := m.signIn(); ok && s.InPopup() {
		return "[popup] "
	}
	return ""
}

// togglePopup is ctrl+w: switch between a popup and the page that opened it.
func (m *Model) togglePopup() tea.Cmd {
	s, ok := m.signIn()
	if !ok || !s.HasPopup() {
		m.setStatus("no popup open", false)
		return nil
	}
	if s.TogglePopup() {
		m.setStatus("popup; ctrl+w switches back", false)
	} else {
		m.setStatus("opener; ctrl+w switches to the popup", false)
	}
	return m.recaptureAndWatch(false)
}

// recaptureAndWatch shows the active tab and watches it. snapshot waits for
// a navigation that is under way, as after a popup closed.
func (m *Model) recaptureAndWatch(snapshot bool) tea.Cmd {
	s, ok := m.signIn()
	if !ok {
		return nil
	}
	m.stopWatch()
	m.cancelPending()
	m.seq++
	seq, mode := m.seq, m.mode
	if m.cur != nil {
		mode = m.cur.mode
	}
	site := m.siteSnapshot()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var page *browser.Page
		var err error
		if snapshot {
			page, err = s.Snapshot(ctx, 30*time.Second, 300*time.Millisecond)
		} else {
			page, err = s.Capture(ctx, 300*time.Millisecond)
		}
		if err != nil {
			return loadedMsg{seq: seq, err: err}
		}
		e, err := site.entry(page, mode)
		return loadedMsg{seq: seq, entry: e, err: err, action: true}
	}
}

// pendingPrompt is a y/n question about a browser event.
type pendingPrompt struct {
	ev browser.Event
}

// browserEvent handles a popup or app link event from the browser.
func (m *Model) browserEvent(ev browser.Event) tea.Cmd {
	switch ev.Kind {
	case browser.EventPopupOpened, browser.EventPopupClosed:
		if ev.Kind == browser.EventPopupOpened {
			m.setStatus("popup opened; ctrl+w switches back", false)
		} else {
			m.setStatus("popup closed", false)
		}
		// A form action in flight, or a running watch, captures the new
		// tab by itself.
		if m.loading || m.watch != nil {
			return nil
		}
		return m.recaptureAndWatch(true)
	case browser.EventPopupIgnored:
		m.setStatus("popup ignored: a popup opened another popup", true)
	case browser.EventAppLink, browser.EventLocalAccess:
		m.prompts = append(m.prompts, pendingPrompt{ev})
		return m.nextPrompt()
	}
	return nil
}

// nextPrompt opens the next queued question unless another prompt is open.
func (m *Model) nextPrompt() tea.Cmd {
	if len(m.prompts) == 0 || m.inputKind != inputNone || m.form != nil || m.pick != nil {
		return nil
	}
	p := m.prompts[0]
	m.prompts = m.prompts[1:]
	m.prompt = &p
	switch p.ev.Kind {
	case browser.EventAppLink:
		return m.startInput(inputConfirm, fmt.Sprintf("open %s link in another app? y/n ", cleanText(browser.Scheme(p.ev.URL), 40)), "")
	default:
		return m.startInput(inputConfirm, fmt.Sprintf("%s wants to reach apps on this computer (Okta FastPass). allow for this session? y/n ", cleanText(p.ev.URL, 60)), "")
	}
}

// updateConfirm answers the open y/n question. Any key but y says no.
func (m Model) updateConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.prompt
	m.prompt = nil
	m.inputKind = inputNone
	m.input.Blur()
	yes := msg.String() == "y"
	var cmd tea.Cmd
	switch {
	case p == nil:
	case p.ev.Kind == browser.EventAppLink && yes:
		start := m.cfg.StartOpener
		if start == nil {
			start = StartDetached
		}
		if err := start([]string{appOpener(), p.ev.URL}); err != nil {
			m.setStatus("could not open the app: "+err.Error(), true)
		} else {
			// The page polls until the app answers.
			m.setStatus("opened in another app", false)
			cmd = m.startWatch()
		}
	case p.ev.Kind == browser.EventAppLink:
		m.setStatus("app link not opened", false)
	case yes:
		s, ok := m.signIn()
		if !ok {
			break
		}
		if err := s.AllowLocalAccess(p.ev.URL); err != nil {
			m.setStatus(err.Error(), true)
			break
		}
		m.setStatus("allowed for this session; reloading", false)
		if m.cur != nil {
			cmd = m.load(m.cur.url, true)
		}
	default:
		m.setStatus("local access not allowed", false)
	}
	return m, tea.Batch(cmd, m.nextPrompt())
}

// appOpener is the command that hands a link to the system.
func appOpener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}
