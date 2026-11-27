package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/secrets"
)

// Filler drives forms on the live page. *browser.Browser satisfies it
// (through BrowserLoader); tests use a fake.
type Filler interface {
	FormFields(ctx context.Context) ([]browser.Field, error)
	FillField(ctx context.Context, selector, text string) error
	Submit(ctx context.Context, selector string) error
	Snapshot(ctx context.Context, timeout, settle time.Duration) (*browser.Page, error)
	CurrentURL(ctx context.Context) (string, error)
}

// Vault looks up logins. *secrets.Client satisfies it.
type Vault interface {
	Find(ctx context.Context, pageURL string) ([]secrets.Item, error)
	Credentials(ctx context.Context, id string) (secrets.Credentials, error)
	OTP(ctx context.Context, id string) (secrets.Secret, error)
}

// Fill/Submit/FormFields/Snapshot let BrowserLoader act as a Filler.
func (l BrowserLoader) FormFields(ctx context.Context) ([]browser.Field, error) {
	return l.B.FormFields(ctx)
}
func (l BrowserLoader) FillField(ctx context.Context, sel, text string) error {
	return l.B.FillField(ctx, sel, text)
}
func (l BrowserLoader) Submit(ctx context.Context, sel string) error { return l.B.Submit(ctx, sel) }
func (l BrowserLoader) CurrentURL(ctx context.Context) (string, error) {
	return l.B.CurrentURL(ctx)
}
func (l BrowserLoader) Snapshot(ctx context.Context, timeout, settle time.Duration) (*browser.Page, error) {
	return l.B.Snapshot(ctx, timeout, l.Settle)
}

type planKind int

const (
	planNone     planKind = iota
	planLogin             // username (optional) + password
	planUserOnly          // first step of a two-step login
	planOTP               // one-time code
)

// loginPlan says which fields on the page to fill. It holds no secrets.
type loginPlan struct {
	Kind       planKind
	User, Pass *browser.Field
	OTP        *browser.Field
}

var (
	otpRe  = regexp.MustCompile(`(?i)otp|totp|one.?time|verif|2fa|mfa|security.?code|auth.?code`)
	userRe = regexp.MustCompile(`(?i)user|e-?mail|login|account|identifier`)
)

func isTextual(t string) bool { return t == "text" || t == "email" || t == "tel" || t == "" }

func describe(f browser.Field) string { return f.Name + " " + f.ID + " " + f.Label }

// planFor inspects visible fields and decides what P should do.
func planFor(fields []browser.Field) loginPlan {
	var vis []*browser.Field
	for i := range fields {
		if fields[i].Visible {
			vis = append(vis, &fields[i])
		}
	}
	// Password page: the first current-password-ish field.
	for i, f := range vis {
		if !f.IsPassword() || f.Autocomplete == "new-password" {
			continue
		}
		plan := loginPlan{Kind: planLogin, Pass: f}
		// Username: closest preceding textual field in the same form,
		// preferring one marked autocomplete=username.
		for j := i - 1; j >= 0; j-- {
			c := vis[j]
			if c.Form != f.Form || !isTextual(c.Type) {
				continue
			}
			if plan.User == nil {
				plan.User = c
			}
			if c.Autocomplete == "username" {
				plan.User = c
				break
			}
		}
		return plan
	}
	for _, f := range vis {
		if isTextual(f.Type) && (f.Autocomplete == "one-time-code" || otpRe.MatchString(describe(*f))) {
			return loginPlan{Kind: planOTP, OTP: f}
		}
	}
	for _, f := range vis {
		if f.Type == "email" || (isTextual(f.Type) && (f.Autocomplete == "username" || userRe.MatchString(describe(*f)))) {
			return loginPlan{Kind: planUserOnly, User: f}
		}
	}
	return loginPlan{}
}

// fuzzy reports whether q is a case-insensitive subsequence of s.
func fuzzy(s, q string) bool {
	s, q = strings.ToLower(s), strings.ToLower(q)
	i := 0
	for _, r := range s {
		if i < len(q) && rune(q[i]) == r {
			i++
		}
	}
	return i == len(q)
}

// picker is the item chooser shown when several logins match.
type picker struct {
	plan   loginPlan
	items  []secrets.Item
	filter string
	cursor int
}

func (p *picker) visible() []secrets.Item {
	var out []secrets.Item
	for _, it := range p.items {
		if fuzzy(it.Title+" "+it.Username+" "+it.Vault, p.filter) {
			out = append(out, it)
		}
	}
	return out
}

func (p *picker) lines(host string) []string {
	lines := []string{
		styleBold("1Password logins for " + host),
		styleDim.Render("type to filter · ↑/↓ or ctrl+n/p move · enter fills and submits · esc cancels"),
		"filter: " + p.filter,
		"",
	}
	vis := p.visible()
	if len(vis) == 0 {
		return append(lines, styleDim.Render("no matches"))
	}
	for i, it := range vis {
		mark := "  "
		if i == p.cursor {
			mark = "> "
		}
		row := fmt.Sprintf("%s%s", mark, it.Title)
		if it.Username != "" {
			row += "  (" + it.Username + ")"
		}
		if it.Vault != "" {
			row += "  " + styleDim.Render("["+it.Vault+"]")
		}
		if i == p.cursor {
			row = styleSel.Render(row)
		}
		lines = append(lines, row)
	}
	return lines
}

// loginLookupMsg carries the result of the field scan and item search.
type loginLookupMsg struct {
	seq   int
	plan  loginPlan
	items []secrets.Item
	host  string
	err   error
}

func hostOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// secureForCredentials reports whether credentials may be sent to raw:
// https, or http to a loopback host for local testing.
func secureForCredentials(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}

// checkOrigin re-reads the live tab URL and refuses to continue unless it
// is still on host over a secure connection. It runs before every fill so
// a redirect between lookup and fill cannot receive the credentials.
func checkOrigin(ctx context.Context, f Filler, host string) error {
	live, err := f.CurrentURL(ctx)
	if err != nil {
		return fmt.Errorf("check page origin: %w", err)
	}
	if h := hostOfURL(live); h != host {
		return fmt.Errorf("page moved to %s; not filling credentials for %s", h, host)
	}
	if !secureForCredentials(live) {
		return errors.New("refusing to fill credentials over an insecure connection")
	}
	return nil
}

// startLogin handles P: scan the page, find matching items, then either
// fill straight away (one match or a remembered item) or open the picker.
func (m *Model) startLogin() tea.Cmd {
	if m.cur == nil {
		m.setStatus("no page to log in to", true)
		return nil
	}
	if m.cfg.Vault == nil {
		m.setStatus("1Password support is not configured", true)
		return nil
	}
	filler, ok := m.loader.(Filler)
	if !ok {
		m.setStatus("no browser session", true)
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	m.cancel = cancel
	m.seq++
	seq := m.seq
	m.loading, m.loadingTo = true, "1Password"
	m.setStatus("", false)
	vault, shown := m.cfg.Vault, m.cur.url
	return func() tea.Msg {
		// Match against the live tab, not the page on screen: they differ
		// after going back to a cached page or after a late redirect.
		pageURL, err := filler.CurrentURL(ctx)
		if err != nil {
			return loginLookupMsg{seq: seq, err: err}
		}
		host := hostOfURL(pageURL)
		if host != hostOfURL(shown) {
			return loginLookupMsg{seq: seq, err: fmt.Errorf("the browser tab is on %s, not this page; reload (R) first", host)}
		}
		if !secureForCredentials(pageURL) {
			return loginLookupMsg{seq: seq, err: errors.New("refusing to fill credentials over an insecure connection")}
		}
		fields, err := filler.FormFields(ctx)
		if err != nil {
			return loginLookupMsg{seq: seq, err: err}
		}
		plan := planFor(fields)
		if plan.Kind == planNone {
			return loginLookupMsg{seq: seq, err: errors.New("no login form found on this page")}
		}
		items, err := vault.Find(ctx, pageURL)
		return loginLookupMsg{seq: seq, plan: plan, items: items, host: host, err: err}
	}
}

func (m *Model) handleLookup(msg loginLookupMsg) tea.Cmd {
	if msg.seq != m.seq {
		return nil
	}
	m.loading = false
	if msg.err != nil {
		m.setStatus(loginErrText(msg.err), true)
		return nil
	}
	if len(msg.items) == 0 {
		m.setStatus("no 1Password login matches "+msg.host, true)
		return nil
	}
	if last := m.lastItem[msg.host]; last != "" {
		for _, it := range msg.items {
			if it.ID == last {
				return m.runLogin(msg.plan, it, msg.host)
			}
		}
	}
	// Auto-fill only an exact host match; a same-site match (another
	// subdomain) goes through the picker so the user confirms it.
	if len(msg.items) == 1 && msg.items[0].Rank == 0 {
		return m.runLogin(msg.plan, msg.items[0], msg.host)
	}
	m.pick = &picker{plan: msg.plan, items: msg.items}
	m.pickHost = msg.host
	m.refresh()
	m.vp.GotoTop()
	return nil
}

func loginErrText(err error) string {
	switch {
	case errors.Is(err, secrets.ErrNotInstalled):
		return "1Password CLI (op) is not installed"
	case errors.Is(err, secrets.ErrNotSignedIn):
		return "1Password is not signed in: unlock the 1Password app or run `op signin`"
	}
	return "login failed: " + err.Error()
}

// updatePick handles keys while the picker is open.
func (m Model) updatePick(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.pick
	switch key := msg.String(); key {
	case "esc", "ctrl+g", "ctrl+c":
		m.pick = nil
		m.refresh()
		return m, nil
	case "up", "ctrl+p", "shift+tab":
		p.cursor = max(p.cursor-1, 0)
	case "down", "ctrl+n", "tab":
		p.cursor = min(p.cursor+1, max(len(p.visible())-1, 0))
	case "backspace":
		if r := []rune(p.filter); len(r) > 0 {
			p.filter = string(r[:len(r)-1])
			p.cursor = 0
		}
	case "enter":
		vis := p.visible()
		if p.cursor >= len(vis) {
			return m, nil
		}
		item, plan := vis[p.cursor], p.plan
		m.pick = nil
		m.refresh()
		return m, m.runLogin(plan, item, m.pickHost)
	default:
		if t := msg.Key().Text; t != "" {
			p.filter += t
			p.cursor = 0
		}
	}
	m.refresh()
	return m, nil
}

// runLogin fetches the credentials, fills the form, submits and captures
// the resulting page. Secret values live only inside this closure; the
// message returned to the model carries a page or an error, nothing else.
func (m *Model) runLogin(plan loginPlan, item secrets.Item, host string) tea.Cmd {
	filler := m.loader.(Filler)
	vault := m.cfg.Vault
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.seq++
	seq := m.seq
	m.loading, m.loadingTo = true, "1Password login: "+item.Title
	m.lastItem[host] = item.ID
	mode := m.mode
	timeout, settle := m.cfg.LoginTimeout, m.cfg.LoginSettle
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return func() tea.Msg {
		var submitSel string
		switch plan.Kind {
		case planOTP:
			code, err := vault.OTP(ctx, item.ID)
			if err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			if err := checkOrigin(ctx, filler, host); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			if err := filler.FillField(ctx, plan.OTP.Selector, code.Reveal()); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			submitSel = plan.OTP.Selector
		case planUserOnly:
			cr, err := vault.Credentials(ctx, item.ID)
			if err != nil && !errors.Is(err, secrets.ErrNoPassword) {
				return loadedMsg{seq: seq, err: err}
			}
			if cr.Username == "" {
				return loadedMsg{seq: seq, err: errors.New("item has no username")}
			}
			if err := checkOrigin(ctx, filler, host); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			if err := filler.FillField(ctx, plan.User.Selector, cr.Username); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			submitSel = plan.User.Selector
		default:
			cr, err := vault.Credentials(ctx, item.ID)
			if err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			if plan.User != nil && cr.Username != "" {
				if err := checkOrigin(ctx, filler, host); err != nil {
					return loadedMsg{seq: seq, err: err}
				}
				if err := filler.FillField(ctx, plan.User.Selector, cr.Username); err != nil {
					return loadedMsg{seq: seq, err: err}
				}
			}
			if err := checkOrigin(ctx, filler, host); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			if err := filler.FillField(ctx, plan.Pass.Selector, cr.Password.Reveal()); err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			submitSel = plan.Pass.Selector
		}
		if err := filler.Submit(ctx, submitSel); err != nil {
			return loadedMsg{seq: seq, err: err}
		}
		page, err := filler.Snapshot(ctx, timeout, settle)
		if err != nil {
			return loadedMsg{seq: seq, err: err}
		}
		parsed, err := reader.Parse(page.HTML, page.URL, page.Title)
		if err != nil {
			return loadedMsg{seq: seq, err: err}
		}
		return loadedMsg{seq: seq, entry: &entry{url: page.URL, page: page, parsed: parsed, mode: mode}}
	}
}
