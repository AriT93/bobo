package web

import (
	"slices"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

func sortIDs(ids []uint32) { slices.Sort(ids) }

func without(list []string, s string) []string {
	return slices.DeleteFunc(list, func(v string) bool { return v == s })
}

// urlObject is a URL. The embedded type has the getters.
type urlObject struct {
	*url.URL
	params *params
}

type urls struct{}

func parseURL(ref string, base idl.Optional[string]) (*url.URL, error) {
	var b *url.URL
	if base.Set {
		var err error
		if b, err = url.Parse(js.USVString(base.Value), nil); err != nil {
			return nil, err
		}
	}
	return url.Parse(js.USVString(ref), b)
}

func newURL(u *url.URL) *urlObject { return &urlObject{u, &params{u.SearchParams()}} }

func (urls) New(ref string, base idl.Optional[string]) (api.URL, error) {
	u, err := parseURL(ref, base)
	if err != nil {
		return nil, idl.TypeErrorf("Invalid URL")
	}
	return newURL(u), nil
}
func (urls) Parse(ref string, base idl.Optional[string]) (api.URL, error) {
	u, err := parseURL(ref, base)
	if err != nil {
		return nil, nil
	}
	return newURL(u), nil
}
func (urls) CanParse(ref string, base idl.Optional[string]) (bool, error) {
	_, err := parseURL(ref, base)
	return err == nil, nil
}

func (*urlObject) IDLName() string                     { return "URL" }
func (u *urlObject) TraceJS(t idl.Trace)               { t.Keep(u.params) }
func (u *urlObject) SearchParams() api.URLSearchParams { return u.params }
func (u *urlObject) ToJSON() (string, error)           { return u.Href(), nil }
func (u *urlObject) SetHref(v string) error {
	if u.URL.SetHref(v) != nil {
		return idl.TypeErrorf("Invalid URL")
	}
	return nil
}
func (u *urlObject) SetProtocol(v string) error { u.URL.SetProtocol(v); return nil }
func (u *urlObject) SetUsername(v string) error { u.URL.SetUsername(v); return nil }
func (u *urlObject) SetPassword(v string) error { u.URL.SetPassword(v); return nil }
func (u *urlObject) SetHost(v string) error     { u.URL.SetHost(v); return nil }
func (u *urlObject) SetHostname(v string) error { u.URL.SetHostname(v); return nil }
func (u *urlObject) SetPort(v string) error     { u.URL.SetPort(v); return nil }
func (u *urlObject) SetPathname(v string) error { u.URL.SetPathname(v); return nil }
func (u *urlObject) SetSearch(v string) error   { u.URL.SetSearch(v); return nil }
func (u *urlObject) SetHash(v string) error     { u.URL.SetHash(v); return nil }

type params struct{ p *url.URLSearchParams }

type searchParams struct{}

func (searchParams) New(init any) (api.URLSearchParams, error) {
	p := url.NewURLSearchParams("")
	switch v := init.(type) {
	case string:
		p = url.NewURLSearchParams(js.USVString(v))
	case [][]string:
		for _, kv := range v {
			if len(kv) != 2 {
				return nil, idl.TypeErrorf("a pair does not have two items")
			}
			p.Append(kv[0], kv[1])
		}
	case []idl.Pair[string, string]:
		for _, kv := range v {
			p.Append(kv.Key, kv.Value)
		}
	}
	return &params{p}, nil
}

func (*params) IDLName() string  { return "URLSearchParams" }
func (p *params) String() string { return p.p.String() }
func (p *params) Size() uint32   { return uint32(p.p.Size()) }
func (p *params) Pairs() []idl.Pair[string, string] {
	var out []idl.Pair[string, string]
	for _, kv := range p.p.Entries() {
		out = append(out, idl.Pair[string, string]{Key: kv.Name, Value: kv.Value})
	}
	return out
}
func (p *params) Append(k, v string) error { p.p.Append(k, v); return nil }
func (p *params) Delete(k string, v idl.Optional[string]) error {
	if v.Set {
		p.p.Delete(k, v.Value)
	} else {
		p.p.Delete(k)
	}
	return nil
}
func (p *params) Get(k string) (*string, error)     { return value(p.p.Get(k)) }
func (p *params) GetAll(k string) ([]string, error) { return p.p.GetAll(k), nil }
func (p *params) Has(k string, v idl.Optional[string]) (bool, error) {
	if v.Set {
		return p.p.Has(k, v.Value), nil
	}
	return p.p.Has(k), nil
}
func (p *params) Set(k, v string) error { p.p.Set(k, v); return nil }
func (p *params) Sort() error           { p.p.Sort(); return nil }
