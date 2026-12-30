// Package fetch implements the browser's resource loading and HTTP state.
package fetch

import (
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/url"
	"golang.org/x/net/publicsuffix"
)

// Site returns the scheme and registrable domain for partitioning and SameSite.
func Site(u *url.URL) string {
	if u == nil || u.Origin() == "null" {
		return ""
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if net.ParseIP(host) == nil {
		if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
			host = domain
		}
	}
	return u.Protocol() + "//" + host
}

// CookieContext describes the browser context, including the entire redirect chain.
type CookieContext struct {
	TopLevelSite string
	CrossSite    bool
	Navigation   bool
	Method       string
}

// StoredCookie is the persistent form of a cookie. A zero expiry means session only.
type StoredCookie struct {
	Cookie        http.Cookie
	HostOnly      bool
	Partition     string
	Created, Used time.Time
}

// CookieStore replaces the persistent snapshot atomically. Implementations
// must protect the snapshot as credentials. Calls are serialized by Jar.
type CookieStore interface {
	Load() ([]StoredCookie, error)
	Save([]StoredCookie) error
}

type Jar struct {
	mu      sync.Mutex
	cookies []StoredCookie
	store   CookieStore
	now     func() time.Time
}

// NewJar ignores the store entirely in private sessions.
func NewJar(store CookieStore, private bool) (*Jar, error) {
	j := &Jar{now: time.Now}
	if private || store == nil {
		return j, nil
	}
	j.store = store
	cookies, err := store.Load()
	if err != nil {
		return nil, err
	}
	for _, c := range cookies {
		if c.Cookie.Expires.After(j.now()) && c.Cookie.Domain != "" && c.Cookie.Path != "" && !strings.ContainsAny(c.Cookie.Name+c.Cookie.Value, "\r\n;") && len(j.cookies) < 3000 {
			j.cookies = append(j.cookies, c)
		}
	}
	return j, nil
}

func domainMatch(host, domain string) bool {
	return host == domain || (net.ParseIP(host) == nil && strings.HasSuffix(host, "."+domain))
}

// publicSuffix reports whether domain is a registry such as co.uk, also when it
// is written with the dot of an absolute name.
func publicSuffix(domain string) bool {
	domain = strings.TrimSuffix(domain, ".")
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return suffix == domain
}

func pathMatch(path, scope string) bool {
	return path == scope || strings.HasPrefix(path, scope) && (strings.HasSuffix(scope, "/") || path[len(scope)] == '/')
}

func secureCookie(u *url.URL) bool {
	return u.Protocol() == "https:" || u.Protocol() == "http:" && loopback(u.Hostname())
}

func sameSite(u *url.URL, ctx CookieContext) bool {
	return !ctx.CrossSite && (ctx.TopLevelSite == "" || ctx.TopLevelSite == Site(u))
}

func parseCookie(u *url.URL, raw string, ctx CookieContext, script bool, now time.Time) (StoredCookie, bool) {
	var item StoredCookie
	if u == nil {
		return item, false
	}
	host := u.Hostname()
	if host == "" || !httpURL(u) {
		return item, false
	}
	c := cookieFields(raw)
	return validateCookie(u, c, ctx, script, now)
}

func validateCookie(u *url.URL, c *http.Cookie, ctx CookieContext, script bool, now time.Time) (StoredCookie, bool) {
	var item StoredCookie
	host := u.Hostname()
	if c == nil || script && c.HttpOnly || c.Secure && !secureCookie(u) {
		return item, false
	}
	if strings.HasPrefix(c.Domain, "..") || c.Domain == "." {
		return item, false
	}
	domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
	if domain != "" {
		if !domainMatch(host, domain) {
			return item, false
		}
		if publicSuffix(domain) {
			if host != domain {
				return item, false
			}
			domain = ""
		}
	}
	item.HostOnly = domain == ""
	if item.HostOnly {
		domain = host
	}
	name := strings.ToLower(c.Name)
	if name == "" && (strings.HasPrefix(strings.ToLower(c.Value), "__host-") || strings.HasPrefix(strings.ToLower(c.Value), "__secure-")) {
		return item, false
	}
	if (strings.HasPrefix(name, "__secure-") || strings.HasPrefix(name, "__host-")) && !c.Secure {
		return item, false
	}
	if strings.HasPrefix(name, "__host-") && (!item.HostOnly || c.Path != "/") {
		return item, false
	}
	if c.Partitioned {
		if !c.Secure || ctx.TopLevelSite == "" {
			return item, false
		}
		item.Partition = ctx.TopLevelSite
	}
	if c.SameSite == http.SameSiteNoneMode {
		if !c.Secure {
			return item, false
		}
	} else if !sameSite(u, ctx) && (script || !ctx.Navigation) {
		return item, false
	}
	if !strings.HasPrefix(c.Path, "/") {
		path := u.Pathname()
		c.Path = "/"
		if i := strings.LastIndexByte(path, '/'); i > 0 {
			c.Path = path[:i]
		}
	}
	limit := now.Add(400 * 24 * time.Hour)
	if c.MaxAge < 0 {
		c.Expires = now
	} else if c.MaxAge > 0 {
		c.Expires = now.Add(time.Duration(min(c.MaxAge, 400*86400)) * time.Second)
	} else if c.Expires.After(limit) {
		c.Expires = limit
	}
	c.Domain = domain
	c.Raw = ""
	c.Unparsed = nil
	item.Cookie = *c
	item.Created = now
	item.Used = now
	return item, true
}

func (j *Jar) prune(now time.Time) {
	j.cookies = slices.DeleteFunc(j.cookies, func(c StoredCookie) bool {
		return !c.Cookie.Expires.IsZero() && !c.Cookie.Expires.After(now)
	})
}

func (j *Jar) insert(u *url.URL, item StoredCookie, script bool, now time.Time) {
	c := item.Cookie
	replace := -1
	for i, old := range j.cookies {
		o := old.Cookie
		if o.Name != c.Name || old.Partition != item.Partition {
			continue
		}
		if !secureCookie(u) && o.Secure && (domainMatch(c.Domain, o.Domain) || domainMatch(o.Domain, c.Domain)) && pathMatch(c.Path, o.Path) {
			return
		}
		if o.Domain == c.Domain && o.Path == c.Path && item.HostOnly == old.HostOnly {
			if script && o.HttpOnly {
				return
			}
			replace = i
			item.Created = old.Created
		}
	}
	if replace >= 0 {
		j.cookies = slices.Delete(j.cookies, replace, replace+1)
	}
	if !c.Expires.IsZero() && !c.Expires.After(now) {
		return
	}
	j.cookies = append(j.cookies, item)
	j.evict(item)
}

func (j *Jar) evict(item StoredCookie) {
	domain := item.Cookie.Domain
	if d, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimSuffix(domain, ".")); err == nil {
		domain = d + domain[len(strings.TrimSuffix(domain, ".")):]
	}
	count, oldest := 0, -1
	for i, c := range j.cookies {
		if c.Partition != item.Partition || !domainMatch(c.Cookie.Domain, domain) {
			continue
		}
		count++
		if oldest < 0 || c.Used.Before(j.cookies[oldest].Used) {
			oldest = i
		}
	}
	if count > 180 {
		j.cookies = slices.Delete(j.cookies, oldest, oldest+1)
	}
	if len(j.cookies) > 3000 {
		oldest = 0
		for i, c := range j.cookies {
			if c.Used.Before(j.cookies[oldest].Used) {
				oldest = i
			}
		}
		j.cookies = slices.Delete(j.cookies, oldest, oldest+1)
	}
}

func (j *Jar) set(u *url.URL, lines []string, ctx CookieContext, script bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	j.prune(now)
	for _, raw := range lines {
		if item, ok := parseCookie(u, raw, ctx, script, now); ok {
			j.insert(u, item, script, now)
		}
	}
	return j.save()
}

func (j *Jar) save() error {
	if j.store == nil {
		return nil
	}
	var persistent []StoredCookie
	for _, item := range j.cookies {
		if !item.Cookie.Expires.IsZero() {
			persistent = append(persistent, item)
		}
	}
	return j.store.Save(persistent)
}

func (j *Jar) SetCookies(u *url.URL, lines []string, ctx CookieContext) error {
	return j.set(u, lines, ctx, false)
}
func (j *Jar) SetDocumentCookie(u *url.URL, line string, ctx CookieContext) error {
	return j.set(u, []string{line}, ctx, true)
}

func (j *Jar) matching(u *url.URL, ctx CookieContext, script bool) []StoredCookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	j.prune(now)
	if u == nil || !httpURL(u) {
		return nil
	}
	var matches []StoredCookie
	for i, item := range j.cookies {
		c := item.Cookie
		if script && c.HttpOnly || c.Secure && !secureCookie(u) || item.Partition != "" && item.Partition != ctx.TopLevelSite {
			continue
		}
		if !domainMatch(u.Hostname(), c.Domain) || item.HostOnly && u.Hostname() != c.Domain || !pathMatch(u.Pathname(), c.Path) {
			continue
		}
		if c.SameSite != http.SameSiteNoneMode && !sameSite(u, ctx) && (script || !ctx.Navigation || !safeMethod(ctx.Method) || c.SameSite == http.SameSiteStrictMode) {
			continue
		}
		j.cookies[i].Used = now
		matches = append(matches, item)
	}
	slices.SortStableFunc(matches, func(a, b StoredCookie) int {
		if delta := len(b.Cookie.Path) - len(a.Cookie.Path); delta != 0 {
			return delta
		}
		return a.Created.Compare(b.Created)
	})
	return matches
}

func (j *Jar) header(u *url.URL, ctx CookieContext, script bool) string {
	matches := j.matching(u, ctx, script)
	var pairs []string
	for _, item := range matches {
		if item.Cookie.Name == "" {
			pairs = append(pairs, item.Cookie.Value)
		} else {
			pairs = append(pairs, item.Cookie.Name+"="+item.Cookie.Value)
		}
	}
	return strings.Join(pairs, "; ")
}

func (j *Jar) CookieHeader(u *url.URL, ctx CookieContext) string   { return j.header(u, ctx, false) }
func (j *Jar) DocumentCookie(u *url.URL, ctx CookieContext) string { return j.header(u, ctx, true) }

func safeMethod(method string) bool {
	switch method {
	case "GET", "HEAD", "OPTIONS", "TRACE":
		return true
	}
	return false
}

func loopback(host string) bool {
	host = strings.TrimSuffix(host, ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

// HostCookies works on the cookies associated with a document, including
// HttpOnly cookies. It is only called by the broker's host connection.
func (j *Jar) HostCookies(u *url.URL, ctx CookieContext, add *http.Cookie, del *string) ([]http.Cookie, bool, error) {
	ctx.Navigation = true
	if add == nil && del == nil {
		var result []http.Cookie
		for _, item := range j.matching(u, ctx, false) {
			result = append(result, item.Cookie)
		}
		return result, false, nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	j.prune(now)
	if add != nil {
		item, ok := validateCookie(u, add, ctx, false, now)
		if !ok {
			return nil, true, nil
		}
		j.insert(u, item, false, now)
	} else {
		j.cookies = slices.DeleteFunc(j.cookies, func(item StoredCookie) bool {
			c := item.Cookie
			return (*del == "" || c.Name == *del) && (!c.Secure || secureCookie(u)) &&
				(item.Partition == "" || item.Partition == ctx.TopLevelSite) && domainMatch(u.Hostname(), c.Domain) &&
				(!item.HostOnly || u.Hostname() == c.Domain) && pathMatch(u.Pathname(), c.Path)
		})
	}
	return nil, false, j.save()
}
