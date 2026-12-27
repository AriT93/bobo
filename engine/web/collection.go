package web

import (
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// nodeList is a NodeList over a live or static list.
type nodeList struct {
	w *Window
	l *dom.NodeList
}

func (*nodeList) IDLName() string       { return "NodeList" }
func (l *nodeList) TraceJS(t idl.Trace) { l.l.TraceJS(t) }
func (l *nodeList) Length() uint32      { return uint32(l.l.Length()) }
func (l *nodeList) Item(i uint32) (api.Node, error) {
	return as[api.Node](l.l.Item(int(i))), nil
}

// collection is an HTMLCollection.
type collection struct {
	nodeList
}

func (*collection) IDLName() string { return "HTMLCollection" }
func (c *collection) Item(i uint32) (api.Element, error) {
	return as[api.Element](c.l.Item(int(i))), nil
}
func (c *collection) NamedItem(name string) (api.Element, error) {
	return as[api.Element](c.l.NamedItem(name)), nil
}
func (c *collection) SupportedNames() []string      { return c.l.Names() }
func (c *collection) SupportsName(name string) bool { return c.l.NamedItem(name) != nil }

// tokenList is a DOMTokenList.
type tokenList struct {
	n    *node
	attr string
}

func (*tokenList) IDLName() string       { return "DOMTokenList" }
func (l *tokenList) TraceJS(t idl.Trace) { l.n.n.TraceTo(t) }

func (l *tokenList) items() []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range dom.Tokens(l.n.attr(l.attr)) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (l *tokenList) update(items []string) {
	if len(items) > 0 || l.n.has(l.attr) {
		l.n.set(l.attr, strings.Join(items, " "))
	}
}

func checkTokens(tokens ...string) error {
	for _, s := range tokens {
		if s == "" {
			return syntaxError("the token is empty")
		}
	}
	for _, s := range tokens {
		if strings.ContainsAny(s, " \t\n\f\r") {
			return idl.NewDOMException("InvalidCharacterError", "the token has a space")
		}
	}
	return nil
}

func (l *tokenList) Length() uint32          { return uint32(len(l.items())) }
func (l *tokenList) Value() string           { return l.n.attr(l.attr) }
func (l *tokenList) SetValue(v string) error { l.n.set(l.attr, v); return nil }
func (l *tokenList) Item(i uint32) (*string, error) {
	if items := l.items(); int64(i) < int64(len(items)) {
		return &items[i], nil
	}
	return nil, nil
}
func (l *tokenList) Contains(s string) (bool, error) { return slices.Contains(l.items(), s), nil }
func (l *tokenList) Add(tokens ...string) error {
	if err := checkTokens(tokens...); err != nil {
		return err
	}
	items := l.items()
	seen := map[string]bool{}
	for _, s := range items {
		seen[s] = true
	}
	for _, s := range tokens {
		if !seen[s] {
			seen[s] = true
			items = append(items, s)
		}
	}
	l.update(items)
	return nil
}
func (l *tokenList) Remove(tokens ...string) error {
	if err := checkTokens(tokens...); err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, s := range tokens {
		gone[s] = true
	}
	l.update(slices.DeleteFunc(l.items(), func(s string) bool { return gone[s] }))
	return nil
}
func (l *tokenList) Toggle(s string, force idl.Optional[bool]) (bool, error) {
	if err := checkTokens(s); err != nil {
		return false, err
	}
	items := l.items()
	i := slices.Index(items, s)
	switch {
	case i >= 0 && (!force.Set || !force.Value):
		l.update(slices.Delete(items, i, i+1))
		return false, nil
	case i < 0 && (!force.Set || force.Value):
		l.update(append(items, s))
		return true, nil
	}
	return i >= 0, nil
}
func (l *tokenList) Replace(old, s string) (bool, error) {
	if err := checkTokens(old, s); err != nil {
		return false, err
	}
	items := l.items()
	i := slices.Index(items, old)
	if i < 0 {
		return false, nil
	}
	if j := slices.Index(items, s); j >= 0 && j != i {
		items[min(i, j)] = s
		items = slices.Delete(items, max(i, j), max(i, j)+1)
	} else {
		items[i] = s
	}
	l.update(items)
	return true, nil
}

// supported are the tokens that this engine knows, for the attributes that
// define some.
var supported = map[string][]string{
	"blocking": {"render"},
	"rel":      {"noreferrer", "noopener", "opener", "stylesheet", "modulepreload", "preload", "icon"},
	"sandbox":  {"allow-forms", "allow-same-origin", "allow-scripts"},
}

func (l *tokenList) Supports(s string) (bool, error) {
	list, ok := supported[l.attr]
	if !ok {
		return false, idl.TypeErrorf("the attribute has no supported tokens")
	}
	return slices.Contains(list, lower(s)), nil
}

// stringMap is element.dataset.
type stringMap struct{ n *node }

func (*stringMap) IDLName() string       { return "DOMStringMap" }
func (m *stringMap) TraceJS(t idl.Trace) { m.n.n.TraceTo(t) }

// dataName gives the attribute of a property, and dataKey does the reverse.
func dataName(key string) string {
	var b strings.Builder
	b.WriteString("data-")
	for i := range len(key) {
		if c := key[i]; c >= 'A' && c <= 'Z' {
			b.WriteByte('-')
			b.WriteByte(c + 32)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func dataKey(name string) (string, bool) {
	name, ok := strings.CutPrefix(name, "data-")
	if !ok || name != lower(name) {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '-' && i+1 < len(name) && name[i+1] >= 'a' && name[i+1] <= 'z' {
			i++
			b.WriteByte(name[i] - 32)
		} else {
			b.WriteByte(name[i])
		}
	}
	return b.String(), true
}

// bad tells whether the key has a dash that would be read as a capital.
func badKey(key string) bool {
	for i := 0; i+1 < len(key); i++ {
		if key[i] == '-' && key[i+1] >= 'a' && key[i+1] <= 'z' {
			return true
		}
	}
	return false
}

func (m *stringMap) Named(name string) (string, error) { return m.n.attr(dataName(name)), nil }
func (m *stringMap) SetNamed(name, value string) error {
	if badKey(name) {
		return syntaxError("%q has a dash before a letter", name)
	}
	return ex(m.n.n.SetAttribute(dataName(name), value))
}
func (m *stringMap) DeleteNamed(name string) error {
	m.n.n.RemoveAttributeNS("", dataName(name))
	return nil
}
func (m *stringMap) SupportedNames() []string {
	var out []string
	for _, a := range m.n.n.Attributes {
		if k, ok := dataKey(a.Key); ok && a.Namespace == "" {
			out = append(out, k)
		}
	}
	return out
}
func (m *stringMap) SupportsName(name string) bool { return !badKey(name) && m.n.has(dataName(name)) }
