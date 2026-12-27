package wpt

import weburl "github.com/AriT93/bobo/engine/url"

// bobo's own parser for the URL Standard.
func init() { registerURL("whatwg", whatwg{}) }

type whatwg struct{}

func (whatwg) Parse(input string, base *string) (URL, error) {
	var b *weburl.URL
	if base != nil {
		var err error
		if b, err = weburl.Parse(*base, nil); err != nil {
			return nil, err
		}
	}
	u, err := weburl.Parse(input, b)
	if err != nil {
		return nil, err
	}
	return whatwgURL{u}, nil
}

type whatwgURL struct{ u *weburl.URL }

func (w whatwgURL) Get(property string) string {
	u := w.u
	switch property {
	case "href":
		return u.Href()
	case "origin":
		return u.Origin()
	case "protocol":
		return u.Protocol()
	case "username":
		return u.Username()
	case "password":
		return u.Password()
	case "host":
		return u.Host()
	case "hostname":
		return u.Hostname()
	case "port":
		return u.Port()
	case "pathname":
		return u.Pathname()
	case "search":
		return u.Search()
	case "hash":
		return u.Hash()
	case "searchParams":
		return u.SearchParams().String()
	}
	return ""
}

func (w whatwgURL) Set(property, value string) {
	u := w.u
	switch property {
	case "href":
		// The setter tests expect an invalid href to leave the URL alone.
		_ = u.SetHref(value)
	case "protocol":
		u.SetProtocol(value)
	case "username":
		u.SetUsername(value)
	case "password":
		u.SetPassword(value)
	case "host":
		u.SetHost(value)
	case "hostname":
		u.SetHostname(value)
	case "port":
		u.SetPort(value)
	case "pathname":
		u.SetPathname(value)
	case "search":
		u.SetSearch(value)
	case "hash":
		u.SetHash(value)
	}
}
