package web

import (
	"slices"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"golang.org/x/net/html/atom"
)

// selectOf is the select element that an option belongs to.
func selectOf(o *dom.Node) *dom.Node {
	p := o.Parent
	if p.Is(atom.Optgroup) {
		p = p.Parent
	}
	if p.Is(atom.Select) {
		return p
	}
	return nil
}

func selectOptions(s *dom.Node) (out []*dom.Node) {
	for c := s.FirstChild; c != nil; c = c.NextSibling {
		if c.Is(atom.Option) {
			out = append(out, c)
		} else if c.Is(atom.Optgroup) {
			for o := c.FirstChild; o != nil; o = o.NextSibling {
				if o.Is(atom.Option) {
					out = append(out, o)
				}
			}
		}
	}
	return out
}

func optionText(o *dom.Node) string {
	var b []byte
	for c := o.FirstChild; c != nil; {
		if c.Type == dom.TextNode || c.Type == dom.CDATASectionNode {
			b = append(b, c.Data...)
		}
		if c.Is(atom.Script) || c.Type == dom.ElementNode && c.NamespaceURI == dom.SVG && c.Data == "script" {
			c = c.After(o)
		} else {
			c = c.Next(o)
		}
	}
	return join(dom.Tokens(string(b)))
}

func join(s []string) (out string) {
	for i, v := range s {
		if i > 0 {
			out += " "
		}
		out += v
	}
	return out
}

func optionValue(o *dom.Node) string {
	if v, ok := o.GetAttributeNS("", "value"); ok {
		return v
	}
	return optionText(o)
}

// marked tells whether the option asks to be selected.
func marked(o *dom.Node) bool {
	if s := stateOf(o); s != nil && s.dirtyChecked {
		return s.checked
	}
	if s := stateOf(o); s != nil && s.checked {
		return true // new Option(..., true)
	}
	return o.HasAttributeNS("", "selected")
}

// isSelected applies the rules of the select element: without multiple the last
// marked option counts, and if none is the first that is not disabled.
func isSelected(o *dom.Node) bool {
	s := selectOf(o)
	if s == nil || s.HasAttributeNS("", "multiple") {
		return marked(o)
	}
	return selected(s) == o
}

func selected(s *dom.Node) (last *dom.Node) {
	options := selectOptions(s)
	for _, o := range options {
		if marked(o) {
			last = o
		}
	}
	if last != nil || displaySize(s) != 1 {
		return last
	}
	if st := stateOf(s); st != nil && st.dirtyChecked {
		return nil // selectedIndex = -1
	}
	for _, o := range options {
		if !disabled(o) {
			return o
		}
	}
	return nil
}

func displaySize(s *dom.Node) int {
	v := getAttr(s, "size")
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' || n > 1000 {
			break
		}
		n = n*10 + int(c-'0')
	}
	if n > 0 {
		return n
	}
	if s.HasAttributeNS("", "multiple") {
		return 4
	}
	return 1
}

// option is an option element.
type option struct{ node }

func (o *option) Label() string {
	if v := o.attr("label"); v != "" {
		return v
	}
	return optionText(o.n)
}
func (o *option) Selected() bool { return isSelected(o.n) }
func (o *option) SetSelected(v bool) error {
	o.w.mark(o.n, v)
	return nil
}
func (o *option) Value() string { return optionValue(o.n) }
func (o *option) Text() string  { return optionText(o.n) }
func (o *option) Index() int32 {
	if s := selectOf(o.n); s != nil {
		return int32(slices.Index(selectOptions(s), o.n))
	}
	return 0
}

func (w *Window) mark(o *dom.Node, on bool) {
	s := selectOf(o)
	if on && s != nil && !s.HasAttributeNS("", "multiple") {
		for _, v := range selectOptions(s) {
			if v != o && marked(v) {
				c := w.obj(v).(*option).state()
				c.checked, c.dirtyChecked = false, true
			}
		}
	}
	if s != nil {
		w.obj(s).(*selectElement).state().dirtyChecked = false
	}
	c := w.obj(o).(*option).state()
	c.checked, c.dirtyChecked = on, true
	o.Changed()
}

// selectElement is a select element.
type selectElement struct{ node }

func (s *selectElement) Type() string {
	if s.has("multiple") {
		return "select-multiple"
	}
	return "select-one"
}
func (s *selectElement) Options() api.HTMLOptionsCollection {
	n := s.n
	return &optionList{collection{nodeList{s.w, n.LiveList(func() []*dom.Node { return selectOptions(n) })}}, s}
}
func (s *selectElement) SelectedOptions() api.HTMLCollection {
	n := s.n
	return &collection{nodeList{s.w, n.LiveList(func() (out []*dom.Node) {
		for _, o := range selectOptions(n) {
			if isSelected(o) {
				out = append(out, o)
			}
		}
		return out
	})}}
}
func (s *selectElement) Length() uint32 { return uint32(len(selectOptions(s.n))) }

const maxOptions = 100_000

func (s *selectElement) SetLength(v uint32) error {
	list := selectOptions(s.n)
	if v > maxOptions && int(v) > len(list) {
		return nil
	}
	for _, o := range list[min(int(v), len(list)):] {
		o.Remove()
	}
	for i := len(list); i < int(v); i++ {
		s.n.AppendChild(s.make(atom.Option))
	}
	return nil
}
func (s *selectElement) SelectedIndex() int32 {
	return int32(slices.IndexFunc(selectOptions(s.n), isSelected))
}
func (s *selectElement) choose(match func(i int, o *dom.Node) bool) {
	var hit *dom.Node
	for i, o := range selectOptions(s.n) {
		c := s.w.obj(o).(*option).state()
		c.checked, c.dirtyChecked = false, true
		if hit == nil && match(i, o) {
			hit = o
			c.checked = true
		}
	}
	s.state().dirtyChecked = hit == nil
	s.n.Changed()
}
func (s *selectElement) SetSelectedIndex(v int32) error {
	s.choose(func(i int, _ *dom.Node) bool { return i == int(v) })
	return nil
}
func (s *selectElement) SetValue(v string) error {
	s.choose(func(_ int, o *dom.Node) bool { return optionValue(o) == v })
	return nil
}
func (s *selectElement) Item(i uint32) (api.HTMLOptionElement, error) {
	if list := selectOptions(s.n); int64(i) < int64(len(list)) {
		return as[api.HTMLOptionElement](list[i]), nil
	}
	return nil, nil
}
func (s *selectElement) NamedItem(name string) (api.HTMLOptionElement, error) {
	return as[api.HTMLOptionElement](dom.StaticList(selectOptions(s.n)).NamedItem(name)), nil
}
func (s *selectElement) Add(e, before any) error {
	n := domNode(e)
	var ref *dom.Node
	switch b := before.(type) {
	case nil:
	case noder:
		ref = b.dom()
		if !s.n.Contains(ref) || ref == s.n {
			return ex(dom.NotFoundError)
		}
	default:
		i, ok := toInt(before)
		if list := selectOptions(s.n); ok && i >= 0 && i < len(list) {
			ref = list[i]
		}
	}
	if n.Contains(s.n) {
		return ex(dom.HierarchyRequestError)
	}
	if ref == n {
		return nil
	}
	parent := s.n
	if ref != nil {
		parent = ref.Parent
	}
	return ex(parent.InsertBefore(n, ref))
}

func toInt(v any) (int, bool) {
	switch v := v.(type) {
	case int32:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

func (s *selectElement) Remove2(i int32) error {
	if list := selectOptions(s.n); i >= 0 && int(i) < len(list) {
		list[i].Remove()
	}
	return nil
}
func (s *selectElement) SetIndex(i uint32, o api.HTMLOptionElement) error {
	if o == nil {
		return s.Remove2(int32(min(i, 1<<31-1)))
	}
	list := selectOptions(s.n)
	if int64(i) < int64(len(list)) {
		return ex(list[i].Parent.ReplaceChild(domNode(o), list[i]))
	}
	if i > maxOptions {
		return nil
	}
	if err := s.SetLength(i); err != nil {
		return err
	}
	return ex(s.n.AppendChild(domNode(o)))
}

// optionList is select.options.
type optionList struct {
	collection
	s *selectElement
}

func (*optionList) IDLName() string                  { return "HTMLOptionsCollection" }
func (l *optionList) SetLength(v uint32) error       { return l.s.SetLength(v) }
func (l *optionList) SelectedIndex() int32           { return l.s.SelectedIndex() }
func (l *optionList) SetSelectedIndex(v int32) error { return l.s.SetSelectedIndex(v) }
func (l *optionList) Add(e, before any) error        { return l.s.Add(e, before) }
func (l *optionList) Remove(i int32) error           { return l.s.Remove2(i) }
func (l *optionList) SetIndex(i uint32, o api.HTMLOptionElement) error {
	return l.s.SetIndex(i, o)
}
