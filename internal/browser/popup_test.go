package browser

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/chrometest"
	"git.turetzky.org/bobo/bobo/internal/idptest"
)

type eventLog struct {
	mu  sync.Mutex
	evs []Event
}

func (l *eventLog) add(e Event) {
	l.mu.Lock()
	l.evs = append(l.evs, e)
	l.mu.Unlock()
}

func (l *eventLog) has(k EventKind) (Event, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.evs {
		if e.Kind == k {
			return e, true
		}
	}
	return Event{}, false
}

func (l *eventLog) wait(t *testing.T, k EventKind) Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e, ok := l.has(k); ok {
			return e
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no event %d", k)
	return Event{}
}

func newEventBrowser(t *testing.T) (*Browser, *eventLog) {
	t.Helper()
	path := testChrome(t)
	log := &eventLog{}
	b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, OnEvent: log.add})
	chrometest.RequireStarted(t, err)
	t.Cleanup(b.Close)
	return b, log
}

func clickButton(t *testing.T, b *Browser, label string) {
	t.Helper()
	ctx := context.Background()
	fields, err := b.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields {
		if strings.Contains(f.Label, label) {
			if err := b.Activate(ctx, f, nil); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no button %q in %+v", label, fields)
}

func TestPopupFollowedAndClosed(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, log := newEventBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, idp.URL+"/login", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	clickButton(t, b, "Sign in with SSO")
	p, err := b.Snapshot(ctx, 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.URL, "/popup") || !b.InPopup() {
		t.Fatalf("snapshot shows %s, in popup %v; want the popup", p.URL, b.InPopup())
	}
	log.wait(t, EventPopupOpened)

	// Switching back and forth changes where operations go.
	if b.TogglePopup() || b.InPopup() {
		t.Fatal("toggle did not switch to the opener")
	}
	if u, _ := b.CurrentURL(ctx); !strings.HasSuffix(u, "/login") {
		t.Fatalf("opener URL %s", u)
	}
	if !b.TogglePopup() {
		t.Fatal("toggle did not switch back to the popup")
	}

	fields, err := b.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var user Field
	for _, f := range fields {
		if f.Name == "username" {
			user = f
		}
	}
	if err := b.FillField(ctx, user.Origin, user, "ada"); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, user.Origin, user); err != nil {
		t.Fatal(err)
	}
	p, err = b.Snapshot(ctx, 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.URL, "/done") || b.InPopup() || b.HasPopup() {
		t.Fatalf("after the popup closed: %s, in popup %v", p.URL, b.InPopup())
	}
	log.wait(t, EventPopupClosed)
	if strings.Contains(p.HTML, idptest.Token) {
		t.Fatal("the token reached the captured page")
	}
}

// A popup that a page opens by itself on load is not followed.
func TestPopupOnLoadIgnored(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, log := newEventBrowser(t)
	p, err := b.Load(context.Background(), idp.URL+"/ad", 10*time.Second, 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !strings.HasSuffix(p.URL, "/ad") || b.HasPopup() {
		t.Fatalf("load followed a popup: %s", p.URL)
	}
	if _, ok := log.has(EventPopupOpened); ok {
		t.Fatal("popup event for an ad popup")
	}
}

func TestNestedPopupReported(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, log := newEventBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, idp.URL+"/nest", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	clickButton(t, b, "Open")
	if p, err := b.Snapshot(ctx, 10*time.Second, 0); err != nil || !strings.HasSuffix(p.URL, "/nest-popup") {
		t.Fatalf("snapshot %v %v", p, err)
	}
	clickButton(t, b, "Open another")
	log.wait(t, EventPopupIgnored)
	if u, _ := b.CurrentURL(ctx); !strings.HasSuffix(u, "/nest-popup") {
		t.Fatalf("followed the nested popup to %s", u)
	}
}

func TestWaitChangeNavigatesAfterApproval(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, _ := newEventBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, idp.URL+"/push", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(500 * time.Millisecond); idp.Approve() }()
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := b.WaitChange(wctx, time.Now().Add(time.Hour))
	if err != nil || c != Navigated {
		t.Fatalf("WaitChange = %v, %v", c, err)
	}
	p, err := b.Capture(ctx, 0)
	if err != nil || !strings.HasSuffix(p.URL, "/done") {
		t.Fatalf("capture %v %v", p, err)
	}
}

func TestWaitChangeSeesNumberChallenge(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, _ := newEventBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, idp.URL+"/number", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	// Show the number only after WaitChange has taken its baseline. A
	// fixed timer in the page can fire before then on a slow runner (#184).
	go func() { time.Sleep(500 * time.Millisecond); idp.Reveal() }()
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := b.WaitChange(wctx, time.Time{})
	if err != nil || c != TextChanged {
		t.Fatalf("WaitChange = %v, %v", c, err)
	}
	p, err := b.Capture(ctx, 0)
	if err != nil || !strings.Contains(p.HTML, "Tap 42") {
		t.Fatalf("capture missed the number: %v", err)
	}
}

func TestWaitNavigationTimesOut(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, _ := newEventBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, idp.URL+"/done", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	_, err := b.WaitNavigation(ctx, 400*time.Millisecond)
	var nerr *NavWaitError
	if !errors.As(err, &nerr) {
		t.Fatalf("err = %v, want NavWaitError", err)
	}
}

func TestAppLinkReported(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	b, log := newEventBrowser(t)
	start := time.Now()
	p, err := b.Load(context.Background(), idp.URL+"/fastpass", 10*time.Second, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.HTML, "Opening Okta Verify") {
		t.Fatal("lost the page after the app link")
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("load took %v", d)
	}
	e := log.wait(t, EventAppLink)
	if e.URL != idptest.AppLink {
		t.Fatalf("app link %q", e.URL)
	}
}

func TestAppScheme(t *testing.T) {
	for raw, want := range map[string]bool{
		"com-okta-authenticator:/deviceChallenge?x=1": true,
		"okta-verify://x":               true,
		"msauth://code":                 true,
		"https://example.com":           false,
		"HTTP://example.com":            false,
		"data:text/html,x":              false,
		"about:blank":                   false,
		"javascript:void(0)":            false,
		"blob:https://x/1":              false,
		"chrome-error://chromewebdata/": false,
		"/relative":                     false,
		"1bad:x":                        false,
	} {
		if got := appScheme(raw); got != want {
			t.Errorf("appScheme(%q) = %v", raw, got)
		}
	}
}

func TestAppLinkLabel(t *testing.T) {
	for raw, want := range map[string]string{
		"com-okta-authenticator:/deviceChallenge?x=1":         "com-okta-authenticator:/deviceChallenge",
		"okta-verify://login.example.com/path?token=abc#frag": "okta-verify://login.example.com",
		"msauth:" + strings.Repeat("a", 60) + "?code=1":       "msauth:" + strings.Repeat("a", 40),
		"x-app:bad\x1b[31mtext":                               "x-app:bad[31mtext",
	} {
		if got := AppLinkLabel(raw); got != want {
			t.Errorf("AppLinkLabel(%q) = %q, want %q", raw, got, want)
		}
	}
}
