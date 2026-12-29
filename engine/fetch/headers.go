package fetch

import (
	"net/http"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/url"
	"golang.org/x/net/http/httpguts"
)

func token(s string) bool { return httpguts.ValidHeaderFieldName(s) }

func ForbiddenHeader(name, value string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "sec-") {
		return true
	}
	switch name {
	case "accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method", "connection", "content-length", "cookie", "cookie2", "date", "dnt", "expect", "host", "keep-alive", "origin", "referer", "set-cookie", "te", "trailer", "transfer-encoding", "upgrade", "via":
		return true
	case "x-http-method", "x-http-method-override", "x-method-override":
		for _, method := range strings.Split(value, ",") {
			switch strings.ToUpper(strings.TrimSpace(method)) {
			case "CONNECT", "TRACE", "TRACK":
				return true
			}
		}
	}
	return false
}

func (r *Request) initHeaders() error {
	headers := make(http.Header)
	for k, values := range r.Header {
		if !token(k) {
			return ErrRequest
		}
		for _, value := range values {
			if !httpguts.ValidHeaderFieldValue(value) {
				return ErrRequest
			}
			value = strings.Trim(value, " \t")
			if ForbiddenHeader(k, value) {
				return ErrRequest
			}
			headers.Add(k, value)
		}
	}
	if r.Mode == NoCORS && len(unsafeHeaders(headers)) > 0 {
		return ErrRequest
	}
	r.Header = headers
	return nil
}

func simpleMethod(method string) bool { return method == "GET" || method == "HEAD" || method == "POST" }

func safelisted(name, value string) bool {
	if len(value) > 128 {
		return false
	}
	switch name {
	case "accept-language", "content-language":
		for _, c := range value {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(" *,-.;=", c)) {
				return false
			}
		}
		return true
	case "range":
		raw, ok := strings.CutPrefix(value, "bytes=")
		start, end, found := strings.Cut(raw, "-")
		if !ok || !found || start == "" || strings.Trim(start+end, "0123456789") != "" {
			return false
		}
		start = strings.TrimLeft(start, "0")
		end = strings.TrimLeft(end, "0")
		return strings.HasSuffix(value, "-") || len(start) < len(end) || len(start) == len(end) && start <= end
	case "accept", "content-type":
		for _, c := range value {
			if c < 32 && c != '\t' || c == 127 || strings.ContainsRune("\"():<>?@[\\]{}", c) {
				return false
			}
		}
		if name == "accept" {
			return true
		}
		switch mediaType(value) {
		case "application/x-www-form-urlencoded", "multipart/form-data", "text/plain":
			return true
		}
	}
	return false
}

func unsafeHeaders(h http.Header) []string {
	var unsafe, safe []string
	size := 0
	for name, values := range h {
		name = strings.ToLower(name)
		value := strings.Join(values, ", ")
		if safelisted(name, value) {
			size += len(value)
			safe = append(safe, name)
		} else {
			unsafe = append(unsafe, name)
		}
	}
	if size > 1024 {
		unsafe = append(unsafe, safe...)
	}
	slices.Sort(unsafe)
	return unsafe
}

func ParseReferrerPolicy(values []string) ReferrerPolicy { return referrerPolicy(values) }

func referrerPolicy(values []string) ReferrerPolicy {
	var result ReferrerPolicy
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			token := strings.TrimSpace(part)
			switch token {
			case "no-referrer", "no-referrer-when-downgrade", "origin", "origin-when-cross-origin", "same-origin", "strict-origin", "strict-origin-when-cross-origin", "unsafe-url":
				result = ReferrerPolicy(token)
			}
		}
	}
	return result
}

func (r *Request) referer() string {
	value := r.refererWithPolicy(r.ReferrerPolicy)
	if value == "" {
		return ""
	}
	for _, policy := range r.referrerLimits {
		next := r.refererWithPolicy(policy)
		if next == "" {
			return ""
		}
		if len(next) < len(value) {
			value = next
		}
	}
	return value
}

func (r *Request) refererWithPolicy(policy ReferrerPolicy) string {
	u := r.Referrer
	if u == nil || !httpURL(u) {
		return ""
	}
	if policy == "" {
		policy = "strict-origin-when-cross-origin"
	}
	same := u.Origin() == r.URL.Origin()
	downgrade := u.Protocol() == "https:" && r.URL.Protocol() == "http:" && !loopback(r.URL.Hostname())
	if policy == "no-referrer" || policy == "same-origin" && !same || downgrade && (policy == "strict-origin" || policy == "strict-origin-when-cross-origin" || policy == "no-referrer-when-downgrade") {
		return ""
	}
	origin := u.Origin() + "/"
	if policy == "origin" || policy == "strict-origin" || !same && (policy == "origin-when-cross-origin" || policy == "strict-origin-when-cross-origin") {
		return origin
	}
	clean, err := url.Parse(u.Serialize(true), nil)
	if err != nil {
		return ""
	}
	clean.SetUsername("")
	clean.SetPassword("")
	if len(clean.Href()) > 4096 {
		return origin
	}
	return clean.Href()
}

func mixed(r *Request) error {
	if r.URL.Protocol() != "http:" || loopback(r.URL.Hostname()) {
		return nil
	}
	if !r.UpgradeInsecure && !r.SecureContext && !strings.HasPrefix(r.Origin, "https://") {
		return nil
	}
	if r.Mode == Navigate && r.Destination == "document" && !r.UpgradeInsecure {
		return nil
	}
	if !r.UpgradeInsecure {
		if r.Destination != "image" && r.Destination != "audio" && r.Destination != "video" || r.Initiator == "imageset" || isIP(r.URL.Hostname()) {
			return ErrBlocked
		}
	}
	r.URL.SetProtocol("https:")
	if r.URL.Protocol() != "https:" {
		return ErrBlocked
	}
	return nil
}

func (c *Client) headers(r *Request) http.Header {
	h := r.Header.Clone()
	for name, values := range c.config.Headers {
		if h.Get(name) != "" {
			continue
		}
		for _, v := range values {
			if !ForbiddenHeader(name, v) && !strings.EqualFold(name, "Authorization") {
				h.Add(name, v)
			}
		}
	}
	if h.Get("User-Agent") == "" {
		h.Set("User-Agent", c.config.UserAgent)
	}
	if h.Get("Accept") == "" {
		h.Set("Accept", "*/*")
	}
	if r.Mode == Navigate {
		site := "none"
		if r.initiatorOrigin != "" {
			site = "cross-site"
			if r.sameOrigin() {
				site = "same-origin"
			} else if !r.CrossSite && r.initiatorOrigin != "null" {
				site = "same-site"
			}
		}
		h.Set("Sec-Fetch-Site", site)
	}
	h.Set("Accept-Encoding", "gzip, deflate, br, zstd")
	if ref := r.referer(); ref != "" {
		h.Set("Referer", ref)
	}
	if r.Origin != "" && (r.Mode == CORS && !r.sameOrigin() || r.Method != "GET" && r.Method != "HEAD") {
		origin := r.Origin
		if r.Mode != CORS && (r.ReferrerPolicy == "no-referrer" || r.ReferrerPolicy == "same-origin" && !r.sameOrigin()) {
			origin = "null"
		}
		h.Set("Origin", origin)
	}
	if r.credentials() {
		if cookie := c.config.Jar.CookieHeader(r.URL, r.cookies()); cookie != "" {
			h.Set("Cookie", cookie)
		}
	}
	return h
}

func (r Request) Referer(target *url.URL) string {
	r.URL = target
	return r.referer()
}
