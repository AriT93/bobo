package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// Local network access lets a page reach services on this computer, such
// as Okta Verify for FastPass, which listens on a loopback port. Chromium
// asks the user before it allows that. Headless Chromium cannot ask, so
// the request fails. bobo grants the permission only to origins on the
// allowlist (config [sso] local_access) or that the user approved for the
// session. A grant lets the site probe local services, so none is given
// by default.

// lnaPermissions are the permission names Chromium has used for the
// prompt. Chrome 158 uses loopback-network for 127.0.0.1 and localhost,
// and local-network for the LAN. Unknown names are ignored.
var lnaPermissions = []string{"loopback-network", "local-network", "local-network-access"}

// ValidOriginPattern checks one allowlist entry: an http(s) origin, with
// an optional "*." in front of the host, and no path.
func ValidOriginPattern(p string) error {
	scheme, rest, ok := strings.Cut(p, "://")
	if !ok || (scheme != "https" && scheme != "http") {
		return errors.New("want an origin such as https://*.okta.com")
	}
	host := strings.TrimPrefix(rest, "*.")
	if host == "" || strings.ContainsAny(host, "/?#*@ ") {
		return errors.New("want an origin such as https://*.okta.com, with no path")
	}
	if u, err := url.Parse(scheme + "://" + host); err != nil || u.Hostname() == "" {
		return errors.New("want an origin such as https://*.okta.com")
	}
	return nil
}

// MatchOrigin reports whether origin (scheme://host[:port]) matches the
// allowlist pattern. "https://*.okta.com" matches every subdomain of
// okta.com, but not okta.com itself.
func MatchOrigin(pattern, origin string) bool {
	o := normOrigin(origin)
	if o == "" {
		return false
	}
	scheme, rest, ok := strings.Cut(strings.ToLower(pattern), "://")
	if !ok {
		return false
	}
	if wild, found := strings.CutPrefix(rest, "*."); found {
		p := normOrigin(scheme + "://x." + wild)
		if p == "" {
			return false
		}
		suffix := strings.TrimPrefix(p, scheme+"://x")
		return strings.HasPrefix(o, scheme+"://") && strings.HasSuffix(o, suffix) && len(o) > len(scheme+"://")+len(suffix)
	}
	return o == normOrigin(scheme+"://"+rest)
}

// localAccess is the per-session state. Only the top-level Browser keeps it.
type localAccess struct {
	mu       sync.Mutex
	patterns []string
	allowed  map[string]bool // origins approved for this session
	granted  map[string]bool // origins already granted in Chromium
	reported map[string]bool // origins already reported as blocked
	docs     map[network.RequestID]string
}

func (l *localAccess) init(patterns []string) {
	l.patterns = append([]string(nil), patterns...)
	l.allowed = map[string]bool{}
	l.granted = map[string]bool{}
	l.reported = map[string]bool{}
	l.docs = map[network.RequestID]string{}
}

func (l *localAccess) allows(origin string) bool {
	if l.allowed[origin] {
		return true
	}
	for _, p := range l.patterns {
		if MatchOrigin(p, origin) {
			return true
		}
	}
	return false
}

// grantLocal gives origin the local network permission in this tab's
// browser context. It does nothing for an origin that is not allowed.
func (b *Browser) grantLocal(origin string) {
	r := b.root()
	r.local.mu.Lock()
	if origin == "" || r.local.granted[origin] || !r.local.allows(origin) {
		r.local.mu.Unlock()
		return
	}
	r.local.granted[origin] = true
	r.local.mu.Unlock()
	c := chromedp.FromContext(b.tab)
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(b.tab, 5*time.Second)
	defer cancel()
	for _, name := range lnaPermissions {
		_, _ = chromedp.CallBrowser(ctx, cdpbrowser.SetPermission, cdpbrowser.SetPermissionParams{
			Permission: &cdpbrowser.PermissionDescriptor{Name: name}, Setting: cdpbrowser.PermissionSettingGranted,
			Origin: origin, BrowserContextID: c.BrowserContextID})
	}
}

// AllowLocalAccess approves origin for the rest of the session and grants
// the permission. Reload the page so it probes again.
func (b *Browser) AllowLocalAccess(origin string) error {
	o := normOrigin(origin)
	if o == "" {
		return fmt.Errorf("not an http(s) origin")
	}
	r := b.root()
	r.local.mu.Lock()
	r.local.allowed[o] = true
	r.local.mu.Unlock()
	b.active().grantLocal(o)
	return nil
}

// isLocalHost reports whether a request URL goes to this computer or the
// local network.
func isLocalHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// noteLocalRequest remembers which document sent a request to this
// computer, so a refusal can name the origin.
func (b *Browser) noteLocalRequest(e *network.EventRequestWillBeSent) {
	if e.Request == nil || !isLocalHost(e.Request.URL) {
		return
	}
	r := b.root()
	r.local.mu.Lock()
	if len(r.local.docs) > 256 {
		clear(r.local.docs)
	}
	r.local.docs[e.RequestID] = e.DocumentURL
	r.local.mu.Unlock()
}

// noteLocalFailure reports a request that Chromium refused for lack of the
// local network permission, once per origin.
func (b *Browser) noteLocalFailure(e *network.EventLoadingFailed) {
	r := b.root()
	r.local.mu.Lock()
	doc, ok := r.local.docs[e.RequestID]
	delete(r.local.docs, e.RequestID)
	if !ok || e.CorsErrorStatus == nil {
		r.local.mu.Unlock()
		return
	}
	switch e.CorsErrorStatus.CorsError {
	case network.CorsErrorLocalNetworkAccessPermissionDenied, network.CorsErrorInvalidLocalNetworkAccess, network.CorsErrorInsecureLocalNetwork:
	default:
		r.local.mu.Unlock()
		return
	}
	origin := normOrigin(doc)
	if origin == "" || r.local.reported[origin] || r.local.allows(origin) {
		r.local.mu.Unlock()
		return
	}
	r.local.reported[origin] = true
	r.local.mu.Unlock()
	go b.emit(Event{Kind: EventLocalAccess, URL: origin})
}
