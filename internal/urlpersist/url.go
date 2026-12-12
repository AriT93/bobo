// Package urlpersist applies the URL policy used by local persistence.
package urlpersist

import (
	"net/url"
	"strings"
)

var sensitiveNames = map[string]bool{
	"token": true, "access_token": true, "id_token": true, "refresh_token": true,
	"code": true, "state": true, "session": true, "sessionid": true,
	"sig": true, "signature": true, "key": true, "auth": true, "password": true,
	"passwd": true, "secret": true, "client_secret": true, "assertion": true,
	"authorization": true, "auth_token": true, "oauth_token": true,
	"csrf": true, "nonce": true, "jwt": true,
}

func sensitiveName(name string) bool {
	n := strings.ToLower(name)
	if sensitiveNames[n] {
		return true
	}
	return strings.HasPrefix(n, "x-amz-")
}

// Callback reports likely OAuth/OIDC callback URLs, which should not be saved.
func Callback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "code", "state", "error", "access_token", "id_token":
			return true
		}
	}
	p := strings.ToLower(strings.TrimSuffix(u.Path, "/"))
	return strings.HasSuffix(p, "/oauth/callback") || strings.HasSuffix(p, "/auth/callback") || p == "/callback" || p == "/oauth2/callback" || p == "/signin-oidc" || p == "/oauth2/idpresponse"
}

// Safe strips userinfo and sensitive query or fragment components while
// retaining ordinary search parameters and reading-position fragments.
func Safe(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	q := u.Query()
	for key := range q {
		if sensitiveName(key) {
			q.Del(key)
		}
	}
	u.RawQuery = q.Encode()
	if u.RawQuery == "" {
		u.ForceQuery = false
	}
	if frag, err := url.QueryUnescape(u.Fragment); err == nil {
		parts := strings.Split(frag, "&")
		kept := parts[:0]
		for _, part := range parts {
			key, _, _ := strings.Cut(part, "=")
			if !sensitiveName(key) {
				kept = append(kept, part)
			}
		}
		u.Fragment = strings.Join(kept, "&")
	}
	return u.String()
}
