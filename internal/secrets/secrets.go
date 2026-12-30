// Package secrets provides password managers for browser login.
package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AriT93/bobo/internal/procenv"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

var (
	// ErrNotInstalled means the op binary was not found on PATH.
	ErrNotInstalled = errors.New("1Password CLI (op) not found on PATH")
	// ErrNotSignedIn means op is installed but cannot reach an unlocked
	// account: signed out, app locked or not running, or no integration.
	ErrNotSignedIn = errors.New("1Password is not signed in")
	// ErrNoPassword is returned with the username filled in when an item
	// has no password (useful for the first step of a two-step login).
	ErrNoPassword = errors.New("item has no password field")
)

// Secret is a string that refuses to show itself. Use Reveal at the single
// point where the value is handed to the browser.
type Secret string

func (Secret) String() string               { return "[redacted]" }
func (Secret) GoString() string             { return "secrets.Secret(redacted)" }
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (Secret) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

// Format makes every fmt verb print the redaction marker.
func (s Secret) Format(f fmt.State, _ rune) { fmt.Fprint(f, "[redacted]") }

// Reveal returns the underlying value.
func (s Secret) Reveal() string { return string(s) }

// Vault finds and fetches credentials from a password manager.
type Vault interface {
	Find(context.Context, Lookup) ([]Item, error)
	Credentials(context.Context, Item) (Credentials, error)
	OTP(context.Context, Item) (Secret, error)
}

// PasswordPromptVault asks the UI for a master password before its first lookup.
// The UI masks input and hands it directly to this session-scoped provider.
type PasswordPromptVault interface {
	NeedsPassword() bool
	SetPassword(string)
}

// Lookup describes the live page or HTTP authentication origin.
type Lookup struct {
	URL      string
	HTTPAuth bool
}

// Item holds the metadata needed to pick a login.
type Item struct {
	ID       string
	Title    string
	Username string // op's additional_information; usually the username, shown to pick between items
	Vault    string
	URLs     []string
	// Rank is zero for a provider-approved automatic match.
	lookup Lookup // search scope for providers that fetch by URL
	Rank   int
}

// Credentials are the sign-in values of one item.
type Credentials struct {
	Username string
	Password Secret
}

// Status describes the CLI's sign-in state. It carries no secrets.
type Status struct {
	Version  string
	SignedIn bool
	Account  string // account URL, when signed in
	Detail   string // short reason when not signed in
}

// Client runs op. The zero value uses "op" from PATH.
type Client struct {
	// Bin is the op executable; empty means "op".
	Bin string
	// Timeout bounds each op call (biometric prompts can be slow).
	Timeout time.Duration
}

func (c *Client) bin() string {
	if c.Bin != "" {
		return c.Bin
	}
	return "op"
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 30 * time.Second
}

// run executes op and returns stdout. Item commands may reveal secrets,
// so their error messages use only bobo's own text.
func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	path, err := exec.LookPath(c.bin())
	if err != nil {
		return nil, ErrNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = procenv.WithoutCredentials(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("op %s: %w", args[0], ctx.Err())
		}
		classified := classify(args[0], stderr.String(), err)
		if args[0] != "item" {
			return nil, classified
		}
		if errors.Is(classified, ErrNotSignedIn) {
			return nil, ErrNotSignedIn
		}
		return nil, fmt.Errorf("op item %s failed: %w", args[1], err)
	}
	return stdout.Bytes(), nil
}

var notSignedInHints = []string{
	"not currently signed in",
	"not signed in",
	"cannot connect to 1password app",
	"account is not signed in",
	"authorization prompt dismissed",
	"authentication required",
	"locked",
	"no accounts configured",
}

func classify(sub, stderr string, err error) error {
	msg := strings.TrimSpace(stderr)
	low := strings.ToLower(msg)
	for _, h := range notSignedInHints {
		if strings.Contains(low, h) {
			return fmt.Errorf("%w: %s", ErrNotSignedIn, lastLine(msg))
		}
	}
	if msg == "" {
		return fmt.Errorf("op %s: %w", sub, err)
	}
	return fmt.Errorf("op %s: %s", sub, lastLine(msg))
}

// lastLine trims op's "[ERROR] <timestamp>" prefix and keeps one line.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if i := strings.Index(l, "] "); strings.HasPrefix(l, "[") && i > 0 {
		l = l[i+2:]
		// Drop the "YYYY/MM/DD HH:MM:SS " timestamp.
		if len(l) > 20 && l[4] == '/' && l[7] == '/' {
			l = l[20:]
		}
	}
	return l
}

// Check reports whether op is installed and signed in. It never returns an
// error for the not-signed-in case; inspect Status instead.
func (c *Client) Check(ctx context.Context) Status {
	var st Status
	if out, err := c.run(ctx, "--version"); err == nil {
		st.Version = strings.TrimSpace(string(out))
	} else if errors.Is(err, ErrNotInstalled) {
		st.Detail = ErrNotInstalled.Error()
		return st
	}
	out, err := c.run(ctx, "whoami", "--format", "json")
	if err != nil {
		st.Detail = strings.TrimPrefix(err.Error(), ErrNotSignedIn.Error()+": ")
		return st
	}
	var who struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(out, &who)
	st.SignedIn, st.Account = true, who.URL
	return st
}

type listedItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Info  string `json:"additional_information"`
	Vault struct {
		Name string `json:"name"`
	} `json:"vault"`
	URLs []struct {
		Href string `json:"href"`
	} `json:"urls"`
}

// Find returns Login items whose URLs match pageURL, best match first.
func (c *Client) Find(ctx context.Context, lookup Lookup) ([]Item, error) {
	out, err := c.run(ctx, "item", "list", "--categories", "Login", "--format", "json")
	if err != nil {
		return nil, err
	}
	return matchItems(out, lookup.URL)
}

func matchItems(listJSON []byte, pageURL string) ([]Item, error) {
	var listed []listedItem
	if err := json.Unmarshal(listJSON, &listed); err != nil {
		return nil, errors.New("op item list: unexpected output")
	}
	if hostOf(pageURL) == "" {
		return nil, nil
	}
	var items []Item
	for _, li := range listed {
		it := Item{ID: li.ID, Title: li.Title, Username: li.Info, Vault: li.Vault.Name, Rank: -1}
		for _, u := range li.URLs {
			it.URLs = append(it.URLs, u.Href)
			if r := matchURL(pageURL, u.Href); r >= 0 && (it.Rank < 0 || r < it.Rank) {
				it.Rank = r
			}
		}
		if it.Rank >= 0 {
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Rank != items[j].Rank {
			return items[i].Rank < items[j].Rank
		}
		return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title)
	})
	return items, nil
}

// hostOf returns the lower-case hostname of a web URL, "" otherwise. A URL
// without a scheme is treated as https.
func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

// matchURL ranks an item URL for a page like matchRank, but gives 0, which
// allows filling without a question, only to the same service: the same port,
// and never http for an item saved with https.
func matchURL(page, item string) int {
	rank := matchRank(hostOf(page), hostOf(item))
	if rank == 0 && !sameService(page, item) {
		return 1
	}
	return rank
}

func sameService(page, item string) bool {
	p, err := url.Parse(strings.TrimSpace(page))
	if err != nil {
		return false
	}
	item = strings.TrimSpace(item)
	bare := !strings.Contains(item, "://")
	if bare {
		item = "https://" + item
	}
	i, err := url.Parse(item)
	if err != nil {
		return false
	}
	port := func(u *url.URL) string {
		switch {
		case u.Port() != "":
			return u.Port()
		case strings.EqualFold(u.Scheme, "http"):
			return "80"
		}
		return "443"
	}
	pageTLS, itemTLS := strings.EqualFold(p.Scheme, "https"), strings.EqualFold(i.Scheme, "https")
	switch {
	case bare && i.Port() != "": // host:port names a service, not a scheme
		return port(p) == i.Port()
	case pageTLS == itemTLS:
		return port(p) == port(i)
	}
	// A site saved with http that has moved to https.
	return pageTLS && port(p) == "443" && port(i) == "80"
}

// matchRank compares a page host with an item host: 0 exact, 1 same
// registrable domain, -1 no match.
func matchRank(page, item string) int {
	if page == "" || item == "" {
		return -1
	}
	if page == item {
		return 0
	}
	a, errA := publicsuffix.EffectiveTLDPlusOne(page)
	b, errB := publicsuffix.EffectiveTLDPlusOne(item)
	if errA == nil && errB == nil && a == b {
		return 1
	}
	return -1
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

type fieldJSON struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Purpose string `json:"purpose"`
	Value   string `json:"value"`
}

// Credentials fetches the username and password of one item. The value
// reaches this process only through op's stdout.
func (c *Client) Credentials(ctx context.Context, item Item) (Credentials, error) {
	id := item.ID
	if !idRe.MatchString(id) {
		return Credentials{}, errors.New("invalid item id")
	}
	out, err := c.run(ctx, "item", "get", id, "--fields", "label=username,label=password", "--format", "json", "--reveal")
	if err != nil {
		return Credentials{}, err
	}
	fields, err := parseFields(out)
	if err != nil {
		return Credentials{}, err
	}
	var cr Credentials
	for _, f := range fields {
		switch {
		case f.Purpose == "USERNAME" || strings.EqualFold(f.Label, "username") || f.ID == "username":
			cr.Username = f.Value
		case f.Purpose == "PASSWORD" || strings.EqualFold(f.Label, "password") || f.ID == "password":
			cr.Password = Secret(f.Value)
		}
	}
	if cr.Password == "" {
		return cr, ErrNoPassword
	}
	return cr, nil
}

// parseFields accepts op's output for one field (an object) or several (an
// array). Errors never include the output.
func parseFields(out []byte) ([]fieldJSON, error) {
	out = bytes.TrimSpace(out)
	var fields []fieldJSON
	if len(out) > 0 && out[0] == '{' {
		var f fieldJSON
		if err := json.Unmarshal(out, &f); err != nil {
			return nil, errors.New("op item get: unexpected output")
		}
		return []fieldJSON{f}, nil
	}
	if err := json.Unmarshal(out, &fields); err != nil {
		return nil, errors.New("op item get: unexpected output")
	}
	return fields, nil
}

// OTP returns the current one-time password of an item.
func (c *Client) OTP(ctx context.Context, item Item) (Secret, error) {
	id := item.ID
	if !idRe.MatchString(id) {
		return "", errors.New("invalid item id")
	}
	out, err := c.run(ctx, "item", "get", id, "--otp")
	if err != nil {
		return "", err
	}
	code := strings.TrimSpace(string(out))
	if code == "" {
		return "", errors.New("item has no one-time password")
	}
	return Secret(code), nil
}
