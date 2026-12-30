package fetch

import (
	"context"
	"net/http"
	"strings"
)

func (c *Client) httpFetch(ctx context.Context, r *Request) (*Response, error) {
	cors := r.Mode == CORS && !r.sameOrigin()
	if cors {
		if err := c.preflight(ctx, r); err != nil {
			return nil, err
		}
	}
	h := c.headers(r)
	cache := c.config.Cache
	mode := r.Cache
	if _, ok := directives(h)["no-store"]; ok {
		mode = NoStore
	}
	if _, ok := directives(h)["no-cache"]; ok && mode == Default {
		mode = NoCache
	}
	if h.Get("If-None-Match") != "" || h.Get("If-Modified-Since") != "" || h.Get("Range") != "" {
		mode = NoStore
	}
	useCache := cache != nil && mode != NoStore && r.Method == "GET"
	var old *entry
	if useCache && mode != Reload {
		old = cache.find(cacheKey(r), h)
		if old != nil {
			// A copy from an address that this request may not reach does not
			// count. The network has its own check.
			conn := Connection{Origin: r.initiatorOrigin, Host: r.URL.Hostname(), IP: old.Peer}
			if c.localRule(r, conn) != "" || c.config.Policy != nil && c.config.Policy(ctx, conn) != nil {
				old = nil
			}
		}
		if old != nil && old.usable(mode) {
			res := old.response(r)
			if cors && checkCORS(r, res.Header) != nil {
				res.Body.Close()
				return nil, ErrCORS
			}
			res.Body = bounded(ctx, res.Body, c.config.MaxBody)
			return res, nil
		}
	}
	if r.Cache == OnlyIfCached {
		return nil, ErrCacheMiss
	}
	headers := h.Clone()
	if old != nil {
		if tag := old.Header.Get("ETag"); tag != "" {
			headers.Set("If-None-Match", tag)
		}
		if modified := old.Header.Get("Last-Modified"); modified != "" {
			headers.Set("If-Modified-Since", modified)
		}
	}
	if mode == Reload || mode == NoStore {
		headers.Set("Cache-Control", "no-cache")
		headers.Set("Pragma", "no-cache")
	}
	if mode == NoCache && headers.Get("Cache-Control") == "" {
		headers.Set("Cache-Control", "max-age=0")
	}
	for attempt := 0; ; attempt++ {
		res, err := c.send(ctx, r, r.Method, headers)
		if err != nil {
			return nil, err
		}
		if r.credentials() && len(res.Header.Values("Set-Cookie")) > 0 {
			if c.config.Jar.SetCookies(r.URL, res.Header.Values("Set-Cookie"), r.cookies()) != nil {
				res.Body.Close()
				return nil, ErrNetwork
			}
		}
		if res.Status == 401 && attempt < max(1, c.config.AuthAttempts) {
			if auth := c.authorization(context.WithValue(ctx, attemptKey{}, attempt), r, res); auth != "" {
				res.Body.Close()
				if err := r.replay(); err != nil {
					return nil, err
				}
				h = c.headers(r)
				h.Set("Authorization", auth)
				headers = h.Clone()
				old = nil
				continue
			}
		}
		validated := false
		if res.Status == 304 && old != nil && (headers.Get("If-None-Match") != "" || headers.Get("If-Modified-Since") != "") {
			// A server in another address space cannot vouch for the copy, or a
			// public page could become a local one. Another tag is another page.
			tag := res.Header.Get("ETag")
			if res.AddressSpace != old.response(r).AddressSpace || tag != "" && strings.TrimPrefix(tag, "W/") != strings.TrimPrefix(old.Header.Get("ETag"), "W/") {
				res.Body.Close()
				old, headers = nil, h.Clone()
				continue
			}
			res = cache.validated(r, h, old, res)
			res.Body = bounded(ctx, res.Body, c.config.MaxBody)
			useCache = false
			validated = true
		}
		if cors && checkCORS(r, res.Header) != nil {
			res.Body.Close()
			return nil, ErrCORS
		}
		if cache != nil && !safeMethod(r.Method) && res.Status >= 200 && res.Status < 400 {
			cache.invalidate(cacheKey(r))
		}
		if validated {
			return res, nil
		}
		if r.Method == "HEAD" || res.Status == 204 || res.Status == 205 || res.Status == 304 || redirectStatus(res.Status) && len(res.Header.Values("Location")) > 0 {
			res.Body.Close()
			res.Body = http.NoBody
		} else if err := decode(ctx, res, c.config.MaxBody); err != nil {
			return nil, err
		}
		if useCache && res.Status != 206 {
			if _, no := directives(res.Header)["no-store"]; no {
				cache.invalidate(cacheKey(r))
			}
			cache.record(r, h, res, &c.buffered)
		}
		return res, nil
	}
}
