package web

import (
	"github.com/AriT93/bobo/engine/css/selector"
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// interfaces are the HTML elements whose interface is not HTML, their name with
// a capital letter and Element.
var interfaces = map[string]string{
	"a": "Anchor", "address": "", "area": "Area", "article": "", "aside": "", "abbr": "", "acronym": "", "audio": "Audio",
	"b": "", "base": "Base", "basefont": "", "bdi": "", "bdo": "", "big": "", "blockquote": "Quote", "body": "Body", "br": "BR", "button": "Button",
	"canvas": "Canvas", "caption": "TableCaption", "center": "", "cite": "", "code": "", "col": "TableCol", "colgroup": "TableCol",
	"data": "Data", "datalist": "DataList", "dd": "", "del": "Mod", "details": "Details", "dfn": "", "dialog": "Dialog", "dir": "Directory", "div": "Div", "dl": "DList", "dt": "",
	"em": "", "embed": "Embed", "fieldset": "FieldSet", "figcaption": "", "figure": "", "font": "Font", "footer": "", "form": "Form", "frame": "Frame", "frameset": "FrameSet",
	"h1": "Heading", "h2": "Heading", "h3": "Heading", "h4": "Heading", "h5": "Heading", "h6": "Heading", "head": "Head", "header": "", "hgroup": "", "hr": "HR", "html": "Html",
	"i": "", "iframe": "IFrame", "img": "Image", "input": "Input", "ins": "Mod", "kbd": "", "label": "Label", "legend": "Legend", "li": "LI", "link": "Link", "listing": "Pre",
	"main": "", "map": "Map", "mark": "", "marquee": "Marquee", "menu": "Menu", "meta": "Meta", "meter": "Meter", "nav": "", "nobr": "", "noembed": "", "noframes": "", "noscript": "",
	"object": "Object", "ol": "OList", "optgroup": "OptGroup", "option": "Option", "output": "Output", "p": "Paragraph", "param": "Param", "picture": "Picture", "plaintext": "", "pre": "Pre", "progress": "Progress",
	"q": "Quote", "rb": "", "rp": "", "rt": "", "rtc": "", "ruby": "", "s": "", "samp": "", "script": "Script", "search": "", "section": "", "select": "Select", "slot": "Slot", "small": "", "source": "Source", "span": "Span", "strike": "", "strong": "", "style": "Style", "sub": "", "summary": "", "sup": "",
	"table": "Table", "tbody": "TableSection", "td": "TableCell", "template": "Template", "textarea": "TextArea", "tfoot": "TableSection", "th": "TableCell", "thead": "TableSection", "time": "Time", "title": "Title", "tr": "TableRow", "track": "Track", "tt": "",
	"u": "", "ul": "UList", "var": "", "video": "Video", "wbr": "", "xmp": "Pre",
}

func elementName(n *dom.Node) string {
	switch n.NamespaceURI {
	case dom.HTML:
		if v, ok := interfaces[n.Data]; ok {
			return "HTML" + v + "Element"
		}
		if validCustomName(n.Data) {
			return "HTMLElement"
		}
		return "HTMLUnknownElement"
	case dom.SVG:
		switch n.Data {
		case "svg":
			return "SVGSVGElement"
		case "a":
			return "SVGAElement"
		case "circle":
			return "SVGCircleElement"
		case "ellipse":
			return "SVGEllipseElement"
		case "line":
			return "SVGLineElement"
		case "path":
			return "SVGPathElement"
		case "polygon":
			return "SVGPolygonElement"
		case "polyline":
			return "SVGPolylineElement"
		case "rect":
			return "SVGRectElement"
		case "text":
			return "SVGTextElement"
		case "tspan":
			return "SVGTSpanElement"
		case "image":
			return "SVGImageElement"
		case "use":
			return "SVGUseElement"
		case "foreignObject":
			return "SVGForeignObjectElement"
		case "symbol":
			return "SVGSymbolElement"
		case "defs":
			return "SVGDefsElement"
		case "linearGradient":
			return "SVGLinearGradientElement"
		case "radialGradient":
			return "SVGRadialGradientElement"
		case "stop":
			return "SVGStopElement"
		case "clipPath":
			return "SVGClipPathElement"
		case "mask":
			return "SVGMaskElement"
		case "pattern":
			return "SVGPatternElement"
		case "marker":
			return "SVGMarkerElement"
		case "filter":
			return "SVGFilterElement"
		case "title":
			return "SVGTitleElement"
		case "desc":
			return "SVGDescElement"
		}
		return "SVGElement"
	case dom.MathML:
		return "MathMLElement"
	}
	return "Element"
}

func (n *node) NamespaceURI() *string { return opt(n.n.NamespaceURI) }
func (n *node) Prefix() *string       { return opt(n.n.Prefix) }
func (n *node) LocalName() string     { return n.n.Data }
func (n *node) TagName() string {
	name := n.Name()
	if n.n.NamespaceURI == dom.HTML && n.n.HTMLDocument() {
		return upper(name)
	}
	return name
}

func upper(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' {
			return c - 32
		}
		return c
	}, s)
}

func lower(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'A' && c <= 'Z' {
			return c + 32
		}
		return c
	}, s)
}

func (n *node) attr(name string) string {
	v, _ := n.n.GetAttributeNS("", name)
	return v
}
func (n *node) has(name string) bool { return n.n.HasAttributeNS("", name) }
func (n *node) set(name, value string) {
	n.n.SetAttributeNS("", name, value)
}

// put sets an attribute or removes it.
func (n *node) put(name, value string, on bool) {
	if on {
		n.set(name, value)
	} else {
		n.n.RemoveAttributeNS("", name)
	}
}

func (n *node) ReflectGet(name string) (string, bool) { return n.n.GetAttributeNS("", name) }
func (n *node) ReflectSet(name string, v *string)     { n.put(name, str(v), v != nil) }

// The document reflects dir of its html element.
func (d *document) ReflectGet(name string) (string, bool) {
	if e := domNode(d.DocumentElement()); e.Is(atom.Html) {
		return e.GetAttributeNS("", name)
	}
	return "", false
}
func (d *document) ReflectSet(name string, v *string) {
	if e := domNode(d.DocumentElement()); e.Is(atom.Html) {
		d.w.obj(e).(based).base().ReflectSet(name, v)
	}
}
func (n *node) ReflectURL(v string) string {
	if u, err := n.w.resolve(n.n.Document(), v); err == nil {
		return u.Href()
	}
	return v
}
func (n *node) ReflectTokens(name string) idl.Object {
	l := n.tokens[name]
	if l == nil {
		if n.tokens == nil {
			n.tokens = map[string]*tokenList{}
		}
		l = &tokenList{n: n, attr: name}
		n.tokens[name] = l
	}
	return l
}

func (n *node) Id() string                   { return n.attr("id") }
func (n *node) SetId(v string) error         { n.set("id", v); return nil }
func (n *node) ClassName() string            { return n.attr("class") }
func (n *node) SetClassName(v string) error  { n.set("class", v); return nil }
func (n *node) ClassList() api.DOMTokenList  { return n.ReflectTokens("class").(api.DOMTokenList) }
func (n *node) Slot() string                 { return n.attr("slot") }
func (n *node) SetSlot(v string) error       { n.set("slot", v); return nil }
func (n *node) Attributes() api.NamedNodeMap { return &attrMap{n} }
func (n *node) HasAttributes() (bool, error) { return len(n.n.Attributes) > 0, nil }
func (n *node) GetAttributeNames() ([]string, error) {
	out := []string{}
	for _, a := range n.n.Attributes {
		out = append(out, a.Name())
	}
	return out, nil
}

func value(v string, ok bool) (*string, error) {
	if !ok {
		return nil, nil
	}
	return &v, nil
}

func (n *node) GetAttribute(name string) (*string, error) { return value(n.n.GetAttribute(name)) }
func (n *node) GetAttributeNS(ns *string, name string) (*string, error) {
	return value(n.n.GetAttributeNS(str(ns), name))
}
func (n *node) SetAttribute(name, v string) error {
	return ex(n.n.SetAttribute(name, v))
}
func (n *node) SetAttributeNS(ns *string, name, v string) error {
	return ex(n.n.SetAttributeNS(str(ns), name, v))
}
func (n *node) RemoveAttribute(name string) error {
	n.n.RemoveAttribute(name)
	return nil
}
func (n *node) RemoveAttributeNS(ns *string, name string) error {
	n.n.RemoveAttributeNS(str(ns), name)
	return nil
}
func (n *node) ToggleAttribute(name string, force idl.Optional[bool]) (on bool, err error) {
	if force.Set {
		on, err = n.n.ToggleAttribute(name, force.Value)
	} else {
		on, err = n.n.ToggleAttribute(name)
	}
	return on, ex(err)
}
func (n *node) HasAttribute(name string) (bool, error) { return n.n.HasAttribute(name), nil }
func (n *node) HasAttributeNS(ns *string, name string) (bool, error) {
	return n.n.HasAttributeNS(str(ns), name), nil
}
func (n *node) GetAttributeNode(name string) (api.Attr, error) {
	return as[api.Attr](n.n.GetAttributeNode(name)), nil
}
func (n *node) GetAttributeNodeNS(ns *string, name string) (api.Attr, error) {
	return as[api.Attr](n.n.GetAttributeNodeNS(str(ns), name)), nil
}
func (n *node) SetAttributeNode(a api.Attr) (api.Attr, error) {
	old, err := n.n.SetAttributeNode(domNode(a))
	return as[api.Attr](old), ex(err)
}
func (n *node) SetAttributeNodeNS(a api.Attr) (api.Attr, error) { return n.SetAttributeNode(a) }
func (n *node) RemoveAttributeNode(a api.Attr) (api.Attr, error) {
	return a, ex(n.n.RemoveAttributeNode(domNode(a)))
}

func (n *node) ShadowRoot() api.ShadowRoot {
	if s := n.n.Shadow; s != nil && s.ShadowMode == "open" {
		return as[api.ShadowRoot](s)
	}
	return nil
}

func (n *node) AttachShadow(i api.ShadowRootInit) (api.ShadowRoot, error) {
	if d := n.w.definition(n.n.Data); d != nil && d.noShadow {
		return nil, notSupported("a shadow root for this element")
	}
	s, err := n.n.AttachShadow(string(i.Mode))
	if err != nil {
		return nil, ex(err)
	}
	s.Clonable, s.Serializable, s.DelegatesFocus = i.Clonable, i.Serializable, i.DelegatesFocus
	reg, _, err := registryOption(nodeRegistry(n.w, n.n), i.CustomElementRegistry)
	if err != nil {
		return nil, err
	}
	setNodeRegistry(n.w, s, reg)
	s.ManualSlots = i.SlotAssignment == api.SlotAssignmentModeManual
	if n.ce != nil && n.ce.def != nil {
		s.InternalsAvailable = true
	}
	return as[api.ShadowRoot](s), nil
}

// Markup.

func (n *node) serialize(outer bool, o html.SerializeOptions) string {
	var b strings.Builder
	o.Scripting = n.n.Document() == n.w.doc.n
	target := n.n
	if target.Content != nil && !outer {
		target = target.Content
	}
	if !n.n.HTMLDocument() {
		s, err := serializeXML(target, outer)
		if err != nil {
			return ""
		}
		return s
	}
	f := html.Serialize
	if outer {
		f = html.SerializeOuter
	}
	if f(&b, target, o) != nil {
		return ""
	}
	return b.String()
}

func (n *node) InnerHTML() string { return n.serialize(false, html.SerializeOptions{}) }
func (n *node) OuterHTML() string { return n.serialize(true, html.SerializeOptions{}) }
func (n *node) GetHTML(o api.GetHTMLOptions) (string, error) {
	so := html.SerializeOptions{SerializableShadowRoots: o.SerializableShadowRoots}
	for _, s := range o.ShadowRoots {
		so.ShadowRoots = append(so.ShadowRoots, domNode(s))
	}
	return n.serialize(false, so), nil
}

// parseFragment is the fragment parsing algorithm. It stops with an error if
// the script has to stop, since a page can parse a lot in a loop.
func (w *Window) parseFragment(context *dom.Node, markup string) (*dom.Node, error) {
	return w.parseFragmentWithOptions(context, markup, false)
}

func (w *Window) parseFragmentWithOptions(context *dom.Node, markup string, declarative bool) (*dom.Node, error) {
	return w.parseFragmentFor(context, markup, declarative, nil)
}

func (w *Window) parseFragmentFor(context *dom.Node, markup string, declarative bool, registryContext *dom.Node) (*dom.Node, error) {
	if !context.HTMLDocument() {
		return w.parseXMLFragment(context, markup)
	}
	p, err := html.NewFragmentParser(context, html.Options{Scripting: context.Document() == w.doc.n, DeclarativeShadowRoots: declarative})
	if err != nil {
		return nil, ex(err)
	}
	markup = js.USVString(markup)
	for len(markup) > 0 {
		k := min(len(markup), parseChunk)
		status, err := p.Feed([]byte(markup[:k]))
		for status == html.Paused && err == nil {
			// Scripts of a fragment never run.
			p.Script().SetHostFlag(true)
			status, err = p.Resume()
		}
		if err != nil {
			return nil, err
		}
		markup = markup[k:]
		if w.rt.Interrupted() {
			return nil, js.ErrInterrupted
		}
	}
	status, err := p.Finish()
	for status == html.Paused && err == nil {
		p.Script().SetHostFlag(true)
		status, err = p.Resume()
	}
	if err != nil {
		return nil, err
	}
	f := p.Fragment()
	for v := f.FirstChild; v != nil; v = v.Next(f) {
		if isScript(v) {
			v.SetHostFlag(true)
		}
	}
	if registryContext != nil {
		if registryContext.CustomRegistry == dom.NullRegistry {
			dom.WalkShadows(f, func(n *dom.Node) {
				if n.CustomRegistry == nil {
					n.SetCustomRegistry(dom.NullRegistry)
				}
			})
		}
		registry := nodeRegistry(w, registryContext)
		if registry != nil && registry != w.registry {
			doc := registryContext.Document()
			documentDefault := registryContext.CustomRegistry == nil && doc != nil && doc.CustomRegistry == registry
			dom.WalkShadows(f, func(n *dom.Node) {
				if documentDefault {
					if n.Type != dom.ElementNode || n.NamespaceURI != dom.HTML || n.CustomRegistry != nil && (n.CustomRegistry != dom.NullRegistry || n.KeepCustomElementRegistryNull) {
						return
					}
					n.SetCustomRegistry(registry)
				} else if n.CustomRegistry == nil {
					n.SetCustomRegistry(registry)
				}
			})
		}
	}
	w.upgradeCustomElements(f)
	return f, nil
}

const parseChunk = 32 << 10

func (n *node) SetInnerHTML(s string) error {
	context := n.n
	if context.Type == dom.ShadowRootNode {
		context = context.Host
	}
	f, err := n.w.parseFragmentFor(context, s, false, n.n)
	if err != nil {
		return err
	}
	to := n.n
	if to.Content != nil {
		to = to.Content
	}
	return ex(to.ReplaceAll(f))
}

func (n *node) SetHTMLUnsafe(s string) error {
	context := n.n
	if context.Type == dom.ShadowRootNode {
		context = context.Host
	}
	f, err := n.w.parseFragmentFor(context, s, true, n.n)
	if err != nil {
		return err
	}
	to := n.n
	if to.Content != nil {
		to = to.Content
	}
	return ex(to.ReplaceAll(f))
}

func (n *node) SetOuterHTML(s string) error {
	p := n.n.Parent
	if p == nil {
		return nil
	}
	if p.Type == dom.DocumentNode {
		return idl.NewDOMException("NoModificationAllowedError", "the element has no parent element")
	}
	if p.Type != dom.ElementNode {
		p = n.body()
	}
	f, err := n.w.parseFragment(p, s)
	if err != nil {
		return err
	}
	if p := n.n.Parent; p != nil {
		return ex(p.ReplaceChild(f, n.n))
	}
	return nil
}

// body makes a body element as a context for parsing.
func (n *node) body() *dom.Node {
	e, _ := n.n.Document().CreateElementNS(dom.HTML, "body")
	return e
}

// where finds the parent and the place for insertAdjacentHTML and the like.
func (n *node) where(s string) (parent, before *dom.Node, err error) {
	switch lower(s) {
	case "beforebegin":
		return n.n.Parent, n.n, nil
	case "afterbegin":
		return n.n, n.n.FirstChild, nil
	case "beforeend":
		return n.n, nil, nil
	case "afterend":
		return n.n.Parent, n.n.NextSibling, nil
	}
	return nil, nil, syntaxError("%q is not a position", s)
}

func (n *node) InsertAdjacentElement(where string, e api.Element) (api.Element, error) {
	p, before, err := n.where(where)
	if err != nil || p == nil {
		return nil, err
	}
	return e, ex(p.InsertBefore(domNode(e), before))
}

func (n *node) InsertAdjacentText(where, s string) error {
	p, before, err := n.where(where)
	if err != nil || p == nil {
		return err
	}
	return ex(p.InsertBefore(n.n.Document().CreateTextNode(s), before))
}

func (n *node) InsertAdjacentHTML(where, s string) error {
	p, _, err := n.where(where)
	if err != nil {
		return err
	}
	if p == nil || p.Type == dom.DocumentNode {
		return idl.NewDOMException("NoModificationAllowedError", "the element has no parent element")
	}
	context := p
	if p.Type != dom.ElementNode || p.Is(atom.Html) && p.HTMLDocument() {
		context = n.body()
	}
	f, err := n.w.parseFragment(context, s)
	if err != nil {
		return err
	}
	p, before, _ := n.where(where)
	return ex(p.InsertBefore(f, before))
}

// shadowRoot is a ShadowRoot.
type shadowRoot struct{ node }

func (*shadowRoot) IDLName() string              { return "ShadowRoot" }
func (s *shadowRoot) Mode() api.ShadowRootMode   { return api.ShadowRootMode(s.n.ShadowMode) }
func (s *shadowRoot) DelegatesFocus() bool       { return s.n.DelegatesFocus }
func (s *shadowRoot) Serializable() bool         { return s.n.Serializable }
func (s *shadowRoot) Clonable() bool             { return s.n.Clonable }
func (s *shadowRoot) Host() api.Element          { return as[api.Element](s.n.Host) }
func (s *shadowRoot) ActiveElement() api.Element { return s.w.active(s.n) }
func (s *shadowRoot) SlotAssignment() api.SlotAssignmentMode {
	if s.n.ManualSlots {
		return api.SlotAssignmentModeManual
	}
	return api.SlotAssignmentModeNamed
}

// attrMap is a NamedNodeMap.
type attrMap struct{ n *node }

func (*attrMap) IDLName() string       { return "NamedNodeMap" }
func (m *attrMap) TraceJS(t idl.Trace) { m.n.n.TraceTo(t) }
func (m *attrMap) Length() uint32      { return uint32(len(m.n.n.Attributes)) }
func (m *attrMap) Item(i uint32) (api.Attr, error) {
	if int64(i) >= int64(len(m.n.n.Attributes)) {
		return nil, nil
	}
	a := m.n.n.Attributes[i]
	return as[api.Attr](m.n.n.GetAttributeNodeNS(a.Namespace, a.Key)), nil
}
func (m *attrMap) GetNamedItem(name string) (api.Attr, error) { return m.n.GetAttributeNode(name) }
func (m *attrMap) GetNamedItemNS(ns *string, name string) (api.Attr, error) {
	return m.n.GetAttributeNodeNS(ns, name)
}
func (m *attrMap) SetNamedItem(a api.Attr) (api.Attr, error)   { return m.n.SetAttributeNode(a) }
func (m *attrMap) SetNamedItemNS(a api.Attr) (api.Attr, error) { return m.n.SetAttributeNode(a) }
func (m *attrMap) remove(a api.Attr) (api.Attr, error) {
	if a == nil {
		return nil, ex(dom.NotFoundError)
	}
	return m.n.RemoveAttributeNode(a)
}
func (m *attrMap) RemoveNamedItem(name string) (api.Attr, error) {
	a, _ := m.n.GetAttributeNode(name)
	return m.remove(a)
}
func (m *attrMap) RemoveNamedItemNS(ns *string, name string) (api.Attr, error) {
	a, _ := m.n.GetAttributeNodeNS(ns, name)
	return m.remove(a)
}
func (m *attrMap) SupportedNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range m.n.n.Attributes {
		name := a.Name()
		if !seen[name] && (m.n.n.NamespaceURI != dom.HTML || !m.n.n.HTMLDocument() || name == lower(name)) {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}
func (m *attrMap) SupportsName(name string) bool {
	if m.n.n.NamespaceURI == dom.HTML && m.n.n.HTMLDocument() && name != lower(name) {
		return false
	}
	return m.n.n.HasAttribute(name)
}

func (n *node) CustomElementRegistry() api.CustomElementRegistry {
	return nodeRegistry(n.w, n.n)
}

// Pointer capture needs a pointer, and there is none.
func (n *node) SetPointerCapture(int32) error         { return noPointer() }
func (n *node) ReleasePointerCapture(int32) error     { return noPointer() }
func (n *node) HasPointerCapture(int32) (bool, error) { return false, nil }

func noPointer() error { return idl.NewDOMException("NotFoundError", "there is no such pointer") }

// States adds what the page keeps outside the attributes to the states that
// selectors test.
func (w *Window) States(n *dom.Node, is selector.State) selector.State {
	set := func(s selector.State, on bool) {
		if is &^= s; on {
			is |= s
		}
	}
	if n.NamespaceURI == dom.HTML {
		switch n.DataAtom {
		case atom.Input, atom.Textarea:
			if is&selector.StatePlaceholderShown != 0 || stateOf(n) != nil && n.HasAttributeNS("", "placeholder") {
				set(selector.StatePlaceholderShown, controlValue(n) == "")
			}
			if t := inputType(n); t == "checkbox" || t == "radio" {
				set(selector.StateChecked, isChecked(n))
				if c := stateOf(n); t == "checkbox" {
					set(selector.StateIndeterminate, c != nil && c.indeterminate)
				}
			}
		case atom.Option:
			set(selector.StateChecked, isSelected(n))
		case atom.Dialog:
			c := stateOf(n)
			set(selector.StateModal, c != nil && c.modal)
		}
		switch n.DataAtom {
		case atom.Form, atom.Fieldset, atom.Input, atom.Button, atom.Select, atom.Textarea:
			valid, invalid, user := w.validityStates(n)
			set(selector.StateValid, valid)
			set(selector.StateInvalid, invalid)
			set(selector.StateUserValid, user && valid)
			set(selector.StateUserInvalid, user && invalid)
		}
		if customFormAssociated(n) {
			disabled := disabled(n)
			set(selector.StateDisabled, disabled)
			set(selector.StateEnabled, !disabled)
			valid, invalid, user := w.validityStates(n)
			set(selector.StateValid, valid)
			set(selector.StateInvalid, invalid)
			set(selector.StateUserValid, user && valid)
			set(selector.StateUserInvalid, user && invalid)
		}
		if n.DataAtom == atom.Input || n.DataAtom == atom.Textarea {
			if is&selector.StatePlaceholderShown != 0 || n.HasAttributeNS("", "placeholder") {
				shown := n.HasAttributeNS("", "placeholder") && controlValue(n) == ""
				if n.DataAtom == atom.Input {
					switch inputType(n) {
					case "text", "search", "url", "tel", "email", "password", "number":
					default:
						shown = false
					}
				}
				set(selector.StatePlaceholderShown, shown)
			}
			if _, ok := scales[inputType(n)]; ok && n.DataAtom == atom.Input {
				f := w.obj(n).(based).base()
				if lo, hi := limits(n, inputType(n)); f.WillValidate() && (!math.IsNaN(lo) || !math.IsNaN(hi)) {
					out := f.flaws()&(rangeUnderflow|rangeOverflow) != 0
					set(selector.StateInRange, !out)
					set(selector.StateOutOfRange, out)
				}
			}
		}
		if strings.Contains(n.Data, "-") {
			b, ok := n.Wrapper.(based)
			set(selector.StateDefined, !validCustomName(n.Data) || ok && b.base().ce != nil && b.base().ce.def != nil)
		}
	}
	if d, ok := n.Document().Wrapper.(*document); ok && d == w.doc {
		set(selector.StateFocus|selector.StateFocusVisible, d.focused == n)
		set(selector.StateFocusWithin, d.focused != nil && n.Contains(d.focused))
		if len(n.Attributes) > 0 {
			if _, hash, ok := strings.Cut(d.n.Info.URL, "#"); ok && hash != "" {
				id := getAttr(n, "id")
				set(selector.StateTarget, id != "" && (id == hash || id == percentDecode(hash)))
			}
		}
	}
	return is
}
