package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/secrets"
)

// Filler drives forms on the live page. Get one from fillerOf; tests use a
// fake.
type Filler interface {
	FormFields(ctx context.Context) ([]engine.Field, error)
	FillField(ctx context.Context, origin string, f engine.Field, text string) error
	Submit(ctx context.Context, origin string, f engine.Field) error
	Snapshot(ctx context.Context, timeout, settle time.Duration) (*engine.Page, error)
	CurrentURL(ctx context.Context) (string, error)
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
	User, Pass *engine.Field
	OTP        *engine.Field
	digits     []*engine.Field
}

var (
	otpRe  = regexp.MustCompile(`(?i)otp|totp|one.?time|verif|2fa|mfa|security.?code|auth.?code`)
	userRe = regexp.MustCompile(`(?i)user|e-?mail|login|account|identifier`)
)

func isTextual(t string) bool { return t == "text" || t == "email" || t == "tel" || t == "" }

func describe(f engine.Field) string { return f.Name + " " + f.ID + " " + f.Label }

// planFor inspects visible fields and decides what P should do.
func planFor(fields []engine.Field) loginPlan {
	var vis []*engine.Field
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
	for i, f := range vis {
		if isTextual(f.Type) && (f.Autocomplete == "one-time-code" || otpRe.MatchString(describe(*f))) {
			plan := loginPlan{Kind: planOTP, OTP: f}
			for _, digit := range vis[i:] {
				if digit.Form != f.Form || digit.MaxLength != 1 || digit.Disabled || !isTextual(digit.Type) {
					break
				}
				plan.digits = append(plan.digits, digit)
			}
			if len(plan.digits) != 6 {
				plan.digits = nil
			}
			return plan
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
	// auth, when set, makes the picker answer an HTTP auth challenge: enter
	// supplies the item's credentials and esc falls back to typing them.
	auth *AuthRequest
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

func (p *picker) lines(origin string) []string {
	title, hint := "Saved logins for "+origin, "type to filter · ↑/↓ or ctrl+n/p move · enter fills and submits · esc cancels"
	if p.auth != nil {
		title = "Saved logins for HTTP authentication at " + authLabel(p.auth.Challenge)
		hint = "type to filter · ↑/↓ or ctrl+n/p move · enter signs in · esc types credentials instead"
	}
	vis := p.visible()
	rows := make([]string, 0, len(vis))
	for _, it := range vis {
		row := it.Title
		if it.Username != "" {
			row += "  (" + it.Username + ")"
		}
		if it.Vault != "" {
			row += "  " + styleDim.Render("["+it.Vault+"]")
		}
		rows = append(rows, row)
	}
	return pickerListLines(title, hint, p.filter, rows, p.cursor, "no matches")
}

// pickerListLines shares the selectable-list layout used by login and command pickers.
func pickerListLines(title, hint, filter string, rows []string, cursor int, empty string) []string {
	lines := []string{styleBold(title), styleDim.Render(hint), "filter: " + filter, ""}
	if len(rows) == 0 {
		return append(lines, styleDim.Render(empty))
	}
	for i, row := range rows {
		if i == cursor {
			row = styleSel.Render("> " + row)
		} else {
			row = "  " + row
		}
		lines = append(lines, row)
	}
	return lines
}

// loginLookupMsg carries the result of the field scan and item search.
type loginLookupMsg struct {
	tabID  uint64
	seq    int
	plan   loginPlan
	items  []secrets.Item
	origin string // normalized origin the scan ran on; fills are bound to it
	err    error
}

// originOfURL returns the normalized web origin of raw: lower-case scheme,
// lower-case host and the effective port (omitted when it is the scheme's
// default), e.g. "https://example.com" or "https://example.com:8443". It
// returns "" for anything that is not a well-formed http(s) URL with a
// host. Credentials are bound to this value, never to the hostname alone,
// because another port or scheme on the same host is a different party.
func originOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return ""
	}
	port := u.Port()
	if port == "" || (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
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
// is still on origin (scheme, host and effective port) over a secure
// connection. It runs before every fill so a redirect between lookup and
// fill cannot receive the credentials.
func checkOrigin(ctx context.Context, f Filler, origin string) error {
	live, err := f.CurrentURL(ctx)
	if err != nil {
		return fmt.Errorf("check page origin: %w", err)
	}
	if o := originOfURL(live); o != origin {
		return fmt.Errorf("page moved to %s; not filling credentials for %s", o, origin)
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
	if m.cur.page != nil && m.cur.page.Cached {
		m.setStatus("reload (R) before using a saved login", true)
		return nil
	}
	if m.cfg.Vault == nil {
		m.setStatus("password manager is not configured", true)
		return nil
	}
	if vault, ok := m.cfg.Vault.(secrets.PasswordPromptVault); ok && vault.NeedsPassword() {
		cmd := m.startInput(inputVaultPass, "KeePassXC master password: ", "")
		m.input.EchoMode = textinput.EchoPassword
		return cmd
	}
	filler, ok := fillerOf(m.loader)
	if !ok {
		m.setStatus(lacks(m.loader, "filling forms", "no browser session"), true)
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	m.cancel = cancel
	m.seq++
	seq, tabID := m.seq, m.currentTabID()
	m.loading, m.loadingTo = true, "looking up saved logins"
	m.setStatus("", false)
	vault, shown := m.cfg.Vault, m.cur.url
	return func() tea.Msg {
		// Match against the live tab, not the page on screen: they differ
		// after going back to a cached page or after a late redirect.
		pageURL, err := filler.CurrentURL(ctx)
		if err != nil {
			return loginLookupMsg{tabID: tabID, seq: seq, err: err}
		}
		origin := originOfURL(pageURL)
		if origin == "" || origin != originOfURL(shown) {
			return loginLookupMsg{tabID: tabID, seq: seq, err: fmt.Errorf("the browser tab is on %s, not this page; reload (R) first", origin)}
		}
		if !secureForCredentials(pageURL) {
			return loginLookupMsg{tabID: tabID, seq: seq, err: errors.New("refusing to fill credentials over an insecure connection")}
		}
		fields, err := filler.FormFields(ctx)
		if err != nil {
			return loginLookupMsg{tabID: tabID, seq: seq, err: err}
		}
		// The scan ran after the origin check; make sure the tab did not
		// move in between, or the plan would describe another page.
		if err := checkOrigin(ctx, filler, origin); err != nil {
			return loginLookupMsg{tabID: tabID, seq: seq, err: err}
		}
		for _, f := range fields {
			if f.Origin != origin {
				return loginLookupMsg{tabID: tabID, seq: seq, err: fmt.Errorf("page moved to %s during the scan; not filling credentials for %s", f.Origin, origin)}
			}
		}
		plan := planFor(fields)
		if plan.Kind == planNone {
			return loginLookupMsg{tabID: tabID, seq: seq, err: errors.New("no login form found on this page")}
		}
		items, err := vault.Find(ctx, secrets.Lookup{URL: pageURL})
		return loginLookupMsg{tabID: tabID, seq: seq, plan: plan, items: items, origin: origin, err: err}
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
		m.setStatus("no saved login matches "+msg.origin, true)
		return nil
	}
	if last := m.lastItem[msg.origin]; last != "" {
		for _, it := range msg.items {
			if it.ID == last {
				return m.runLogin(msg.plan, it, msg.origin)
			}
		}
	}
	// Auto-fill only an exact host match; a same-site match (another
	// subdomain) goes through the picker so the user confirms it.
	if len(msg.items) == 1 && msg.items[0].Rank == 0 {
		return m.runLogin(msg.plan, msg.items[0], msg.origin)
	}
	m.pick = &picker{plan: msg.plan, items: msg.items}
	m.pickOrigin = msg.origin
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
		if p.auth != nil {
			return m, m.authPickEsc()
		}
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
		if p.auth != nil {
			return m, m.authPickEnter(p, item)
		}
		m.pick = nil
		m.refresh()
		return m, m.runLogin(plan, item, m.pickOrigin)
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
func (m *Model) runLogin(plan loginPlan, item secrets.Item, origin string) tea.Cmd {
	filler, ok := fillerOf(m.loader)
	if !ok {
		m.setStatus(lacks(m.loader, "filling forms", "no browser session"), true)
		return nil
	}
	vault := m.cfg.Vault
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.seq++
	seq, tabID := m.seq, m.currentTabID()
	m.loading, m.loadingTo = true, "signing in"
	m.lastItem[origin] = item.ID
	mode := m.mode
	site := m.siteSnapshot()
	timeout, settle := m.cfg.LoginTimeout, m.cfg.LoginSettle
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return func() tea.Msg {
		var submitField engine.Field
		switch plan.Kind {
		case planOTP:
			code, err := vault.OTP(ctx, item)
			if err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if err := checkOrigin(ctx, filler, origin); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if len(plan.digits) == 6 {
				if len(code.Reveal()) != 6 || strings.Trim(code.Reveal(), "0123456789") != "" {
					return loadedMsg{tabID: tabID, seq: seq, err: errors.New("expected a six-digit code")}
				}
				for i, digit := range plan.digits {
					if err := filler.FillField(ctx, origin, *digit, code.Reveal()[i:i+1]); err != nil {
						return loadedMsg{tabID: tabID, seq: seq, err: err}
					}
				}
			} else if err := filler.FillField(ctx, origin, *plan.OTP, code.Reveal()); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			submitField = *plan.OTP
		case planUserOnly:
			cr, err := vault.Credentials(ctx, item)
			if err != nil && !errors.Is(err, secrets.ErrNoPassword) {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if cr.Username == "" {
				return loadedMsg{tabID: tabID, seq: seq, err: errors.New("item has no username")}
			}
			if err := checkOrigin(ctx, filler, origin); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if err := filler.FillField(ctx, origin, *plan.User, cr.Username); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			submitField = *plan.User
		default:
			cr, err := vault.Credentials(ctx, item)
			if err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if plan.User != nil && cr.Username != "" {
				if err := checkOrigin(ctx, filler, origin); err != nil {
					return loadedMsg{tabID: tabID, seq: seq, err: err}
				}
				if err := filler.FillField(ctx, origin, *plan.User, cr.Username); err != nil {
					return loadedMsg{tabID: tabID, seq: seq, err: err}
				}
			}
			if err := checkOrigin(ctx, filler, origin); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			if err := filler.FillField(ctx, origin, *plan.Pass, cr.Password.Reveal()); err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err}
			}
			submitField = *plan.Pass
		}
		if err := filler.Submit(ctx, origin, submitField); err != nil {
			return loadedMsg{tabID: tabID, seq: seq, err: err}
		}
		page, err := filler.Snapshot(ctx, timeout, settle)
		if err != nil {
			return loadedMsg{tabID: tabID, seq: seq, err: err}
		}
		entry, err := site.entry(page, mode)
		if err != nil {
			return loadedMsg{tabID: tabID, seq: seq, err: err}
		}
		return loadedMsg{tabID: tabID, seq: seq, entry: entry, action: true}
	}
}
