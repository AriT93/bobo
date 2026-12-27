// Package url implements the WHATWG URL and URLSearchParams APIs.
// Strings are UTF-8. Convert JS UTF-16 with unicode/utf16.Decode before
// calling this package. Lone surrogates become U+FFFD. Invalid UTF-8 is
// replaced per maximal subpart. Domain mapping uses x/net/idna (Unicode
// 17.0 with Go 1.27).
package url

import (
	neturl "net/url"
	"strings"
)

type URL struct {
	scheme, username, password, host, port, path string
	authority, opaque                            bool
	query, fragment                              *string
	params                                       *URLSearchParams
}

func (u *URL) Protocol() string { return u.scheme + ":" }
func (u *URL) Username() string { return u.username }
func (u *URL) Password() string { return u.password }
func (u *URL) Hostname() string { return u.host }
func (u *URL) Port() string     { return u.port }
func (u *URL) Pathname() string { return u.path }
func (u *URL) Host() string {
	if u.port != "" {
		return u.host + ":" + u.port
	}
	return u.host
}
func (u *URL) Search() string {
	if u.query == nil || *u.query == "" {
		return ""
	}
	return "?" + *u.query
}
func (u *URL) Hash() string {
	if u.fragment == nil || *u.fragment == "" {
		return ""
	}
	return "#" + *u.fragment
}
func (u *URL) credentials() bool    { return u.username != "" || u.password != "" }
func (u *URL) canCredentials() bool { return u.host != "" && u.scheme != "file" }
func (u *URL) Href() string         { return u.Serialize(false) }
func (u *URL) String() string       { return u.Href() }

// Serialize optionally excludes the fragment, including its delimiter.
func (u *URL) Serialize(excludeFragment bool) string {
	var b strings.Builder
	b.WriteString(u.Protocol())
	if u.authority {
		b.WriteString("//")
		if u.credentials() {
			b.WriteString(u.username)
			if u.password != "" {
				b.WriteByte(':')
				b.WriteString(u.password)
			}
			b.WriteByte('@')
		}
		b.WriteString(u.Host())
	} else if !u.opaque && strings.HasPrefix(u.path, "//") {
		b.WriteString("/.")
	}
	b.WriteString(u.path)
	if u.query != nil {
		b.WriteByte('?')
		b.WriteString(*u.query)
	}
	if !excludeFragment && u.fragment != nil {
		b.WriteByte('#')
		b.WriteString(*u.fragment)
	}
	return b.String()
}

func (u *URL) Equal(other *URL, excludeFragment bool) bool {
	return other != nil && u.Serialize(excludeFragment) == other.Serialize(excludeFragment)
}

func (u *URL) Origin() string {
	if u.scheme == "blob" {
		inner, err := Parse(u.path, nil)
		if err != nil || inner.scheme != "http" && inner.scheme != "https" {
			return "null"
		}
		return inner.Origin()
	}
	if defaultPort(u.scheme) == "" {
		return "null"
	}
	return u.Protocol() + "//" + u.Host()
}

// NetURL parses the serialization for net/http. net/url may reject
// malformed escapes and cannot preserve all distinctions such as an
// empty fragment or an opaque origin. Use it for HTTP(S) requests.
func (u *URL) NetURL() (*neturl.URL, error) { return neturl.Parse(u.Href()) }

func (u *URL) SetHref(s string) error {
	next, err := Parse(s, nil)
	if err != nil {
		return err
	}
	next.params = u.params
	*u = *next
	u.syncParams()
	return nil
}

func (u *URL) set(s string, st state) {
	p := parser{u: *u}
	p.run(s, nil, st, true)
	if p.err == nil || st == authority && p.err.Error() == "port-out-of-range" {
		*u = p.u
	}
}
func (u *URL) SetProtocol(s string) { u.set(s, scheme) }
func (u *URL) SetUsername(s string) {
	if u.canCredentials() {
		u.username = encode(scalar(s), userSet)
	}
}
func (u *URL) SetPassword(s string) {
	if u.canCredentials() {
		u.password = encode(scalar(s), userSet)
	}
}
func (u *URL) SetHost(s string) {
	if !u.opaque {
		u.set(s, authority)
	}
}
func (u *URL) SetHostname(s string) {
	if !u.opaque {
		u.set(s, hostname)
	}
}
func (u *URL) SetPort(s string) {
	if !u.canCredentials() {
		return
	}
	if s == "" {
		u.port = ""
		return
	}
	u.set(s, port)
}
func (u *URL) SetPathname(s string) {
	if !u.opaque {
		u.path = ""
		u.set(s, path)
	}
}
func (u *URL) trimOpaque() {
	if u.opaque && u.query == nil && u.fragment == nil {
		u.path = strings.TrimRight(u.path, " ")
	}
}
func (u *URL) SetSearch(s string) {
	if s == "" {
		u.query = nil
		u.trimOpaque()
	} else {
		u.set(strings.TrimPrefix(s, "?"), query)
	}
	u.syncParams()
}
func (u *URL) SetHash(s string) {
	if s == "" {
		u.fragment = nil
		u.trimOpaque()
	} else {
		u.set(strings.TrimPrefix(s, "#"), fragment)
	}
}
