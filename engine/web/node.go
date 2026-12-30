package web

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// node is the object of a node. One type implements most interfaces, as the
// bindings check the class of a receiver and IDLName gives the class. Where the
// members of two interfaces clash, the types below embed it.
type node struct {
	target
	n            *dom.Node
	tokens       map[string]*tokenList
	css          *style
	form         *control      // state of a form control or a dialog
	ce           *elementState // of a custom element
	registry     *registry
	registrySet  bool
	adopted      []*styleSheet // of a document or shadow root
	sheet        *styleSheet   // of a style or link element
	loading      *sheetLoad    // that is not done
	image        *image
	ariaExplicit map[string][]*dom.Node
	frame        *Frame // of an iframe that is in a page
	// forceAsync is for scripts that no parser made. clicking is on during
	// click(). enabled is for a link that once had the disabled attribute, and
	// parsed for a style element that the parser made.
	forceAsync, clicking, enabled, parsed bool
}

type noder interface{ dom() *dom.Node }

func (n *node) dom() *dom.Node { return n.n }

// base gives the node in all the types that embed it.
func (n *node) base() *node { return n }

type based interface{ base() *node }

// domNode takes the node out of an argument, which may be nil.
func domNode(n any) *dom.Node {
	if n == nil {
		return nil
	}
	return n.(noder).dom()
}

// obj returns the object of a node.
func (w *Window) obj(n *dom.Node) any {
	if n.Wrapper != nil {
		return n.Wrapper
	}
	b := node{n: n}
	b.w, b.t = w, n
	var o any
	switch n.Type {
	case dom.DocumentNode:
		o = &document{node: b}
	case dom.ShadowRootNode:
		o = &shadowRoot{b}
	default:
		o = &b
		if n.Type == dom.ElementNode && n.NamespaceURI == dom.SVG && n.Data == "a" {
			o = &svgAnchor{node: &b}
		}
		if n.Type == dom.ElementNode && n.NamespaceURI == dom.HTML {
			switch n.DataAtom {
			case atom.Form:
				o = &form{node: b}
			case atom.Select:
				o = &selectElement{b}
			case atom.Textarea:
				o = &textarea{b}
			case atom.Fieldset:
				o = &fieldset{b}
			case atom.Datalist:
				o = &datalist{b}
			case atom.Progress:
				o = &progress{b}
			case atom.Meter:
				o = &meter{b}
			case atom.Option:
				o = &option{b}
			}
		}
	}
	n.Wrapper = o
	return o
}

// window finds the page of a node.
func window(n *dom.Node) *Window {
	w, _ := n.Document().Info.Host.(*Window)
	return w
}

// as returns the object of a node, or nil for no node.
func as[T any](n *dom.Node) (x T) {
	if n != nil {
		x, _ = window(n).obj(n).(T)
	}
	return x
}

// el is as for a result of the selector package.
func el(e selector.Element) api.Element {
	n, _ := e.(*dom.Node)
	return as[api.Element](n)
}

func (n *node) TraceJS(t idl.Trace) {
	n.n.TraceJS(t)
	if n.ce != nil {
		if n.ce.internals != nil {
			t.Keep(n.ce.internals)
		}
		if n.ce.form != nil {
			keepAll(t, n.w.obj(n.ce.form))
		}
		if n.ce.validityAnchor != nil {
			keepAll(t, n.w.obj(n.ce.validityAnchor))
		}
		for _, entry := range n.ce.formValue {
			if entry.file != nil {
				t.Keep(entry.file)
			}
		}
		switch state := n.ce.formState.(type) {
		case []formEntry:
			for _, entry := range state {
				if entry.file != nil {
					t.Keep(entry.file)
				}
			}
		case nil:
		default:
			t.Keep(state)
		}
	}
}

func (n *node) IDLName() string {
	if n.ce != nil && n.ce.unknown {
		return "HTMLUnknownElement"
	}
	switch d := n.n; d.Type {
	case dom.ElementNode:
		return elementName(d)
	case dom.AttributeNode:
		return "Attr"
	case dom.TextNode:
		return "Text"
	case dom.CDATASectionNode:
		return "CDATASection"
	case dom.ProcessingInstructionNode:
		return "ProcessingInstruction"
	case dom.CommentNode:
		return "Comment"
	case dom.DoctypeNode:
		return "DocumentType"
	}
	return "DocumentFragment"
}

// HasCustomState exposes the set owned by ElementInternals to the selector
// matcher without storing a second copy on the DOM node.
func (n *node) HasCustomState(name string) bool {
	if n.ce == nil || n.ce.internals == nil || n.ce.internals.states == nil {
		return false
	}
	return n.ce.internals.states.entries.Has(name)
}

func (n *node) NodeType() uint16 {
	switch n.n.Type {
	case dom.ElementNode:
		return 1
	case dom.AttributeNode:
		return 2
	case dom.TextNode:
		return 3
	case dom.CDATASectionNode:
		return 4
	case dom.ProcessingInstructionNode:
		return 7
	case dom.CommentNode:
		return 8
	case dom.DocumentNode:
		return 9
	case dom.DoctypeNode:
		return 10
	}
	return 11
}

func (n *node) NodeName() string {
	switch n.n.Type {
	case dom.ElementNode:
		return n.TagName()
	case dom.AttributeNode:
		return n.Name()
	case dom.TextNode:
		return "#text"
	case dom.CDATASectionNode:
		return "#cdata-section"
	case dom.ProcessingInstructionNode:
		return n.n.Target
	case dom.CommentNode:
		return "#comment"
	case dom.DocumentNode:
		return "#document"
	case dom.DoctypeNode:
		return n.n.Data
	}
	return "#document-fragment"
}

func (n *node) BaseURI() string             { return n.w.base(n.n.Document()).Href() }
func (n *node) IsConnected() bool           { return n.n.Connected() }
func (n *node) OwnerDocument() api.Document { return as[api.Document](n.n.OwnerDocument) }
func (n *node) ParentNode() api.Node        { return as[api.Node](n.n.Parent) }
func (n *node) ParentElement() api.Element  { return el(n.n.ParentElement()) }
func (n *node) FirstChild() api.Node        { return as[api.Node](n.n.FirstChild) }
func (n *node) LastChild() api.Node         { return as[api.Node](n.n.LastChild) }
func (n *node) PreviousSibling() api.Node   { return as[api.Node](n.n.PrevSibling) }
func (n *node) NextSibling() api.Node       { return as[api.Node](n.n.NextSibling) }
func (n *node) ChildNodes() api.NodeList    { return &nodeList{w: n.w, l: n.n.ChildNodes()} }

func (n *node) NodeValue() *string {
	switch n.n.Type {
	case dom.AttributeNode:
		return ptr(n.n.Value())
	case dom.TextNode, dom.CDATASectionNode, dom.CommentNode, dom.ProcessingInstructionNode:
		return ptr(n.n.Data)
	}
	return nil
}

func (n *node) SetNodeValue(v *string) error {
	if n.NodeValue() != nil {
		n.n.SetTextContent(str(v))
	}
	return nil
}

func (n *node) TextContent() *string {
	if n.n.Type == dom.DocumentNode || n.n.Type == dom.DoctypeNode {
		return nil
	}
	return ptr(n.n.TextContent())
}

func (n *node) SetTextContent(v *string) error {
	n.n.SetTextContent(str(v))
	return nil
}

func (n *node) GetRootNode(o api.GetRootNodeOptions) (api.Node, error) {
	r := n.n.Root()
	for o.Composed && r.Type == dom.ShadowRootNode {
		r = r.Host.Root()
	}
	return as[api.Node](r), nil
}

func (n *node) HasChildNodes() (bool, error)             { return n.n.FirstChild != nil, nil }
func (n *node) Normalize() error                         { n.n.Normalize(); return nil }
func (n *node) IsEqualNode(o api.Node) (bool, error)     { return n.n.Equal(domNode(o)), nil }
func (n *node) IsSameNode(o api.Node) (bool, error)      { return n.n == domNode(o), nil }
func (n *node) Contains(o api.Node) (bool, error)        { return n.n.Contains(domNode(o)), nil }
func (n *node) LookupPrefix(ns *string) (*string, error) { return opt(n.n.LookupPrefix(str(ns))), nil }
func (n *node) IsDefaultNamespace(ns *string) (bool, error) {
	return n.n.LookupNamespaceURI("") == str(ns), nil
}
func (n *node) LookupNamespaceURI(p *string) (*string, error) {
	return opt(n.n.LookupNamespaceURI(str(p))), nil
}
func (n *node) CompareDocumentPosition(o api.Node) (uint16, error) {
	return uint16(n.n.CompareDocumentPosition(domNode(o))), nil
}

func (n *node) CloneNode(deep bool) (api.Node, error) {
	c, err := n.w.clone(n.n, deep)
	if err != nil {
		return nil, err
	}
	n.w.upgradeCopy(c)
	return as[api.Node](c), nil
}

// upgradeCopy makes custom elements of a copy that is in its document.
func (w *Window) upgradeCopy(root *dom.Node) {
	dom.WalkShadows(root, func(n *dom.Node) {
		if n.Type == dom.ElementNode {
			w.tryUpgrade(n)
		}
	})
}

// clone copies a node with the state of its form controls.
func (w *Window) clone(n *dom.Node, deep bool) (*dom.Node, error) {
	c, err := n.CloneNode(deep)
	if err != nil {
		return nil, ex(err)
	}
	if c.Info != nil {
		if !deep { // else it has the base element too
			c.Info.Base = w.base(n).Href()
		}
		w.adoptDocument(c)
	}
	w.cloned(n, c)
	return c, nil
}

func (w *Window) cloned(from, to *dom.Node) {
	a, b := from, to
	for a != nil && b != nil {
		if a.Type == dom.ElementNode {
			w.created(b)
			if b.Is(atom.Script) {
				w.obj(b).(based).base().forceAsync = true
			}
			if o, ok := a.Wrapper.(based); ok && o.base().form != nil {
				f := *o.base().form
				f.start, f.end, f.direction = 0, 0, ""
				f.selectQueued = false
				w.obj(b).(based).base().form = &f
			}
		}
		if a.Content != nil && b.Content != nil {
			// Contents hold no state, but scripts and handlers may be there.
			for v := b.Content.FirstChild; v != nil; v = v.Next(b.Content) {
				w.created(v)
			}
		}
		a, b = a.Next(from), b.Next(to)
	}
}

func (n *node) InsertBefore(c, before api.Node) (api.Node, error) {
	return c, ex(n.n.InsertBefore(domNode(c), domNode(before)))
}
func (n *node) AppendChild(c api.Node) (api.Node, error) {
	return c, ex(n.n.AppendChild(domNode(c)))
}
func (n *node) ReplaceChild(c, old api.Node) (api.Node, error) {
	return old, ex(n.n.ReplaceChild(domNode(c), domNode(old)))
}
func (n *node) RemoveChild(c api.Node) (api.Node, error) {
	return c, ex(n.n.RemoveChild(domNode(c)))
}

// nodes makes one node of the arguments of append() and the like.
func (n *node) nodes(vs []any) (*dom.Node, error) {
	doc := n.n.Document()
	one := func(v any) *dom.Node {
		if s, ok := v.(string); ok {
			return doc.CreateTextNode(s)
		}
		return domNode(v)
	}
	if len(vs) == 1 {
		return one(vs[0]), nil
	}
	f := doc.CreateDocumentFragment()
	for _, v := range vs {
		if err := f.AppendChild(one(v)); err != nil {
			return nil, ex(err)
		}
	}
	return f, nil
}

func (n *node) Prepend(vs ...any) error {
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	return ex(n.n.InsertBefore(c, n.n.FirstChild))
}

func (n *node) Append(vs ...any) error {
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	return ex(n.n.AppendChild(c))
}

func (n *node) MoveBefore(c, before api.Node) error {
	return ex(n.n.MoveBefore(domNode(c), domNode(before)))
}

func (n *node) ReplaceChildren(vs ...any) error {
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	return ex(n.n.ReplaceAll(c))
}

// siblings finds the nearest sibling that is not among the arguments.
func (n *node) sibling(vs []any, next bool) *dom.Node {
	in := map[*dom.Node]bool{}
	for _, v := range vs {
		if _, ok := v.(string); !ok {
			in[domNode(v)] = true
		}
	}
	for s := n.n; ; {
		if next {
			s = s.NextSibling
		} else {
			s = s.PrevSibling
		}
		if s == nil || !in[s] {
			return s
		}
	}
}

func (n *node) Before(vs ...any) error {
	p := n.n.Parent
	if p == nil {
		return nil
	}
	prev := n.sibling(vs, false)
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	at := p.FirstChild
	if prev != nil {
		at = prev.NextSibling
	}
	return ex(p.InsertBefore(c, at))
}

func (n *node) After(vs ...any) error {
	p := n.n.Parent
	if p == nil {
		return nil
	}
	next := n.sibling(vs, true)
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	return ex(p.InsertBefore(c, next))
}

func (n *node) ReplaceWith(vs ...any) error {
	p := n.n.Parent
	if p == nil {
		return nil
	}
	next := n.sibling(vs, true)
	c, err := n.nodes(vs)
	if err != nil {
		return err
	}
	if n.n.Parent == p {
		return ex(p.ReplaceChild(c, n.n))
	}
	return ex(p.InsertBefore(c, next))
}

func (n *node) Remove() error { n.n.Remove(); return nil }

func (n *node) Children() api.HTMLCollection {
	return &collection{nodeList: nodeList{w: n.w, l: &n.n.Children().NodeList}}
}
func (n *node) FirstElementChild() api.Element { return el(n.n.FirstElement()) }
func (n *node) LastElementChild() api.Element {
	for c := n.n.LastChild; c != nil; c = c.PrevSibling {
		if c.Type == dom.ElementNode {
			return as[api.Element](c)
		}
	}
	return nil
}
func (n *node) ChildElementCount() (count uint32) {
	for c := n.n.FirstElement(); c != nil; c = c.NextElement() {
		count++
	}
	return count
}
func (n *node) PreviousElementSibling() api.Element { return el(n.n.PreviousElement()) }
func (n *node) NextElementSibling() api.Element     { return el(n.n.NextElement()) }

func (n *node) GetElementById(id string) (api.Element, error) {
	return as[api.Element](n.n.GetElementById(id)), nil
}

func parseSelector(s string) (selector.List, error) {
	l, err := selector.Parse(js.USVString(s))
	if err != nil {
		return nil, syntaxError("%q is not a valid selector", s)
	}
	return l, nil
}

func (n *node) matcher() *selector.Matcher {
	m := &selector.Matcher{Quirks: n.n.Document().Mode == dom.Quirks}
	if n.n.Type == dom.ElementNode {
		m.Scope = n.n
	}
	return m
}

func (n *node) QuerySelector(s string) (api.Element, error) {
	l, err := parseSelector(s)
	if err != nil {
		return nil, err
	}
	return el(n.matcher().Query(n.n, l)), nil
}

func (n *node) QuerySelectorAll(s string) (api.NodeList, error) {
	l, err := parseSelector(s)
	if err != nil {
		return nil, err
	}
	var out []*dom.Node
	for _, e := range n.matcher().QueryAll(n.n, l) {
		out = append(out, e.(*dom.Node))
	}
	return &nodeList{w: n.w, l: dom.StaticList(out)}, nil
}

func (n *node) Matches(s string) (bool, error) {
	l, err := parseSelector(s)
	if err != nil {
		return false, err
	}
	return n.matcher().Matches(l, n.n), nil
}

func (n *node) WebkitMatchesSelector(s string) (bool, error) { return n.Matches(s) }

func (n *node) Closest(s string) (api.Element, error) {
	l, err := parseSelector(s)
	if err != nil {
		return nil, err
	}
	return el(n.matcher().Closest(l, n.n)), nil
}

func (n *node) list(c *dom.HTMLCollection) (api.HTMLCollection, error) {
	return &collection{nodeList: nodeList{w: n.w, l: &c.NodeList}}, nil
}
func (n *node) GetElementsByTagName(s string) (api.HTMLCollection, error) {
	return n.list(n.n.GetElementsByTagName(s))
}
func (n *node) GetElementsByTagNameNS(ns *string, s string) (api.HTMLCollection, error) {
	return n.list(n.n.GetElementsByTagNameNS(str(ns), s))
}
func (n *node) GetElementsByClassName(s string) (api.HTMLCollection, error) {
	return n.list(n.n.GetElementsByClassName(s))
}

// live makes a collection of descendants of HTML elements that match.
func (n *node) live(match func(*dom.Node) bool) *collection {
	return &collection{nodeList: nodeList{w: n.w, l: n.n.Live(match)}}
}

// The members of attributes, character data and doctypes.

func (n *node) Name() string {
	if n.n.Prefix != "" {
		return n.n.Prefix + ":" + n.n.Data
	}
	return n.n.Data
}
func (n *node) Specified() bool           { return true }
func (n *node) OwnerElement() api.Element { return as[api.Element](n.n.OwnerElement) }

func (n *node) doctype(key string) string {
	for _, a := range n.n.Attributes {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func (n *node) PublicId() string { return n.doctype("public") }
func (n *node) SystemId() string { return n.doctype("system") }

func (n *node) Data() string { return n.n.Data }
func (n *node) SetData(s string) error {
	return ex(n.n.ReplaceData(0, n.n.Length(), s))
}
func (n *node) Length() uint32 { return uint32(n.n.Length()) }
func (n *node) SubstringData(offset, count uint32) (string, error) {
	size := n.Length()
	if offset > size {
		return "", ex(dom.IndexSizeError)
	}
	return dom.SliceData(n.n.Data, int(offset), int(offset+min(count, size-offset))), nil
}
func (n *node) AppendData(s string) error { return ex(n.n.ReplaceData(n.n.Length(), 0, s)) }
func (n *node) InsertData(offset uint32, s string) error {
	return ex(n.n.ReplaceData(int(offset), 0, s))
}
func (n *node) DeleteData(offset, count uint32) error {
	return ex(n.n.ReplaceData(int(offset), int(count), ""))
}
func (n *node) ReplaceData(offset, count uint32, s string) error {
	return ex(n.n.ReplaceData(int(offset), int(count), s))
}
func (n *node) WholeText() string {
	first := n.n
	text := func(n *dom.Node) bool {
		return n != nil && (n.Type == dom.TextNode || n.Type == dom.CDATASectionNode)
	}
	for text(first.PrevSibling) {
		first = first.PrevSibling
	}
	var b strings.Builder
	for ; text(first); first = first.NextSibling {
		b.WriteString(first.Data)
	}
	return b.String()
}
func (n *node) SplitText(offset uint32) (api.Text, error) {
	t, err := n.n.SplitText(int(offset))
	return as[api.Text](t), ex(err)
}
func (n *node) Target() string                    { return n.n.Target }
func (n *node) AssignedSlot() api.HTMLSlotElement { return as[api.HTMLSlotElement](n.n.Slot()) }

// constructed nodes: new Text() and so on.
type textStatics struct{ w *Window }

func (s textStatics) New(data string) (api.Text, error) {
	return as[api.Text](s.w.doc.n.CreateTextNode(data)), nil
}

type commentStatics struct{ w *Window }

func (s commentStatics) New(data string) (api.Comment, error) {
	return as[api.Comment](s.w.doc.n.CreateComment(data)), nil
}

type fragmentStatics struct{ w *Window }

func (s fragmentStatics) New() (api.DocumentFragment, error) {
	return as[api.DocumentFragment](s.w.doc.n.CreateDocumentFragment()), nil
}

type piStatics struct{ w *Window }

func (s piStatics) New(target, data string) (api.ProcessingInstruction, error) {
	n, err := s.w.doc.n.CreateProcessingInstruction(target, data)
	return as[api.ProcessingInstruction](n), ex(err)
}
