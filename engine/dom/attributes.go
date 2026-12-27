package dom

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func lower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, s)
}

// xmlName is the Name production of XML.
func xmlName(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for i, r := range s {
		if unicode.Is(nameStart, r) {
			continue
		}
		if i == 0 || !(r == '-' || r == '.' || r >= '0' && r <= '9' || r == 0xb7 || r >= 0x300 && r <= 0x36f || r == 0x203f || r == 0x2040) {
			return false
		}
	}
	return true
}

// nameStart is NameStartChar of XML.
var nameStart = &unicode.RangeTable{
	R16: []unicode.Range16{{':', ':', 1}, {'A', 'Z', 1}, {'_', '_', 1}, {'a', 'z', 1}, {0xc0, 0xd6, 1}, {0xd8, 0xf6, 1},
		{0xf8, 0x2ff, 1}, {0x370, 0x37d, 1}, {0x37f, 0x1fff, 1}, {0x200c, 0x200d, 1}, {0x2070, 0x218f, 1}, {0x2c00, 0x2fef, 1},
		{0x3001, 0xd7ff, 1}, {0xf900, 0xfdcf, 1}, {0xfdf0, 0xfffd, 1}},
	R32: []unicode.Range32{{0x10000, 0xeffff, 1}},
}

// The names that the DOM Standard allows are wider than those of XML.
const badName = "\t\n\f\r \x00/>"

func validAttribute(s string) bool { return s != "" && !strings.ContainsAny(s, badName+"=") }
func validElement(s string) bool {
	if s == "" {
		return false
	}
	if c := s[0] | 0x20; c >= 'a' && c <= 'z' {
		return !strings.ContainsAny(s, badName)
	}
	if s[0] != ':' && s[0] != '_' && s[0] < 0x80 {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return r < 0x80 && !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= ':' || r == '-' || r == '.' || r == '_')
	}) < 0
}

// ValidDoctype checks the name of a doctype.
func ValidDoctype(s string) bool { return !strings.ContainsAny(s, "\t\n\f\r \x00>") }

// qualified validates a name and splits it.
func qualified(ns, name string, attr bool) (string, string, error) {
	prefix, local, has := strings.Cut(name, ":")
	if !has {
		prefix, local = "", prefix
	}
	if has && (prefix == "" || strings.ContainsAny(prefix, badName)) || attr && !validAttribute(local) || !attr && !validElement(local) {
		return "", "", InvalidCharacterError
	}
	if has && ns == "" || prefix == "xml" && ns != XML || (prefix == "xmlns" || name == "xmlns") != (ns == XMLNS) {
		return "", "", NamespaceError
	}
	return prefix, local, nil
}

type attributeKey struct{ ns, local string }

// attrCache indexes a long attribute list, so that setting and merging many
// attributes stays linear.
type attrCache struct {
	n      int // attributes indexed so far
	byKey  map[attributeKey]int
	byName map[string]int
}

const manyAttributes = 16

func (n *Node) cache() *attrCache {
	c := n.attrCache
	if c == nil || c.n > len(n.Attributes) {
		c = &attrCache{byKey: map[attributeKey]int{}, byName: map[string]int{}}
		n.attrCache = c
	}
	for ; c.n < len(n.Attributes); c.n++ {
		a := n.Attributes[c.n]
		key := attributeKey{a.Namespace, a.Key}
		if _, ok := c.byKey[key]; !ok {
			c.byKey[key] = c.n
		}
		if _, ok := c.byName[a.Name()]; !ok {
			c.byName[a.Name()] = c.n
		}
	}
	return c
}

func (n *Node) attrIndex(ns, local string) int {
	if len(n.Attributes) > manyAttributes {
		if i, ok := n.cache().byKey[attributeKey{ns, local}]; ok {
			return i
		}
		return -1
	}
	for i, a := range n.Attributes {
		if a.Namespace == ns && a.Key == local {
			return i
		}
	}
	return -1
}
func (n *Node) nameIndex(name string) int {
	if n.NamespaceURI == HTML && n.HTMLDocument() {
		name = lower(name)
	}
	if len(n.Attributes) > manyAttributes {
		if i, ok := n.cache().byName[name]; ok {
			return i
		}
		return -1
	}
	for i, a := range n.Attributes {
		if a.Name() == name {
			return i
		}
	}
	return -1
}

// AppendAttribute adds a, as the parser does, unless an attribute with its
// namespace and local name exists. The name is not checked.
func (n *Node) AppendAttribute(a Attribute) bool {
	if n.attrIndex(a.Namespace, a.Key) >= 0 {
		return false
	}
	n.setAttr(-1, a)
	return true
}
func (n *Node) GetAttribute(name string) (string, bool) { return n.attrValue(n.nameIndex(name)) }
func (n *Node) GetAttributeNS(ns, local string) (string, bool) {
	return n.attrValue(n.attrIndex(ns, local))
}
func (n *Node) attrValue(i int) (string, bool) {
	if i < 0 {
		return "", false
	}
	return n.Attributes[i].Val, true
}
func (n *Node) HasAttribute(name string) bool        { return n.nameIndex(name) >= 0 }
func (n *Node) HasAttributeNS(ns, local string) bool { return n.attrIndex(ns, local) >= 0 }
func (n *Node) SetAttribute(name, value string) error {
	if !validAttribute(name) {
		return InvalidCharacterError
	}
	if n.NamespaceURI == HTML && n.HTMLDocument() {
		name = lower(name)
	}
	i := n.nameIndex(name)
	a := Attribute{Key: name}
	if i >= 0 {
		a = n.Attributes[i]
	}
	a.Val = value
	n.setAttr(i, a)
	return nil
}
func (n *Node) SetAttributeNS(ns, name, value string) error {
	prefix, local, err := qualified(ns, name, true)
	if err != nil {
		return err
	}
	i := n.attrIndex(ns, local)
	if i >= 0 {
		prefix = n.Attributes[i].Prefix
	}
	n.setAttr(i, Attribute{Namespace: ns, Key: local, Prefix: prefix, Val: value})
	return nil
}
func (n *Node) setAttr(i int, a Attribute) {
	r := MutationRecord{Type: Attributes, Name: a.Key, Namespace: a.Namespace}
	var slotted func()
	if a.Namespace == "" && (a.Key == "slot" || a.Key == "name") {
		slotted = n.slotAttribute(a.Key, &a.Val)
	}
	if i < 0 {
		n.Attributes = append(n.Attributes, a)
	} else {
		old := n.Attributes[i].Val
		r.OldValue = &old
		if n.Attributes[i].Name() != a.Name() {
			n.attrCache = nil
		}
		n.Attributes[i] = a
		if v := n.attrNodes[attributeKey{a.Namespace, a.Key}]; v != nil {
			v.value = a.Val
		}
	}
	if slotted != nil {
		slotted()
	}
	n.invalidate(Change{Kind: ChangedAttribute, Namespace: a.Namespace, Name: a.Key, Old: r.OldValue})
	n.queue(r)
	n.changed(a.Namespace, a.Key, r.OldValue, &a.Val)
}

// changed keeps the indexes of the document and tells its host.
func (n *Node) changed(ns, name string, old, value *string) {
	d := n.Document()
	if d == nil || d.Info == nil {
		return
	}
	if ns == "" && (name == "id" || name == "name" && n.NamespaceURI == HTML) && n.Root() == d {
		m := &d.Info.ids
		if name == "name" {
			m = &d.Info.names
		}
		if old != nil {
			index(m, *old, n, false)
		}
		if value != nil {
			index(m, *value, n, true)
		}
	}
	if f := d.Info.Hooks.Attribute; f != nil {
		f(n, ns, name, old, value)
	}
}
func (n *Node) RemoveAttribute(name string)        { n.removeAttr(n.nameIndex(name)) }
func (n *Node) RemoveAttributeNS(ns, local string) { n.removeAttr(n.attrIndex(ns, local)) }
func (n *Node) removeAttr(i int) {
	if i < 0 {
		return
	}
	a := n.Attributes[i]
	key := attributeKey{a.Namespace, a.Key}
	if v := n.attrNodes[key]; v != nil {
		v.OwnerElement = nil
		delete(n.attrNodes, key)
	}
	var slotted func()
	if a.Namespace == "" && (a.Key == "slot" || a.Key == "name") {
		slotted = n.slotAttribute(a.Key, nil)
	}
	n.Attributes = append(n.Attributes[:i], n.Attributes[i+1:]...)
	n.attrCache = nil
	if slotted != nil {
		slotted()
	}
	n.invalidate(Change{Kind: ChangedAttribute, Namespace: a.Namespace, Name: a.Key, Old: &a.Val})
	n.queue(MutationRecord{Type: Attributes, Name: a.Key, Namespace: a.Namespace, OldValue: &a.Val})
	n.changed(a.Namespace, a.Key, &a.Val, nil)
}
func (n *Node) ToggleAttribute(name string, force ...bool) (bool, error) {
	if !validAttribute(name) {
		return false, InvalidCharacterError
	}
	present := n.HasAttribute(name)
	want := !present
	if len(force) > 0 {
		want = force[0]
	}
	if want && !present {
		n.SetAttribute(name, "")
	} else if !want && present {
		n.RemoveAttribute(name)
	}
	return want, nil
}
func (n *Node) CreateAttribute(name string) (*Attr, error) {
	if !validAttribute(name) {
		return nil, InvalidCharacterError
	}
	if n.HTMLDocument() {
		name = lower(name)
	}
	return n.newNode(AttributeNode, name), nil
}
func (n *Node) CreateAttributeNS(ns, name string) (*Attr, error) {
	prefix, local, err := qualified(ns, name, true)
	if err != nil {
		return nil, err
	}
	a := n.newNode(AttributeNode, local)
	a.NamespaceURI = ns
	a.Prefix = prefix
	return a, nil
}
func (n *Node) GetAttributeNode(name string) *Attr        { return n.attrNode(n.nameIndex(name)) }
func (n *Node) GetAttributeNodeNS(ns, local string) *Attr { return n.attrNode(n.attrIndex(ns, local)) }
func (n *Node) attrNode(i int) *Attr {
	if i < 0 {
		return nil
	}
	a := n.Attributes[i]
	key := attributeKey{a.Namespace, a.Key}
	if v := n.attrNodes[key]; v != nil {
		return v
	}
	if n.attrNodes == nil {
		n.attrNodes = make(map[attributeKey]*Node)
	}
	v := n.newNode(AttributeNode, a.Key)
	v.NamespaceURI = a.Namespace
	v.Prefix = a.Prefix
	v.value = a.Val
	v.OwnerElement = n
	n.attrNodes[key] = v
	return v
}
func (n *Node) SetAttributeNode(v *Attr) (*Attr, error) {
	if v == nil || v.Type != AttributeNode {
		return nil, HierarchyRequestError
	}
	if v.OwnerElement != nil && v.OwnerElement != n {
		return nil, InUseAttributeError
	}
	i := n.attrIndex(v.NamespaceURI, v.Data)
	old := n.attrNode(i)
	if old == v {
		return v, nil
	}
	if old != nil {
		old.OwnerElement = nil
	}
	if n.attrNodes == nil {
		n.attrNodes = make(map[attributeKey]*Node)
	}
	v.OwnerElement = n
	v.OwnerDocument = n.Document()
	n.attrNodes[attributeKey{v.NamespaceURI, v.Data}] = v
	n.setAttr(i, Attribute{Namespace: v.NamespaceURI, Key: v.Data, Val: v.value, Prefix: v.Prefix})
	return old, nil
}
func (n *Node) RemoveAttributeNode(v *Attr) error {
	if v == nil || v.OwnerElement != n {
		return NotFoundError
	}
	n.RemoveAttributeNS(v.NamespaceURI, v.Data)
	return nil
}
func (n *Node) Value() string { return n.value }
func (n *Node) SetValue(value string) {
	n.value = value
	if e := n.OwnerElement; e != nil {
		e.setAttr(e.attrIndex(n.NamespaceURI, n.Data), Attribute{Namespace: n.NamespaceURI, Key: n.Data, Prefix: n.Prefix, Val: value})
	}
}
