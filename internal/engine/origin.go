package engine

import (
	"errors"
	"net/url"
	"strings"
)

// Origin returns scheme://host[:port] lower-cased with default ports
// dropped, or "" for anything but a well-formed http(s) URL.
func Origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if (scheme != "http" && scheme != "https") || host == "" {
		return ""
	}
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
}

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
	o := Origin(origin)
	if o == "" {
		return false
	}
	scheme, rest, ok := strings.Cut(strings.ToLower(pattern), "://")
	if !ok {
		return false
	}
	if wild, found := strings.CutPrefix(rest, "*."); found {
		p := Origin(scheme + "://x." + wild)
		if p == "" {
			return false
		}
		suffix := strings.TrimPrefix(p, scheme+"://x")
		return strings.HasPrefix(o, scheme+"://") && strings.HasSuffix(o, suffix) && len(o) > len(scheme+"://")+len(suffix)
	}
	return o == Origin(scheme+"://"+rest)
}
