package ui

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/secrets"
)

// AuthRequest is one HTTP authentication challenge waiting for an answer.
type AuthRequest struct {
	Challenge browser.AuthChallenge
	reply     chan browser.AuthResponse // buffered; answered at most once
	// blocked marks a challenge that was refused without a prompt; the
	// model only reports it.
	blocked bool
}

func (r *AuthRequest) answer(resp browser.AuthResponse) {
	select {
	case r.reply <- resp:
	default:
	}
}

// AuthBroker carries challenges from the browser goroutine to the UI. Its
// Handle method is the browser.AuthHandler; the Model drains Requests.
type AuthBroker struct {
	ch chan *AuthRequest
}

// NewAuthBroker returns a broker to pass to both browser.Options and
// Config.Auth.
func NewAuthBroker() *AuthBroker { return &AuthBroker{ch: make(chan *AuthRequest)} }

// Handle blocks until the user answers, or ctx ends (which cancels).
func (b *AuthBroker) Handle(ctx context.Context, c browser.AuthChallenge) browser.AuthResponse {
	req := &AuthRequest{Challenge: c, reply: make(chan browser.AuthResponse, 1)}
	cancelled := browser.AuthResponse{Cancel: true}
	select {
	case b.ch <- req:
	case <-ctx.Done():
		return cancelled
	}
	select {
	case resp := <-req.reply:
		return resp
	case <-ctx.Done():
		return cancelled
	}
}

// Blocked is the browser.Options.AuthBlocked hook: it tells the UI that a
// challenge was cancelled automatically so it can say so in the status line.
func (b *AuthBroker) Blocked(c browser.AuthChallenge) {
	go func() {
		select {
		case b.ch <- &AuthRequest{Challenge: c, blocked: true}:
		case <-time.After(5 * time.Second):
		}
	}()
}

type authRequestMsg struct{ req *AuthRequest }

// wait delivers the next challenge to the model; the model re-arms it.
func (b *AuthBroker) wait() tea.Cmd {
	return func() tea.Msg { return authRequestMsg{<-b.ch} }
}

// authLookupMsg carries the password manager search for a challenge's origin.
type authLookupMsg struct {
	req    *AuthRequest
	origin string
	items  []secrets.Item
	err    error
}

// authCredsMsg carries credentials fetched from the chosen item. It holds a
// secret, so it is never formatted or logged.
type authCredsMsg struct {
	req  *AuthRequest
	user string
	pass secrets.Secret
	err  error
}

// cleanText makes server-supplied text safe for the status line: no control
// characters, bounded length.
func cleanText(s string, limit int) string {
	var sb strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			continue
		}
		if n++; n > limit {
			sb.WriteString("…")
			break
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

func authLabel(c browser.AuthChallenge) string {
	who := cleanText(c.Origin, 60)
	if c.Proxy {
		who = "proxy " + who
	}
	if c.Realm != "" {
		who += " (" + cleanText(c.Realm, 40) + ")"
	}
	return who
}

// enqueueAuth adds a challenge and starts it when no other is active.
func (m *Model) enqueueAuth(req *AuthRequest) tea.Cmd {
	if req.blocked {
		m.authNote = "blocked sign-in request from " + authLabel(req.Challenge) + " (not the page you opened)"
		if !m.loading {
			m.setStatus(m.authNote, true)
			m.authNote = ""
		}
		return nil
	}
	m.authQueue = append(m.authQueue, req)
	return m.beginAuth()
}

// beginAuth starts the next queued challenge: offer saved logins first, then
// fall back to the username/password prompts.
func (m *Model) beginAuth() tea.Cmd {
	if m.authReq != nil || len(m.authQueue) == 0 {
		return nil
	}
	req := m.authQueue[0]
	m.authQueue = m.authQueue[1:]
	m.authReq = req
	origin := originOfURL(req.Challenge.Origin)
	// Never offer vault credentials over plain http (they would cross the
	// network in the clear), and do not re-offer after a rejection.
	if m.cfg.Vault == nil || req.Challenge.Retry || origin == "" || !secureForCredentials(origin) {
		return m.promptAuthUser()
	}
	vault := m.cfg.Vault
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		items, err := vault.Find(ctx, secrets.Lookup{URL: origin, HTTPAuth: true})
		return authLookupMsg{req: req, origin: origin, items: items, err: err}
	}
}

func (m *Model) handleAuthLookup(msg authLookupMsg) tea.Cmd {
	if msg.req != m.authReq {
		return nil
	}
	if msg.err != nil || len(msg.items) == 0 {
		return m.promptAuthUser()
	}
	m.pick = &picker{items: msg.items, auth: msg.req}
	m.pickOrigin = msg.origin
	m.refresh()
	m.vp.GotoTop()
	return nil
}

func (m *Model) handleAuthCreds(msg authCredsMsg) tea.Cmd {
	if msg.req != m.authReq {
		return nil
	}
	if msg.err != nil {
		if errors.Is(msg.err, secrets.ErrNotInstalled) || errors.Is(msg.err, secrets.ErrNotSignedIn) {
			m.setStatus(loginErrText(msg.err), true)
		} else {
			m.setStatus("saved login unavailable; enter credentials", true)
		}
		return m.promptAuthUser()
	}
	return m.finishAuth(browser.AuthResponse{Username: msg.user, Password: msg.pass.Reveal()})
}

// fetchAuthCreds reads the chosen item's credentials.
func (m *Model) fetchAuthCreds(req *AuthRequest, item secrets.Item) tea.Cmd {
	vault := m.cfg.Vault
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cr, err := vault.Credentials(ctx, item)
		return authCredsMsg{req: req, user: cr.Username, pass: cr.Password, err: err}
	}
}

func (m *Model) promptAuthUser() tea.Cmd {
	m.authUser = ""
	prompt := "user for " + authLabel(m.authReq.Challenge) + ": "
	if m.authInsecure() {
		prompt = "WARNING: unencrypted http, password is sent in clear. " + prompt
	}
	if m.authReq.Challenge.Retry {
		prompt = "rejected, try again. " + prompt
	}
	cmd := m.startInput(inputAuthUser, prompt, "")
	m.input.EchoMode = textinput.EchoNormal
	return cmd
}

// authInsecure reports whether the active challenge is for plain http to a
// non-loopback host, where a typed password crosses the network in clear.
func (m *Model) authInsecure() bool {
	return m.authReq != nil && !secureForCredentials(m.authReq.Challenge.Origin)
}

// promptAuthConfirm holds the typed password and asks for an explicit key
// before it is sent unencrypted.
func (m *Model) promptAuthConfirm() tea.Cmd {
	m.authPass = m.input.Value()
	return m.startInput(inputAuthConfirm, "UNENCRYPTED http to "+cleanText(m.authReq.Challenge.Origin, 60)+": send password in clear? y = send, any other key cancels ", "")
}

func (m *Model) promptAuthPass() tea.Cmd {
	cmd := m.startInput(inputAuthPass, "password: ", "")
	m.input.EchoMode = textinput.EchoPassword
	return cmd
}

// finishAuth answers the active challenge, wipes the prompt state and moves
// on to the next queued challenge.
func (m *Model) finishAuth(resp browser.AuthResponse) tea.Cmd {
	if m.authReq != nil {
		m.authReq.answer(resp)
	}
	m.authReq, m.authUser, m.authPass = nil, "", ""
	m.input.SetValue("")
	m.input.EchoMode = textinput.EchoNormal
	m.inputKind = inputNone
	m.input.Blur()
	return m.beginAuth()
}

// updateAuthInput handles enter and esc in the credential prompts.
func (m Model) updateAuthInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.inputKind == inputAuthConfirm {
		if msg.String() == "y" {
			return m, m.finishAuth(browser.AuthResponse{Username: m.authUser, Password: m.authPass}), true
		}
		cmd := m.finishAuth(browser.AuthResponse{Cancel: true})
		m.setStatus("authentication cancelled", false)
		return m, cmd, true
	}
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		cmd := m.finishAuth(browser.AuthResponse{Cancel: true})
		m.setStatus("authentication cancelled", false)
		return m, cmd, true
	case "enter":
		if m.inputKind == inputAuthUser {
			m.authUser = m.input.Value()
			return m, m.promptAuthPass(), true
		}
		if m.authInsecure() {
			return m, m.promptAuthConfirm(), true
		}
		resp := browser.AuthResponse{Username: m.authUser, Password: m.input.Value()}
		return m, m.finishAuth(resp), true
	}
	return m, nil, false
}

func (m *Model) authPickEnter(p *picker, item secrets.Item) tea.Cmd {
	m.pick = nil
	m.refresh()
	return m.fetchAuthCreds(p.auth, item)
}

func (m *Model) authPickEsc() tea.Cmd {
	m.pick = nil
	m.refresh()
	return m.promptAuthUser()
}
