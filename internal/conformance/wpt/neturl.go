package wpt

import (
	"errors"
	"net/url"
)

// Go's net/url follows RFC 3986, not the URL Standard. The adapter only maps
// its fields to the standard's property names. It has no setters.
func init() { registerURL("net-url", netURL{}) }

type netURL struct{}

func (netURL) Parse(input string, base *string) (URL, error) {
	var b *url.URL
	if base != nil {
		var err error
		if b, err = url.Parse(*base); err != nil {
			return nil, err
		}
		if !b.IsAbs() {
			return nil, errors.New("base is not absolute")
		}
	}
	u, err := url.Parse(input)
	if err != nil {
		return nil, err
	}
	if b != nil {
		u = b.ResolveReference(u)
	}
	if !u.IsAbs() {
		return nil, errors.New("not an absolute URL")
	}
	return netURLValue{u}, nil
}

type netURLValue struct{ u *url.URL }

func (v netURLValue) Get(property string) string {
	u := v.u
	prefixed := func(prefix, s string) string {
		if s == "" {
			return ""
		}
		return prefix + s
	}
	switch property {
	case "href":
		return u.String()
	case "origin":
		switch u.Scheme {
		case "http", "https", "ws", "wss", "ftp":
			return u.Scheme + "://" + u.Host
		}
		return "null"
	case "protocol":
		return u.Scheme + ":"
	case "username":
		return u.User.Username()
	case "password":
		p, _ := u.User.Password()
		return p
	case "host":
		return u.Host
	case "hostname":
		return u.Hostname()
	case "port":
		return u.Port()
	case "pathname":
		if u.Opaque != "" {
			return u.Opaque
		}
		return u.EscapedPath()
	case "search":
		return prefixed("?", u.RawQuery)
	case "hash":
		return prefixed("#", u.EscapedFragment())
	}
	return ""
}
