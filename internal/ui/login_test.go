package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/secrets"
)

const fakePW = "FAKE-PW-do-not-leak"

type fakeBrowser struct {
	fields  []engine.Field
	filled  map[string]string
	submit  string
	after   *engine.Page
	fieldsE error
	live    string   // live tab URL; defaults to the login page
	liveSeq []string // successive live URLs, last one repeats; overrides live
}

func (f *fakeBrowser) CurrentURL(context.Context) (string, error) {
	if len(f.liveSeq) > 0 {
		u := f.liveSeq[0]
		if len(f.liveSeq) > 1 {
			f.liveSeq = f.liveSeq[1:]
		}
		return u, nil
	}
	if f.live != "" {
		return f.live, nil
	}
	return "https://example.com/login", nil
}

func (f *fakeBrowser) Load(ctx context.Context, url string) (*engine.Page, error) {
	return page("https://example.com/login", "<html><body><p>login</p></body></html>"), nil
}
func (f *fakeBrowser) FormFields(context.Context) ([]engine.Field, error) {
	out := make([]engine.Field, len(f.fields))
	copy(out, f.fields)
	for i := range out {
		if out[i].Origin == "" {
			out[i].Origin = "https://example.com"
		}
		out[i].Doc = "doc1"
	}
	return out, f.fieldsE
}
func (f *fakeBrowser) FillField(_ context.Context, origin string, fld engine.Field, text string) error {
	if fld.Origin != origin {
		return engine.ErrFillAborted
	}
	if f.filled == nil {
		f.filled = map[string]string{}
	}
	f.filled[fld.Selector] = text
	return nil
}
func (f *fakeBrowser) Submit(_ context.Context, origin string, field engine.Field) error {
	if origin == "" || field.Origin != origin || field.Doc == "" {
		return engine.ErrFillAborted
	}
	f.submit = field.Selector
	return nil
}
func (f *fakeBrowser) Snapshot(context.Context, time.Duration, time.Duration) (*engine.Page, error) {
	return f.after, nil
}

func page(url, html string) *engine.Page {
	return &engine.Page{URL: url, Title: "t", HTML: html}
}

type fakeVault struct {
	items []secrets.Item
	err   error
}

func (v fakeVault) Find(context.Context, secrets.Lookup) ([]secrets.Item, error) {
	return v.items, v.err
}
func (v fakeVault) Credentials(context.Context, secrets.Item) (secrets.Credentials, error) {
	return secrets.Credentials{Username: "alice@example.test", Password: secrets.Secret(fakePW)}, nil
}
func (v fakeVault) OTP(context.Context, secrets.Item) (secrets.Secret, error) { return "654321", nil }

var loginFields = []engine.Field{
	{Form: 0, Selector: "#u", Type: "text", Name: "user", Autocomplete: "username", Visible: true},
	{Form: 0, Selector: "#p", Type: "password", Name: "pass", Visible: true},
	{Form: 1, Selector: "#q", Type: "text", Name: "q", Visible: true},
}

func newLoggedModel(t *testing.T, fb *fakeBrowser, v fakeVault) Model {
	t.Helper()
	m := New(Config{Loader: fb, Vault: v, StartURL: "https://example.com/login"})
	var mm tea.Model = m
	mm, _ = mm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	// Load the start page.
	cmd := (&m).load("https://example.com/login", false)
	mm, _ = m.Update(cmd())
	return mm.(Model)
}

// run feeds a command's message back into the model until no commands remain.
func run(m Model, cmd tea.Cmd) Model {
	for cmd != nil {
		msg := cmd()
		var mm tea.Model
		mm, cmd = m.Update(msg)
		m = mm.(Model)
	}
	return m
}

func key(s string) tea.KeyPressMsg {
	if len(s) == 1 {
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	panic(s)
}

func TestPlanFor(t *testing.T) {
	p := planFor(loginFields)
	if p.Kind != planLogin || p.User.Selector != "#u" || p.Pass.Selector != "#p" {
		t.Errorf("login plan: %+v", p)
	}
	// Hidden and new-password fields are ignored.
	p = planFor([]engine.Field{
		{Selector: "#h", Type: "password", Visible: false},
		{Selector: "#n", Type: "password", Autocomplete: "new-password", Visible: true},
	})
	if p.Kind != planNone {
		t.Errorf("want none: %+v", p)
	}
	p = planFor([]engine.Field{{Selector: "#c", Type: "text", Autocomplete: "one-time-code", Visible: true}})
	if p.Kind != planOTP || p.OTP.Selector != "#c" {
		t.Errorf("otp: %+v", p)
	}
	p = planFor([]engine.Field{{Selector: "#e", Type: "email", Name: "identifier", Visible: true}})
	if p.Kind != planUserOnly {
		t.Errorf("user-only: %+v", p)
	}
	// Search boxes are not logins.
	if p = planFor([]engine.Field{{Selector: "#q", Type: "search", Name: "q", Visible: true}}); p.Kind != planNone {
		t.Errorf("search box matched: %+v", p)
	}
	// Password-only second step.
	p = planFor([]engine.Field{{Selector: "#p", Type: "password", Visible: true}})
	if p.Kind != planLogin || p.User != nil {
		t.Errorf("password-only: %+v", p)
	}
}

func TestFuzzy(t *testing.T) {
	if !fuzzy("GitHub (alice)", "ghal") || fuzzy("GitHub", "xyz") || !fuzzy("abc", "") {
		t.Error("fuzzy wrong")
	}
}

func TestLoginSingleItem(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, after: page("https://example.com/home", "<html><body><h1>Welcome</h1><p>You are in and this is the logged-in page.</p></body></html>")}
	v := fakeVault{items: []secrets.Item{{ID: "aaa111", Title: "Example", Username: "alice"}}}
	m := newLoggedModel(t, fb, v)

	mm, cmd := updateSeq(m, ",", "a", "p")
	m = run(mm.(Model), cmd)

	if fb.filled["#u"] != "alice@example.test" || fb.filled["#p"] != fakePW || fb.submit != "#p" {
		t.Errorf("fill: %v submit=%q", fb.filled, fb.submit)
	}
	if m.cur.url != "https://example.com/home" {
		t.Errorf("did not show post-login page: %s", m.cur.url)
	}
	if m.lastItem["https://example.com"] != "aaa111" {
		t.Error("item not remembered")
	}
	screen := m.View().Content
	if strings.Contains(screen+m.status, fakePW) {
		t.Error("secret on screen")
	}
}

func TestLoginPicker(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, after: page("https://example.com/home", "<html><body><p>home page text here</p></body></html>")}
	v := fakeVault{items: []secrets.Item{
		{ID: "aaa111", Title: "Personal", Username: "alice"},
		{ID: "bbb222", Title: "Work", Username: "bob"},
	}}
	m := newLoggedModel(t, fb, v)
	mm, cmd := updateSeq(m, ",", "a", "p")
	m = run(mm.(Model), cmd)
	if m.pick == nil {
		t.Fatal("picker not opened for two matches")
	}
	if fb.submit != "" {
		t.Fatal("filled before choosing")
	}
	// Filter, then select.
	for _, k := range []string{"w", "o"} {
		mm, _ = m.Update(key(k))
		m = mm.(Model)
	}
	if got := m.pick.visible(); len(got) != 1 || got[0].ID != "bbb222" {
		t.Fatalf("filter: %+v", got)
	}
	if strings.Contains(m.View().Content, fakePW) {
		t.Error("secret in picker")
	}
	mm, cmd = m.Update(key("enter"))
	m = run(mm.(Model), cmd)
	if m.pick != nil || fb.submit != "#p" || m.lastItem["https://example.com"] != "bbb222" {
		t.Errorf("pick=%v submit=%q last=%v", m.pick, fb.submit, m.lastItem)
	}
}

func TestPickerCancel(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields}
	v := fakeVault{items: []secrets.Item{{ID: "a1", Title: "A"}, {ID: "b2", Title: "B"}}}
	m := newLoggedModel(t, fb, v)
	mm, cmd := updateSeq(m, ",", "a", "p")
	m = run(mm.(Model), cmd)
	mm, _ = m.Update(key("esc"))
	m = mm.(Model)
	if m.pick != nil || fb.submit != "" || len(fb.filled) != 0 {
		t.Error("cancel still filled")
	}
}

func TestLoginOTP(t *testing.T) {
	fb := &fakeBrowser{
		fields: []engine.Field{{Selector: "#c", Type: "text", Autocomplete: "one-time-code", Visible: true}},
		after:  page("https://example.com/ok", "<html><body><p>otp accepted and welcome</p></body></html>"),
	}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{{ID: "a1", Title: "A"}}})
	mm, cmd := updateSeq(m, ",", "a", "p")
	run(mm.(Model), cmd)
	if fb.filled["#c"] != "654321" || fb.submit != "#c" {
		t.Errorf("otp: %v %q", fb.filled, fb.submit)
	}
}

func TestLoginStatuses(t *testing.T) {
	cases := []struct {
		name   string
		fb     *fakeBrowser
		v      fakeVault
		expect string
	}{
		{"not signed in", &fakeBrowser{fields: loginFields}, fakeVault{err: secrets.ErrNotSignedIn}, "not signed in"},
		{"not installed", &fakeBrowser{fields: loginFields}, fakeVault{err: secrets.ErrNotInstalled}, "not installed"},
		{"no match", &fakeBrowser{fields: loginFields}, fakeVault{}, "no saved login matches"},
		{"no form", &fakeBrowser{}, fakeVault{items: []secrets.Item{{ID: "a"}}}, "no login form"},
		{"scan error", &fakeBrowser{fieldsE: errors.New("boom")}, fakeVault{}, "boom"},
	}
	for _, c := range cases {
		m := newLoggedModel(t, c.fb, c.v)
		mm, cmd := updateSeq(m, ",", "a", "p")
		m = run(mm.(Model), cmd)
		if !strings.Contains(m.status, c.expect) || !m.statusErr {
			t.Errorf("%s: status %q (err=%v)", c.name, m.status, m.statusErr)
		}
	}
}

func TestLoginWithoutVault(t *testing.T) {
	m := New(Config{Loader: &fakeBrowser{}})
	m.cur = &entry{url: "https://x.test"}
	mm, cmd := updateSeq(m, ",", "a", "p")
	if cmd != nil || !strings.Contains(mm.(Model).status, "not configured") {
		t.Errorf("status %q", mm.(Model).status)
	}
}

func exampleItem(rank int) secrets.Item {
	return secrets.Item{ID: "abc123", Title: "Example", Rank: rank}
}

// The live tab is not on the page shown (e.g. after going back to a
// cached page): nothing may be looked up or filled.
func TestLoginRefusesWhenLiveTabElsewhere(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, live: "https://evil.test/login"}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled despite origin mismatch: %v", fb.filled)
	}
	if !strings.Contains(m.status, "evil.test") {
		t.Errorf("status should name the live host: %q", m.status)
	}
}

// A redirect between lookup and fill must stop before any secret is typed.
func TestLoginStopsOnRedirectBeforeFill(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, liveSeq: []string{"https://example.com/login", "https://evil.test/phish"}}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled after redirect: %v", fb.filled)
	}
	if !strings.Contains(m.status, "page moved") {
		t.Errorf("status: %q", m.status)
	}
}

func TestLoginRefusesInsecureHTTP(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, live: "http://example.com/login"}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m.cur.url = "http://example.com/login"
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled over http: %v", fb.filled)
	}
	if !strings.Contains(m.status, "insecure") {
		t.Errorf("status: %q", m.status)
	}
	for _, u := range []string{"https://a.test", "http://localhost:8080/x", "http://127.0.0.1/"} {
		if !secureForCredentials(u) {
			t.Errorf("%s should be allowed", u)
		}
	}
}

// A single same-site (other subdomain) match opens the picker instead of
// filling straight away.
func TestLoginSameSiteMatchNeedsConfirmation(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(1)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("auto-filled a same-site match: %v", fb.filled)
	}
	if m.pick == nil {
		t.Fatal("picker not shown")
	}
}

func TestOriginOfURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Example.com/x":      "https://example.com",
		"https://example.com:443/x":  "https://example.com",
		"https://example.com:8443/x": "https://example.com:8443",
		"http://example.com:80/":     "http://example.com",
		"http://localhost:8080/":     "http://localhost:8080",
		"http://[::1]:9/":            "http://[::1]:9",
		"about:blank":                "",
		"file:///etc/passwd":         "",
		"https:///nohost":            "",
	} {
		if got := originOfURL(in); got != want {
			t.Errorf("originOfURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// Same host, different port is a different party: the tab moving from
// :443 to :8443 between lookup and fill must not receive credentials.
func TestLoginStopsOnPortChangeBeforeFill(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, liveSeq: []string{
		"https://example.com/login", "https://example.com/login", "https://example.com:8443/login"}}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 || fb.submit != "" {
		t.Fatalf("filled after port change: %v", fb.filled)
	}
	if !strings.Contains(m.status, "page moved") || !strings.Contains(m.status, ":8443") {
		t.Errorf("status: %q", m.status)
	}
}

// A tab already on another port than the page shown is refused outright.
func TestLoginRefusesWhenLiveTabOnOtherPort(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, live: "https://example.com:8443/login"}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled despite port mismatch: %v", fb.filled)
	}
	if !strings.Contains(m.status, ":8443") {
		t.Errorf("status: %q", m.status)
	}
}

// A scheme change on the same host (https -> http on loopback is still
// "secure" for testing) is a different origin and must be refused.
func TestLoginStopsOnSchemeChange(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, liveSeq: []string{
		"https://localhost/login", "https://localhost/login", "http://localhost/login"}}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m.cur.url = "https://localhost/login"
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled after scheme change: %v", fb.filled)
	}
}

// Fields scanned in a different origin than the one the tab reported must
// never be filled.
func TestLoginRefusesFieldsFromOtherOrigin(t *testing.T) {
	flds := append([]engine.Field(nil), loginFields...)
	for i := range flds {
		flds[i].Origin = "https://example.com:8443"
	}
	fb := &fakeBrowser{fields: flds}
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{exampleItem(0)}})
	m = run(m, (&m).startLogin())
	if len(fb.filled) != 0 {
		t.Fatalf("filled fields from another origin: %v", fb.filled)
	}
	if !strings.Contains(m.status, ":8443") {
		t.Errorf("status: %q", m.status)
	}
}

func TestLoginSplitOTP(t *testing.T) {
	fb := &fakeBrowser{after: page("https://example.com/ok", "<p>approved</p>")}
	for i := range 6 {
		fb.fields = append(fb.fields, engine.Field{Selector: fmt.Sprintf("#c%d", i), Type: "text", Visible: true, MaxLength: 1})
	}
	fb.fields[0].Autocomplete = "one-time-code"
	m := newLoggedModel(t, fb, fakeVault{items: []secrets.Item{{ID: "a1"}}})
	mm, cmd := updateSeq(m, ",", "a", "p")
	run(mm.(Model), cmd)
	for i, f := range fb.fields {
		if fb.filled[f.Selector] != "654321"[i:i+1] {
			t.Fatal("wrong digit", i)
		}
	}
	if fb.submit != "#c0" {
		t.Fatal("missing submit")
	}
}
