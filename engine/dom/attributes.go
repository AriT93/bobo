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
func validName(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for i, r := range s {
		if r == '_' || r == ':' || unicode.IsLetter(r) || r >= 0xc0 && r <= 0xeffff && r != 0xd7 && r != 0xf7 {
			continue
		}
		if i == 0 || !(r == '-' || r == '.' || r >= '0' && r <= '9' || r == 0xb7) {
			return false
		}
	}
	return true
}
func qualified(ns, name string) (string, string, error) {
	prefix, local, has := strings.Cut(name, ":")
	if !has {
		local = prefix
		prefix = ""
	}
	if !validName(local) || strings.Contains(local, ":") || has && !validName(prefix) {
		return "", "", InvalidCharacterError
	}
	if has && ns == "" || prefix == "xml" && ns != XML || (prefix == "xmlns" || name == "xmlns") != (ns == XMLNS) {
		return "", "", NamespaceError
	}
	return prefix, local, nil
}

type attributeKey struct{ ns, local string }

func (n *Node) attrIndex(ns, local string) int {
	for i, a := range n.Attr {
		if a.Namespace == ns && a.Key == local {
			return i
		}
	}
	return -1
}
func (n *Node) nameIndex(name string) int {
	if n.Namespace == HTML {
		name = lower(name)
	}
	for i, a := range n.Attr {
		if a.Name() == name {
			return i
		}
	}
	return -1
}
func (n *Node) GetAttribute(name string) (string, bool) { return n.attrValue(n.nameIndex(name)) }
func (n *Node) GetAttributeNS(ns, local string) (string, bool) {
	return n.attrValue(n.attrIndex(ns, local))
}
func (n *Node) attrValue(i int) (string, bool) {
	if i < 0 {
		return "", false
	}
	return n.Attr[i].Val, true
}
func (n *Node) HasAttribute(name string) bool        { return n.nameIndex(name) >= 0 }
func (n *Node) HasAttributeNS(ns, local string) bool { return n.attrIndex(ns, local) >= 0 }
func (n *Node) SetAttribute(name, value string) error {
	if !validName(name) {
		return InvalidCharacterError
	}
	if n.Namespace == HTML {
		name = lower(name)
	}
	i := n.nameIndex(name)
	a := Attribute{Key: name}
	if i >= 0 {
		a = n.Attr[i]
	}
	a.Val = value
	n.setAttr(i, a)
	return nil
}
func (n *Node) SetAttributeNS(ns, name, value string) error {
	prefix, local, err := qualified(ns, name)
	if err != nil {
		return err
	}
	i := n.attrIndex(ns, local)
	if i >= 0 {
		prefix = n.Attr[i].Prefix
	}
	n.setAttr(i, Attribute{Namespace: ns, Key: local, Prefix: prefix, Val: value})
	return nil
}
func (n *Node) setAttr(i int, a Attribute) {
	r := MutationRecord{Type: Attributes, Name: a.Key, Namespace: a.Namespace}
	if i < 0 {
		n.Attr = append(n.Attr, a)
	} else {
		old := n.Attr[i].Val
		r.OldValue = &old
		n.Attr[i] = a
		if v := n.attrNodes[attributeKey{a.Namespace, a.Key}]; v != nil {
			v.value = a.Val
		}
	}
	n.invalidate()
	n.queue(r)
}
func (n *Node) RemoveAttribute(name string)        { n.removeAttr(n.nameIndex(name)) }
func (n *Node) RemoveAttributeNS(ns, local string) { n.removeAttr(n.attrIndex(ns, local)) }
func (n *Node) removeAttr(i int) {
	if i < 0 {
		return
	}
	a := n.Attr[i]
	key := attributeKey{a.Namespace, a.Key}
	if v := n.attrNodes[key]; v != nil {
		v.OwnerElement = nil
		delete(n.attrNodes, key)
	}
	n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
	n.invalidate()
	n.queue(MutationRecord{Type: Attributes, Name: a.Key, Namespace: a.Namespace, OldValue: &a.Val})
}
func (n *Node) ToggleAttribute(name string, force ...bool) (bool, error) {
	if !validName(name) {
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
	if !validName(name) {
		return nil, InvalidCharacterError
	}
	return n.newNode(AttributeNode, lower(name)), nil
}
func (n *Node) CreateAttributeNS(ns, name string) (*Attr, error) {
	prefix, local, err := qualified(ns, name)
	if err != nil {
		return nil, err
	}
	a := n.newNode(AttributeNode, local)
	a.Namespace = ns
	a.Prefix = prefix
	return a, nil
}
func (n *Node) GetAttributeNode(name string) *Attr        { return n.attrNode(n.nameIndex(name)) }
func (n *Node) GetAttributeNodeNS(ns, local string) *Attr { return n.attrNode(n.attrIndex(ns, local)) }
func (n *Node) attrNode(i int) *Attr {
	if i < 0 {
		return nil
	}
	a := n.Attr[i]
	key := attributeKey{a.Namespace, a.Key}
	if v := n.attrNodes[key]; v != nil {
		return v
	}
	if n.attrNodes == nil {
		n.attrNodes = make(map[attributeKey]*Node)
	}
	v := n.newNode(AttributeNode, a.Key)
	v.Namespace = a.Namespace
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
	i := n.attrIndex(v.Namespace, v.Data)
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
	n.attrNodes[attributeKey{v.Namespace, v.Data}] = v
	n.setAttr(i, Attribute{Namespace: v.Namespace, Key: v.Data, Val: v.value, Prefix: v.Prefix})
	return old, nil
}
func (n *Node) RemoveAttributeNode(v *Attr) error {
	if v == nil || v.OwnerElement != n {
		return NotFoundError
	}
	n.RemoveAttributeNS(v.Namespace, v.Data)
	return nil
}
func (n *Node) Value() string { return n.value }
func (n *Node) SetValue(value string) {
	n.value = value
	if e := n.OwnerElement; e != nil {
		e.setAttr(e.attrIndex(n.Namespace, n.Data), Attribute{Namespace: n.Namespace, Key: n.Data, Prefix: n.Prefix, Val: value})
	}
}
