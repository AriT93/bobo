package fetch

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"golang.org/x/net/publicsuffix"
)

func loginCookie(c ipc.LoginCookie, now time.Time) (*url.URL, StoredCookie, bool) {
	var empty StoredCookie
	u, err := url.Parse("https://"+c.Domain, nil)
	if err != nil || u.Hostname() != c.Domain || u.Host() != c.Domain || u.Pathname() != "/" ||
		!strings.HasPrefix(c.Path, "/") || len(c.Path) > 1024 || len(c.Domain) > 1024 ||
		strings.ContainsAny(c.Path, ";\r\n\x00") || strings.ContainsAny(c.Name, "=;") || strings.Contains(c.Value, ";") {
		return nil, empty, false
	}
	pair := cookieFields(c.Name + "=" + c.Value)
	if pair == nil || pair.Name != c.Name || pair.Value != c.Value {
		return nil, empty, false
	}
	if !c.HostOnly {
		if suffix, _ := publicsuffix.PublicSuffix(c.Domain); suffix == c.Domain {
			return nil, empty, false
		}
		pair.Domain = c.Domain
	}
	pair.Path, pair.Secure, pair.HttpOnly = c.Path, c.Secure, c.HTTPOnly
	switch strings.ToLower(c.SameSite) {
	case "", "default", "unspecified":
		pair.SameSite = http.SameSiteDefaultMode
	case "none":
		pair.SameSite = http.SameSiteNoneMode
	case "lax":
		pair.SameSite = http.SameSiteLaxMode
	case "strict":
		pair.SameSite = http.SameSiteStrictMode
	default:
		return nil, empty, false
	}
	if c.Expiry != 0 {
		pair.Expires = time.Unix(c.Expiry, 0)
		if !pair.Expires.After(now) {
			return nil, empty, false
		}
	}
	if c.Partition != "" {
		top, err := url.Parse(c.Partition, nil)
		if err != nil || !httpURL(top) || Site(top) != c.Partition {
			return nil, empty, false
		}
		pair.Partitioned = true
	}
	item, ok := validateCookie(u, pair, CookieContext{Navigation: true, TopLevelSite: c.Partition}, false, now)
	return u, item, ok
}

// LoginSnapshot applies the normal eviction and replacement rules on a copy.
// The broker commits the result together with local storage.
func (j *Jar) LoginSnapshot(login ipc.Login) ([]StoredCookie, ipc.LoginResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	next := &Jar{cookies: slices.Clone(j.cookies)}
	now := j.now()
	next.prune(now)
	for _, c := range login.Cookies {
		if u, item, ok := loginCookie(c, now); ok {
			next.insert(u, item, false, now)
		}
	}
	var result ipc.LoginResult
	sites := map[string]bool{}
	for _, c := range next.cookies {
		if c.Used == now {
			result.Cookies++
			domain := c.Cookie.Domain
			if site, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
				domain = site
			}
			sites[domain] = true
		}
	}
	result.Sites = len(sites)
	result.Skipped = len(login.Cookies) - result.Cookies + login.Skipped
	return next.cookies, result
}

// RestoreLogin consumes a broker snapshot. Only persistent cookies go back
// to the regular cookie file.
func (j *Jar) RestoreLogin(cookies []StoredCookie) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = cookies
	j.prune(j.now())
	return j.save()
}
