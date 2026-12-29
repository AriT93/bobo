package wpt

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/web"
)

type fetchStash struct {
	controlHeaders string
	hasControl     bool
	preflight      bool
	preflightRef   string
	preflightUA    string
	options        int
	failNext       bool
	redirects      int
	values         map[string]string
}

func (h *pageHost) stashValue(key string) fetchStash {
	h.stashMu.Lock()
	defer h.stashMu.Unlock()
	return h.stash[key]
}

func (h *pageHost) putFetchStash(key string, value fetchStash) {
	h.stashMu.Lock()
	defer h.stashMu.Unlock()
	if h.stash == nil {
		h.stash = make(map[string]fetchStash)
	}
	h.stash[key] = value
}

func (h *pageHost) takeStash(key string) bool {
	h.stashMu.Lock()
	defer h.stashMu.Unlock()
	_, ok := h.stash[key]
	delete(h.stash, key)
	return ok
}

func (h *pageHost) takeTokenStash(token string) bool {
	h.stashMu.Lock()
	defer h.stashMu.Unlock()
	removed := false
	for key := range h.stash {
		if key == token || strings.HasSuffix(key, "\x00"+token) {
			delete(h.stash, key)
			removed = true
		}
	}
	return removed
}

func (h *pageHost) putStash(dir, key, value string) {
	stashKey := dir + "\x00" + key
	data := h.stashValue(stashKey)
	if data.values == nil {
		data.values = make(map[string]string)
	}
	data.values[key] = value
	h.putFetchStash(stashKey, data)
}

func (h *pageHost) takeStashValue(dir, key string) (string, bool) {
	stashKey := dir + "\x00" + key
	data := h.stashValue(stashKey)
	value, ok := data.values[key]
	delete(data.values, key)
	if len(data.values) == 0 {
		h.takeStash(stashKey)
	} else {
		h.putFetchStash(stashKey, data)
	}
	return value, ok
}

func (h *pageHost) preflight(u *url.URL, in http.Header) (*answer, error) {
	a := &answer{status: http.StatusOK, header: map[string][]string{}}
	q := u.Query()
	token := q.Get("token")
	data := fetchStash{controlHeaders: "", preflightRef: "", preflightUA: ""}
	if token != "" {
		data = h.stashValue("preflight\x00" + token)
	}
	if data.controlHeaders == "" && !data.hasControl {
		data.controlHeaders = ""
	}
	if q.Has("origin") {
		for _, origin := range strings.Split(q.Get("origin"), ", ") {
			a.header["access-control-allow-origin"] = append(a.header["access-control-allow-origin"], origin)
		}
	} else {
		a.set("access-control-allow-origin", "*")
	}
	if q.Has("clear-stash") {
		if data.preflight {
			a.body = []byte("1")
		} else {
			a.body = []byte("0")
		}
		return a, nil
	}
	if q.Has("options-count") {
		a.body = []byte(strconv.Itoa(data.options))
		if token != "" {
			h.putFetchStash("preflight\x00"+token, data)
		}
		return a, nil
	}
	if q.Has("fail-next") {
		data.failNext = true
		if token != "" {
			h.putFetchStash("preflight\x00"+token, data)
		}
		a.body = []byte("1")
		return a, nil
	}
	if data.failNext && in.Get("Access-Control-Request-Method") == "" {
		data.failNext = false
		delete(a.header, "access-control-allow-origin")
	} else {
		if q.Has("credentials") {
			a.set("access-control-allow-credentials", "true")
		}
	}
	if in.Get("Access-Control-Request-Method") != "" {
		if in.Get("Accept") != "*/*" {
			return nil, errors.New("preflight needs Accept: */*")
		}
		if q.Has("control_request_headers") {
			data.controlHeaders = in.Get("Access-Control-Request-Headers")
			data.hasControl = true
		}
		if q.Has("max_age") {
			a.set("access-control-max-age", q.Get("max_age"))
		}
		if q.Has("allow_headers") {
			a.set("access-control-allow-headers", q.Get("allow_headers"))
		}
		if q.Has("allow_methods") {
			a.set("access-control-allow-methods", q.Get("allow_methods"))
		}
		a.status, _ = strconv.Atoi(orElse(q.Get("preflight_status"), "200"))
		data.preflight, data.preflightRef, data.preflightUA = true, in.Get("Referer"), in.Get("User-Agent")
		data.options++
		if token != "" {
			h.putFetchStash("preflight\x00"+token, data)
		}
		return a, nil
	}
	if q.Has("checkUserAgentHeaderInPreflight") && in.Get("User-Agent") != data.preflightUA {
		a.status = http.StatusBadRequest
		a.body = []byte("ERROR: No user-agent header in preflight")
		return a, nil
	}
	a.set("access-control-expose-headers", "x-did-preflight, x-control-request-headers, x-referrer, x-preflight-referrer, x-origin")
	a.set("x-did-preflight", boolString(data.preflight))
	if data.hasControl {
		a.set("x-control-request-headers", data.controlHeaders)
	}
	a.set("x-preflight-referrer", data.preflightRef)
	a.set("x-referrer", in.Get("Referer"))
	a.set("x-origin", in.Get("Origin"))
	if token != "" {
		h.putFetchStash("preflight\x00"+token, data)
	}
	return a, nil
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func (h *pageHost) redirect(u *url.URL, r web.Request, in http.Header) (*answer, error) {
	a := &answer{status: http.StatusFound, header: map[string][]string{}}
	q := u.Query()
	if origin := in.Get("Origin"); origin != "" {
		a.set("access-control-allow-origin", origin)
		a.set("access-control-allow-credentials", "true")
	} else {
		a.set("access-control-allow-origin", "*")
	}
	a.set("content-type", "text/plain")
	a.set("cache-control", "no-cache")
	a.set("pragma", "no-cache")
	if r.Method == "OPTIONS" {
		if q.Has("allow_headers") {
			a.set("access-control-allow-headers", q.Get("allow_headers"))
		}
		data := h.stashValue("redirect\x00" + q.Get("token"))
		data.preflight = true
		if q.Has("token") {
			h.putFetchStash("redirect\x00"+q.Get("token"), data)
		}
		if !q.Has("redirect_preflight") {
			a.status = http.StatusOK
			return a, nil
		}
	}
	if q.Get("followed") != "" {
		a.status, a.body = http.StatusOK, []byte("MAGIC HAPPENED")
		return a, nil
	}
	if q.Has("redirect_status") {
		a.status, _ = strconv.Atoi(q.Get("redirect_status"))
	} else if q.Has("code") {
		a.status, _ = strconv.Atoi(q.Get("code"))
	} else if r.Method == "POST" {
		if form, err := url.ParseQuery(string(r.Body)); err == nil && form.Has("redirect_status") {
			a.status, _ = strconv.Atoi(form.Get("redirect_status"))
		}
	}
	location, hasLocation := q["location"]
	if !hasLocation && strings.HasPrefix(u.Path, "/xhr/") {
		location, hasLocation = []string{u.Path + "?followed"}, true
	}
	if hasLocation {
		value := location[0]
		if !q.Has("simple") && value != "" {
			target, err := url.Parse(value)
			if err == nil && (target.Scheme == "" || target.Scheme == "http" || target.Scheme == "https") {
				params := target.Query()
				for key, values := range q {
					for _, item := range values {
						params.Add(key, item)
					}
				}
				data := h.stashValue("redirect\x00" + q.Get("token"))
				data.redirects++
				params.Set("count", strconv.Itoa(data.redirects))
				target.RawQuery = params.Encode()
				value = target.String()
				if q.Has("token") {
					h.putFetchStash("redirect\x00"+q.Get("token"), data)
				}
			}
		}
		a.set("location", value)
	}
	if q.Has("redirect_referrerpolicy") {
		a.set("referrer-policy", q.Get("redirect_referrerpolicy"))
	}
	return a, nil
}

func authentication(u *url.URL, in http.Header) (*answer, error) {
	a := &answer{status: http.StatusUnauthorized, text: "Unauthorized", header: map[string][]string{}, body: []byte("Please login with credentials 'user' and 'password'")}
	if auth := strings.TrimPrefix(in.Get("Authorization"), "Basic "); auth != in.Get("Authorization") {
		decoded, err := base64.StdEncoding.DecodeString(auth)
		if err == nil && string(decoded) == "user:password" {
			a.status, a.text, a.body = http.StatusOK, "OK", []byte("Authentication done")
			return a, nil
		}
	}
	realm := orElse(u.Query().Get("realm"), "test")
	a.set("www-authenticate", `Basic realm="`+realm+`"`)
	return a, nil
}

func dumpAuthorization(in http.Header) (*answer, error) {
	a := &answer{status: http.StatusOK, text: "OK", header: map[string][]string{}, body: []byte("none")}
	a.set("content-type", "text/html")
	a.set("cache-control", "no-cache")
	if origin := in.Get("Origin"); origin != "" {
		a.set("access-control-allow-origin", origin)
		a.set("access-control-allow-credentials", "true")
	} else {
		a.set("access-control-allow-origin", "*")
	}
	a.set("access-control-allow-headers", "Authorization")
	if value := in.Get("Authorization"); value != "" {
		a.body = []byte(value)
	}
	return a, nil
}
