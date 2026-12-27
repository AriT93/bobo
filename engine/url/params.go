package url

import (
	"slices"
	"strings"
	"unicode/utf16"
)

type Pair struct{ Name, Value string }

type URLSearchParams struct {
	pairs []Pair
	owner *URL
}

func NewURLSearchParams(s string) *URLSearchParams {
	return parseForm(strings.TrimPrefix(s, "?"))
}
func parseForm(s string) *URLSearchParams {
	p := new(URLSearchParams)
	for part := range strings.SplitSeq(s, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		p.pairs = append(p.pairs, Pair{formDecode(name), formDecode(value)})
	}
	return p
}
func formDecode(s string) string { return scalar(decode(strings.ReplaceAll(s, "+", " "))) }
func formEncode(s string) string { return strings.ReplaceAll(encode(s, formSet), "%20", "+") }

func (p *URLSearchParams) String() string {
	var b strings.Builder
	for i, pair := range p.pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(formEncode(pair.Name))
		b.WriteByte('=')
		b.WriteString(formEncode(pair.Value))
	}
	return b.String()
}

func (u *URL) SearchParams() *URLSearchParams {
	if u.params == nil {
		u.params = &URLSearchParams{owner: u}
		u.syncParams()
	}
	return u.params
}
func (u *URL) syncParams() {
	if u.params == nil {
		return
	}
	u.params.pairs = nil
	if u.query != nil {
		u.params.pairs = parseForm(*u.query).pairs
	}
}
func (p *URLSearchParams) update() {
	if p.owner == nil {
		return
	}
	s := p.String()
	if s == "" {
		p.owner.query = nil
		p.owner.trimOpaque()
	} else {
		p.owner.query = &s
	}
}

func (p *URLSearchParams) Entries() []Pair { return slices.Clone(p.pairs) }
func (p *URLSearchParams) Size() int       { return len(p.pairs) }
func (p *URLSearchParams) Append(name, value string) {
	p.pairs = append(p.pairs, Pair{scalar(name), scalar(value)})
	p.update()
}
func (p *URLSearchParams) Get(name string) (string, bool) {
	name = scalar(name)
	for _, v := range p.pairs {
		if v.Name == name {
			return v.Value, true
		}
	}
	return "", false
}
func (p *URLSearchParams) GetAll(name string) []string {
	name = scalar(name)
	var values []string
	for _, v := range p.pairs {
		if v.Name == name {
			values = append(values, v.Value)
		}
	}
	return values
}
func match(name string, value []string) func(Pair) bool {
	name = scalar(name)
	if len(value) == 0 {
		return func(pair Pair) bool { return pair.Name == name }
	}
	target := scalar(value[0])
	return func(pair Pair) bool { return pair.Name == name && pair.Value == target }
}
func (p *URLSearchParams) Has(name string, value ...string) bool {
	return slices.ContainsFunc(p.pairs, match(name, value))
}
func (p *URLSearchParams) Delete(name string, value ...string) {
	p.pairs = slices.DeleteFunc(p.pairs, match(name, value))
	p.update()
}
func (p *URLSearchParams) Set(name, value string) {
	name, value = scalar(name), scalar(value)
	found := false
	p.pairs = slices.DeleteFunc(p.pairs, func(v Pair) bool {
		if v.Name != name {
			return false
		}
		if found {
			return true
		}
		found = true
		return false
	})
	for i, v := range p.pairs {
		if v.Name == name {
			p.pairs[i].Value = value
			p.update()
			return
		}
	}
	p.Append(name, value)
}
func (p *URLSearchParams) Sort() {
	slices.SortStableFunc(p.pairs, func(a, b Pair) int {
		return slices.Compare(utf16.Encode([]rune(a.Name)), utf16.Encode([]rune(b.Name)))
	})
	p.update()
}
