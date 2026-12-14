package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/secrets"
)

func newAuthModel(t *testing.T, v secrets.Vault) (Model, *AuthBroker) {
	t.Helper()
	b := NewAuthBroker()
	m := New(Config{Loader: urlLoader{}, Vault: v, Auth: b})
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return mm.(Model), b
}

func newReq(c browser.AuthChallenge) *AuthRequest {
	return &AuthRequest{Challenge: c, reply: make(chan browser.AuthResponse, 1)}
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		mm, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = mm.(Model)
	}
	return m
}

func press(m Model, k string) (Model, tea.Cmd) {
	mm, cmd := m.Update(key(k))
	return mm.(Model), cmd
}

func reply(t *testing.T, r *AuthRequest) browser.AuthResponse {
	t.Helper()
	select {
	case resp := <-r.reply:
		return resp
	case <-time.After(time.Second):
		t.Fatal("challenge was not answered")
	}
	return browser.AuthResponse{}
}

var basicChallenge = browser.AuthChallenge{Origin: "https://wall.test", Realm: "vault", Scheme: "basic"}

func TestAuthPromptUsernameThenMaskedPassword(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	req := newReq(basicChallenge)
	mm, _ := m.Update(authRequestMsg{req})
	m = mm.(Model)
	if m.inputKind != inputAuthUser || !strings.Contains(m.input.Prompt, "wall.test") || !strings.Contains(m.input.Prompt, "vault") {
		t.Fatalf("no username prompt: kind=%v prompt=%q", m.inputKind, m.input.Prompt)
	}
	m = typeText(m, "alice")
	m, _ = press(m, "enter")
	if m.inputKind != inputAuthPass || m.input.EchoMode != textinput.EchoPassword {
		t.Fatalf("no masked password prompt: kind=%v echo=%v", m.inputKind, m.input.EchoMode)
	}
	m = typeText(m, fakePW)
	if screen := m.View().Content; strings.Contains(screen, fakePW) || strings.Contains(m.status, fakePW) {
		t.Fatal("typed password visible on screen")
	}
	m, _ = press(m, "enter")
	got := reply(t, req)
	if got.Cancel || got.Username != "alice" || got.Password != fakePW {
		t.Fatalf("response %+v", got)
	}
	if m.inputKind != inputNone || m.input.Value() != "" || m.authUser != "" || m.authReq != nil {
		t.Errorf("prompt state not wiped: kind=%v value=%q user=%q", m.inputKind, m.input.Value(), m.authUser)
	}
	if strings.Contains(m.View().Content+m.status, fakePW) {
		t.Error("password remained after submit")
	}
}

func TestAuthPromptEscCancels(t *testing.T) {
	for _, steps := range []string{"", "bob"} { // cancel at username, and at password
		m, _ := newAuthModel(t, nil)
		req := newReq(basicChallenge)
		mm, _ := m.Update(authRequestMsg{req})
		m = mm.(Model)
		if steps != "" {
			m = typeText(m, steps)
			m, _ = press(m, "enter")
		}
		m, _ = press(m, "esc")
		if got := reply(t, req); !got.Cancel || got.Password != "" {
			t.Fatalf("esc did not cancel: %+v", got)
		}
		if m.inputKind != inputNone || m.input.EchoMode != textinput.EchoNormal {
			t.Errorf("input not reset: %v echo=%v", m.inputKind, m.input.EchoMode)
		}
	}
}

func TestAuthQueuedChallengesAnsweredInOrder(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	a, b := newReq(basicChallenge), newReq(browser.AuthChallenge{Origin: "https://other.test"})
	mm, _ := m.Update(authRequestMsg{a})
	mm, _ = mm.(Model).Update(authRequestMsg{b})
	m = mm.(Model)
	m = typeText(m, "u1")
	m, _ = press(m, "enter")
	m = typeText(m, "p1")
	m, _ = press(m, "enter")
	if got := reply(t, a); got.Username != "u1" || got.Password != "p1" {
		t.Fatalf("first: %+v", got)
	}
	if m.inputKind != inputAuthUser || !strings.Contains(m.input.Prompt, "other.test") {
		t.Fatalf("second challenge not prompted: %v %q", m.inputKind, m.input.Prompt)
	}
	select {
	case <-b.reply:
		t.Fatal("second challenge answered early")
	default:
	}
}

func TestAuthRetryPromptSaysRejected(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	c := basicChallenge
	c.Retry = true
	mm, _ := m.Update(authRequestMsg{newReq(c)})
	if p := mm.(Model).input.Prompt; !strings.Contains(p, "rejected") {
		t.Errorf("prompt %q does not say the credentials were rejected", p)
	}
}

func TestAuthRealmIsSanitized(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	c := basicChallenge
	c.Realm = "x\x1b[2J\x07" + strings.Repeat("y", 500)
	mm, _ := m.Update(authRequestMsg{newReq(c)})
	p := mm.(Model).input.Prompt
	if strings.ContainsAny(p, "\x1b\x07") || len(p) > 200 {
		t.Errorf("realm not sanitized: %q", p)
	}
}

// With a matching 1Password item the picker is offered first; enter answers
// with the item's credentials without any typing.
func TestAuthOffersVaultItemFirst(t *testing.T) {
	v := fakeVault{items: []secrets.Item{{ID: "aaa111", Title: "Wall", Username: "alice"}}}
	m, _ := newAuthModel(t, v)
	req := newReq(basicChallenge)
	mm, cmd := m.Update(authRequestMsg{req})
	m = run(mm.(Model), dropWait(cmd))
	if m.pick == nil || m.pick.auth != req || m.inputKind != inputNone {
		t.Fatalf("picker not offered: pick=%v kind=%v", m.pick, m.inputKind)
	}
	if !strings.Contains(strings.Join(m.pick.lines(m.pickOrigin), "\n"), "HTTP authentication") {
		t.Error("picker does not say it is for HTTP authentication")
	}
	m, cmd = press(m, "enter")
	m = run(m, cmd)
	got := reply(t, req)
	if got.Cancel || got.Username != "alice@example.test" || got.Password != fakePW {
		t.Fatalf("response %+v", got)
	}
	if strings.Contains(m.View().Content+m.status, fakePW) || m.authReq != nil {
		t.Error("secret on screen or challenge still pending")
	}
}

// esc in the picker falls back to typing credentials.
func TestAuthVaultEscFallsBackToPrompt(t *testing.T) {
	v := fakeVault{items: []secrets.Item{{ID: "aaa111", Title: "Wall"}}}
	m, _ := newAuthModel(t, v)
	req := newReq(basicChallenge)
	mm, cmd := m.Update(authRequestMsg{req})
	m = run(mm.(Model), dropWait(cmd))
	m, _ = press(m, "esc")
	if m.pick != nil || m.inputKind != inputAuthUser {
		t.Fatalf("no manual prompt after esc: pick=%v kind=%v", m.pick, m.inputKind)
	}
}

func TestAuthNoVaultMatchGoesToPrompt(t *testing.T) {
	m, _ := newAuthModel(t, fakeVault{})
	mm, cmd := m.Update(authRequestMsg{newReq(basicChallenge)})
	m = run(mm.(Model), dropWait(cmd))
	if m.inputKind != inputAuthUser {
		t.Fatalf("kind=%v", m.inputKind)
	}
}

// Credentials are never taken from the vault for plain http (they would
// cross the network in clear), nor offered again after a rejection.
func TestAuthVaultSkippedForInsecureOrRetry(t *testing.T) {
	v := fakeVault{items: []secrets.Item{{ID: "aaa111", Title: "Wall"}}}
	for _, c := range []browser.AuthChallenge{
		{Origin: "http://wall.test"},
		{Origin: "https://wall.test", Retry: true},
	} {
		m, _ := newAuthModel(t, v)
		mm, cmd := m.Update(authRequestMsg{newReq(c)})
		m = run(mm.(Model), dropWait(cmd))
		if m.pick != nil || m.inputKind != inputAuthUser {
			t.Errorf("%+v: pick=%v kind=%v, want the manual prompt", c, m.pick, m.inputKind)
		}
	}
}

func TestBrokerHandleRoundTripAndCancel(t *testing.T) {
	b := NewAuthBroker()
	go func() {
		r := (<-b.ch)
		r.answer(browser.AuthResponse{Username: "u", Password: "p"})
	}()
	if got := b.Handle(context.Background(), basicChallenge); got.Username != "u" || got.Password != "p" {
		t.Fatalf("round trip: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := b.Handle(ctx, basicChallenge); !got.Cancel {
		t.Fatal("cancelled ctx did not cancel the challenge")
	}
}

// dropWait strips the broker's re-arming command from a batch: it blocks
// until the next challenge, which tests do not send.
func dropWait(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				if c == nil {
					continue
				}
				done := make(chan tea.Msg, 1)
				go func() { done <- c() }()
				select {
				case m := <-done:
					return m
				case <-time.After(100 * time.Millisecond):
				}
			}
			return nil
		}
		return msg
	}
}

// Typing a password for a plain-http origin shows a warning and needs an
// explicit y before anything is sent (#28).
func TestAuthHTTPWarnsAndRequiresConfirmation(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	req := newReq(browser.AuthChallenge{Origin: "http://wall.test", Realm: "vault"})
	mm, _ := m.Update(authRequestMsg{req})
	m = mm.(Model)
	if !strings.Contains(m.input.Prompt, "unencrypted") {
		t.Fatalf("no warning in username prompt: %q", m.input.Prompt)
	}
	m = typeText(m, "alice")
	m, _ = press(m, "enter")
	m = typeText(m, fakePW)
	m, _ = press(m, "enter")
	if m.inputKind != inputAuthConfirm || !strings.Contains(m.View().Content, "send password in clear") {
		t.Fatalf("no confirmation asked: kind=%v", m.inputKind)
	}
	select {
	case r := <-req.reply:
		t.Fatalf("answered before confirmation: %+v", r)
	default:
	}
	if strings.Contains(m.View().Content+m.status, fakePW) {
		t.Fatal("password on screen")
	}
	m, _ = press(m, "y")
	got := reply(t, req)
	if got.Cancel || got.Username != "alice" || got.Password != fakePW {
		t.Fatalf("response %+v", got)
	}
	if m.authPass != "" || m.authReq != nil {
		t.Error("password retained after sending")
	}
}

func TestAuthHTTPConfirmationDeclinedCancels(t *testing.T) {
	for _, k := range []string{"n", "esc", "enter"} {
		m, _ := newAuthModel(t, nil)
		req := newReq(browser.AuthChallenge{Origin: "http://wall.test"})
		mm, _ := m.Update(authRequestMsg{req})
		m = typeText(mm.(Model), "alice")
		m, _ = press(m, "enter")
		m = typeText(m, fakePW)
		m, _ = press(m, "enter")
		m, _ = press(m, k)
		if got := reply(t, req); !got.Cancel || got.Password != "" {
			t.Fatalf("key %q did not cancel: %+v", k, got)
		}
		if m.authPass != "" {
			t.Errorf("key %q: password retained", k)
		}
	}
}

func TestAuthLoopbackHTTPNeedsNoWarning(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	req := newReq(browser.AuthChallenge{Origin: "http://127.0.0.1:8080"})
	mm, _ := m.Update(authRequestMsg{req})
	m = mm.(Model)
	if strings.Contains(m.input.Prompt, "unencrypted") {
		t.Errorf("loopback warned: %q", m.input.Prompt)
	}
	m = typeText(m, "a")
	m, _ = press(m, "enter")
	m = typeText(m, "b")
	m, _ = press(m, "enter")
	if got := reply(t, req); got.Cancel || got.Password != "b" {
		t.Fatalf("response %+v", got)
	}
}

func TestAuthBlockedChallengeOnlyReports(t *testing.T) {
	m, _ := newAuthModel(t, nil)
	mm, _ := m.Update(authRequestMsg{&AuthRequest{Challenge: basicChallenge, blocked: true}})
	m = mm.(Model)
	if m.inputKind != inputNone || m.authReq != nil {
		t.Fatal("blocked challenge opened a prompt")
	}
	if !strings.Contains(m.status, "blocked sign-in request") || !strings.Contains(m.status, "wall.test") {
		t.Errorf("status %q", m.status)
	}
}
