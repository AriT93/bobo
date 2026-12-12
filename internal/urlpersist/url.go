// Package urlpersist applies the URL policy used by local persistence:
// history, saved tabs, terminal resume reports and the page cache.
package urlpersist

import (
	"net/url"
	"strings"
)

// sensitiveNames are query and fragment keys that carry credentials. Keys
// that are also ordinary filters (state=, code=) are left alone here; a
// URL that carries them as an OAuth response is caught by Callback.
var sensitiveNames = map[string]bool{
	"token": true, "access_token": true, "id_token": true, "refresh_token": true,
	"session": true, "sessionid": true, "session_id": true,
	"sig": true, "signature": true, "auth": true, "password": true,
	"passwd": true, "secret": true, "client_secret": true, "assertion": true,
	"authorization": true, "auth_token": true, "oauth_token": true,
	"oauth_verifier": true, "samlresponse": true, "csrf": true, "jwt": true,
	"api_key": true, "apikey": true,
}

func sensitiveName(name string) bool {
	n := strings.ToLower(name)
	return sensitiveNames[n] || strings.HasPrefix(n, "x-amz-")
}

// Callback reports likely OAuth, OIDC or SAML responses, which should not be
// saved at all. A lone state= or code= is an ordinary filter (an issue list's
// ?state=closed), so an authorization response needs both, or a token.
func Callback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	has := map[string]bool{}
	for _, part := range []string{u.RawQuery, u.Fragment} {
		vals, _ := url.ParseQuery(part)
		for key := range vals {
			has[strings.ToLower(key)] = true
		}
	}
	if has["access_token"] || has["id_token"] || has["samlresponse"] || has["oauth_verifier"] ||
		(has["code"] && has["state"]) || (has["error"] && has["state"]) {
		return true
	}
	p := strings.ToLower(strings.TrimSuffix(u.Path, "/"))
	return strings.HasSuffix(p, "/oauth/callback") || strings.HasSuffix(p, "/auth/callback") ||
		strings.HasSuffix(p, "/oauth2/callback") || strings.HasSuffix(p, "/oauth2/idpresponse") ||
		strings.HasSuffix(p, "/signin-oidc")
}

// Safe strips userinfo and sensitive query or fragment keys. A URL with
// nothing to strip comes back unchanged, so ordinary queries keep their order
// and encoding and reading-position fragments are untouched.
func Safe(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	changed := u.User != nil
	u.User = nil
	if q, ok := strip(u.RawQuery); ok {
		u.RawQuery, changed = q, true
		u.ForceQuery = false
	}
	if f, ok := strip(u.EscapedFragment()); ok {
		u.RawFragment = f
		u.Fragment, _ = url.PathUnescape(f)
		changed = true
	}
	if !changed {
		return raw
	}
	return u.String()
}

// strip drops sensitive key=value pairs from an &-separated list, keeping the
// others byte for byte. It reports whether anything was dropped.
func strip(list string) (string, bool) {
	if list == "" {
		return list, false
	}
	parts := strings.Split(list, "&")
	kept := parts[:0]
	for _, part := range parts {
		key, _, _ := strings.Cut(part, "=")
		if k, err := url.QueryUnescape(key); err == nil && sensitiveName(k) {
			continue
		}
		kept = append(kept, part)
	}
	if len(kept) == len(parts) {
		return list, false
	}
	return strings.Join(kept, "&"), true
}
