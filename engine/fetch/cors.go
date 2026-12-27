package fetch

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func checkCORS(r *Request, h http.Header) error {
	if len(h.Values("Access-Control-Allow-Origin")) != 1 {
		return ErrCORS
	}
	origin := h.Get("Access-Control-Allow-Origin")
	if origin != r.Origin && (origin != "*" || r.Credentials == Include) {
		return ErrCORS
	}
	if r.Credentials == Include && (len(h.Values("Access-Control-Allow-Credentials")) != 1 || h.Get("Access-Control-Allow-Credentials") != "true") {
		return ErrCORS
	}
	return nil
}

func tokens(values []string, lower bool) map[string]bool {
	result := make(map[string]bool)
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if lower {
				part = strings.ToLower(part)
			}
			if token(part) {
				result[part] = true
			}
		}
	}
	return result
}

func exposed(h http.Header, credentials bool) http.Header {
	allowed := tokens(h.Values("Access-Control-Expose-Headers"), true)
	out := make(http.Header)
	for name, values := range h {
		key := strings.ToLower(name)
		switch key {
		case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
		default:
			if !allowed[key] && (!allowed["*"] || credentials) {
				continue
			}
		}
		out[name] = values
	}
	return out
}

type preflightKey struct {
	site, origin, url, method, headers string
	credentials                        Credentials
}

type preflightCache struct {
	mu      sync.Mutex
	entries map[preflightKey]time.Time
}

func (p *preflightCache) hit(key preflightKey) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.entries[key])
}

func (p *preflightCache) put(key preflightKey, age int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.entries) >= 512 || p.entries == nil {
		p.entries = make(map[preflightKey]time.Time)
	}
	p.entries[key] = time.Now().Add(time.Duration(min(age, 7200)) * time.Second)
}

func (c *Client) preflight(ctx context.Context, r *Request) error {
	unsafe := unsafeHeaders(r.Header)
	if simpleMethod(r.Method) && len(unsafe) == 0 {
		return nil
	}
	key := preflightKey{r.TopLevelSite, r.Origin, r.URL.Serialize(true), r.Method, strings.Join(unsafe, ","), r.Credentials}
	if c.preflights.hit(key) {
		return nil
	}
	headers := make(http.Header)
	headers.Set("Origin", r.Origin)
	headers.Set("Access-Control-Request-Method", r.Method)
	headers.Set("User-Agent", c.config.UserAgent)
	if len(unsafe) > 0 {
		headers.Set("Access-Control-Request-Headers", key.headers)
	}
	res, err := c.send(ctx, r, "OPTIONS", headers)
	if err != nil {
		return err
	}
	res.Body.Close()
	h := res.Header
	if res.Status < 200 || res.Status >= 300 || checkCORS(r, h) != nil {
		return ErrCORS
	}
	methods := tokens(h.Values("Access-Control-Allow-Methods"), false)
	names := tokens(h.Values("Access-Control-Allow-Headers"), true)
	wildcard := r.Credentials != Include
	if !simpleMethod(r.Method) && !methods[r.Method] && !(wildcard && methods["*"]) {
		return ErrCORS
	}
	for _, name := range unsafe {
		if !names[name] && !(wildcard && names["*"] && name != "authorization") {
			return ErrCORS
		}
	}
	age, err := strconv.Atoi(h.Get("Access-Control-Max-Age"))
	if err != nil {
		age = 5
	}
	if age > 0 {
		c.preflights.put(key, age)
	}
	return nil
}
