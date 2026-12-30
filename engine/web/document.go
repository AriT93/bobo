package web

import (
	"strings"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// document is a Document or XMLDocument.
type document struct {
	node
	ready                         api.DocumentReadyState
	current                       *dom.Node // the script that runs
	focused                       *dom.Node
	referrer                      string
	loader                        *docLoader // while it is being parsed
	dynamicMarkupInsertionCounter int
	designOn                      bool
}

func (d *document) IDLName() string {
	if d.n.Info.XML && d.n.Info.ContentType != "text/html" {
		return "XMLDocument"
	}
	return "Document"
}

// inWindow tells whether the document is that of the window.
func (d *document) inWindow() bool { return d.w.doc == d }

func (d *document) TraceJS(t idl.Trace) {
	d.node.TraceJS(t)
	if d.current != nil {
		d.current.TraceTo(t)
	}
}

type documents struct{ w *Window }

func (s documents) New() (api.Document, error) {
	d := s.w.adoptDocument(dom.NewDocument())
	d.Info.XML, d.Info.ContentType = true, "application/xml"
	d.Info.URL = "about:blank"
	return as[api.Document](d), nil
}

func (d *document) Implementation() api.DOMImplementation { return &implementation{d} }
func (d *document) URL() string                           { return d.n.Info.URL }
func (d *document) DocumentURI() string                   { return d.n.Info.URL }
func (d *document) CompatMode() string {
	if d.n.Mode == dom.Quirks {
		return "BackCompat"
	}
	return "CSS1Compat"
}
func (d *document) CharacterSet() string  { return d.n.Info.Encoding }
func (d *document) Charset() string       { return d.n.Info.Encoding }
func (d *document) InputEncoding() string { return d.n.Info.Encoding }
func (d *document) ContentType() string   { return d.n.Info.ContentType }
func (d *document) Doctype() api.DocumentType {
	for c := d.n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == dom.DoctypeNode {
			return as[api.DocumentType](c)
		}
	}
	return nil
}
func (d *document) DocumentElement() api.Element { return el(d.n.FirstElement()) }

func (d *document) Location() api.Location {
	if !d.inWindow() {
		return nil
	}
	return d.w.location
}

func (d *document) Domain() string {
	if u, err := url.Parse(d.n.Info.URL, nil); err == nil && d.inWindow() {
		return u.Hostname()
	}
	return ""
}

func (d *document) SetDomain(v string) error {
	if v != d.Domain() || v == "" {
		return idl.NewDOMException("SecurityError", "the domain cannot be changed")
	}
	return nil
}

func (d *document) Referrer() string { return d.referrer }

func (d *document) Cookie() (string, error) {
	if !d.inWindow() {
		return "", nil
	}
	if err := d.w.cookiesAllowed(); err != nil {
		return "", err
	}
	return d.w.host.Cookie(), nil
}
func (d *document) SetCookie(v string) error {
	if d.inWindow() {
		if err := d.w.cookiesAllowed(); err != nil {
			return err
		}
		d.w.host.SetCookie(js.USVString(v))
	}
	return nil
}

func (w *Window) cookiesAllowed() error {
	if w.flags&csp.SandboxOrigin != 0 {
		return idl.NewDOMException("SecurityError", "the sandbox of the frame forbids cookies")
	}
	return nil
}

func (d *document) LastModified() string {
	return d.w.loop.Now().Format("01/02/2006 15:04:05")
}
func (d *document) ReadyState() api.DocumentReadyState {
	if d.ready == "" {
		return api.DocumentReadyStateComplete
	}
	return d.ready
}

// child finds a child of an element.
func child(n *dom.Node, names ...atom.Atom) *dom.Node {
	if n == nil {
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		for _, a := range names {
			if c.Is(a) {
				return c
			}
		}
	}
	return nil
}

func root(n *dom.Node) *dom.Node {
	r, _ := n.FirstElement().(*dom.Node)
	return r
}

func (d *document) html() *dom.Node {
	if r := root(d.n); r.Is(atom.Html) {
		return r
	}
	return nil
}
func (d *document) body() *dom.Node { return child(d.html(), atom.Body, atom.Frameset) }
func (d *document) head() *dom.Node { return child(d.html(), atom.Head) }

func find(n *dom.Node, f func(*dom.Node) bool) *dom.Node {
	for c := n.FirstChild; c != nil; c = c.Next(n) {
		if c.Type == dom.ElementNode && f(c) {
			return c
		}
	}
	return nil
}

func isTitle(n *dom.Node) bool { return n.Is(atom.Title) }

func (d *document) titleElement() *dom.Node {
	if r := root(d.n); r != nil && r.NamespaceURI == dom.SVG && r.Data == "svg" {
		for c := r.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == dom.ElementNode && c.NamespaceURI == dom.SVG && c.Data == "title" {
				return c
			}
		}
		return nil
	}
	return find(d.n, isTitle)
}

func (d *document) Title() string {
	t := d.titleElement()
	if t == nil {
		return ""
	}
	return strings.Join(dom.Tokens(childText(t)), " ")
}

func (d *document) SetTitle(v string) error {
	r, t := root(d.n), d.titleElement()
	if r == nil {
		return nil
	}
	if t == nil {
		switch {
		case r.NamespaceURI == dom.SVG && r.Data == "svg":
			t, _ = d.n.CreateElementNS(dom.SVG, "title")
			r.InsertBefore(t, r.FirstChild)
		case r.NamespaceURI == dom.HTML && d.head() != nil:
			t, _ = d.n.CreateElementNS(dom.HTML, "title")
			d.head().AppendChild(t)
		default:
			return nil
		}
	}
	t.SetTextContent(v)
	return nil
}

// childText is the child text content.
func childText(n *dom.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == dom.TextNode || c.Type == dom.CDATASectionNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

func (d *document) Body() api.HTMLElement     { return as[api.HTMLElement](d.body()) }
func (d *document) Head() api.HTMLHeadElement { return as[api.HTMLHeadElement](d.head()) }
func (d *document) SetBody(v api.HTMLElement) error {
	n := domNode(v)
	if !n.Is(atom.Body) && !n.Is(atom.Frameset) {
		return ex(dom.HierarchyRequestError)
	}
	old, r := d.body(), root(d.n)
	switch {
	case old == n:
		return nil
	case old != nil:
		return ex(old.Parent.ReplaceChild(n, old))
	case r == nil:
		return ex(dom.HierarchyRequestError)
	}
	return ex(r.AppendChild(n))
}

func (d *document) all(names ...atom.Atom) api.HTMLCollection {
	return d.live(func(n *dom.Node) bool {
		for _, a := range names {
			if n.Is(a) {
				return true
			}
		}
		return false
	})
}
func (d *document) Images() api.HTMLCollection  { return d.all(atom.Img) }
func (d *document) Embeds() api.HTMLCollection  { return d.all(atom.Embed) }
func (d *document) Plugins() api.HTMLCollection { return d.Embeds() }
func (d *document) Forms() api.HTMLCollection   { return d.all(atom.Form) }
func (d *document) Scripts() api.HTMLCollection { return d.all(atom.Script) }
func (d *document) Applets() api.HTMLCollection { return d.all() }
func (d *document) Links() api.HTMLCollection {
	return d.live(func(n *dom.Node) bool { return (n.Is(atom.A) || n.Is(atom.Area)) && n.HasAttributeNS("", "href") })
}
func (d *document) Anchors() api.HTMLCollection {
	return d.live(func(n *dom.Node) bool { return n.Is(atom.A) && n.HasAttributeNS("", "name") })
}

func (d *document) CurrentScript() api.HTMLScriptElement {
	return as[api.HTMLScriptElement](d.current)
}
func (d *document) DefaultView() api.Window {
	if !d.inWindow() || d.w.gone {
		return nil
	}
	return d.w
}
func (d *document) DesignMode() string {
	if d.designOn {
		return "on"
	}
	return "off"
}
func (d *document) SetDesignMode(v string) error {
	if v = lower(v); v == "on" || v == "off" {
		d.designOn = v == "on"
	}
	return nil
}
func (d *document) Hidden() bool { return !d.inWindow() }
func (d *document) VisibilityState() api.DocumentVisibilityState {
	if d.inWindow() {
		return api.DocumentVisibilityStateVisible
	}
	return api.DocumentVisibilityStateHidden
}

// The old color attributes are those of the body.
func (d *document) bodyAttr(name string) string {
	if b := d.body(); b.Is(atom.Body) {
		v, _ := b.GetAttributeNS("", name)
		return v
	}
	return ""
}
func (d *document) setBodyAttr(name, v string) error {
	if b := d.body(); b.Is(atom.Body) {
		b.SetAttributeNS("", name, v)
	}
	return nil
}
func (d *document) FgColor() string              { return d.bodyAttr("text") }
func (d *document) SetFgColor(v string) error    { return d.setBodyAttr("text", v) }
func (d *document) LinkColor() string            { return d.bodyAttr("link") }
func (d *document) SetLinkColor(v string) error  { return d.setBodyAttr("link", v) }
func (d *document) VlinkColor() string           { return d.bodyAttr("vlink") }
func (d *document) SetVlinkColor(v string) error { return d.setBodyAttr("vlink", v) }
func (d *document) AlinkColor() string           { return d.bodyAttr("alink") }
func (d *document) SetAlinkColor(v string) error { return d.setBodyAttr("alink", v) }
func (d *document) BgColor() string              { return d.bodyAttr("bgcolor") }
func (d *document) SetBgColor(v string) error    { return d.setBodyAttr("bgcolor", v) }

func (d *document) CustomElementRegistry() api.CustomElementRegistry {
	if d.n.CustomRegistry == dom.NullRegistry {
		return nil
	}
	if r, ok := d.n.CustomRegistry.(*registry); ok && r != nil {
		return r
	}
	if d.inWindow() {
		return d.w.registry
	}
	return nil
}
func (d *document) ActiveElement() api.Element { return d.w.active(d.n) }
func (d *document) HasFocus() (bool, error)    { return d.inWindow(), nil }
func (d *document) Clear() error               { return nil }

// active is the focused element as the tree root shows it.
func (w *Window) active(r *dom.Node) api.Element {
	d := w.obj(r.Document()).(*document)
	n := d.focused
	for n != nil && n.Connected() {
		if n.Root() == r {
			return as[api.Element](n)
		}
		n = n.Root().Host
	}
	if r != d.n {
		return nil
	}
	if b := d.body(); b != nil {
		return as[api.Element](b)
	}
	return as[api.Element](root(d.n))
}

func isOption(options any) (string, bool) {
	o, _ := options.(api.ElementCreationOptions)
	return o.Is.Value, o.Is.Set
}

func (d *document) CreateElement(name string, options any) (api.Element, error) {
	n, err := d.n.CreateElement(name)
	if err != nil {
		return nil, ex(err)
	}
	option := idl.Optional[api.CustomElementRegistry]{}
	if o, ok := options.(api.ElementCreationOptions); ok {
		option = o.CustomElementRegistry
	}
	reg, set, err := registryOption(nodeRegistry(d.w, d.n), option)
	if err != nil {
		return nil, err
	}
	if set {
		setNodeRegistry(d.w, n, reg)
	}
	return d.w.newElement(n, options, reg)
}
func (d *document) CreateElementNS(ns *string, name string, options any) (api.Element, error) {
	n, err := d.n.CreateElementNS(str(ns), name)
	if err != nil {
		return nil, ex(err)
	}
	option := idl.Optional[api.CustomElementRegistry]{}
	if o, ok := options.(api.ElementCreationOptions); ok {
		option = o.CustomElementRegistry
	}
	reg, set, err := registryOption(nodeRegistry(d.w, d.n), option)
	if err != nil {
		return nil, err
	}
	if set {
		setNodeRegistry(d.w, n, reg)
	}
	return d.w.newElement(n, options, reg)
}
func (d *document) CreateDocumentFragment() (api.DocumentFragment, error) {
	return as[api.DocumentFragment](d.n.CreateDocumentFragment()), nil
}
func (d *document) CreateTextNode(s string) (api.Text, error) {
	return as[api.Text](d.n.CreateTextNode(s)), nil
}
func (d *document) CreateComment(s string) (api.Comment, error) {
	return as[api.Comment](d.n.CreateComment(s)), nil
}
func (d *document) CreateCDATASection(s string) (api.CDATASection, error) {
	if d.n.HTMLDocument() {
		return nil, notSupported("a CDATA section in an HTML document")
	}
	n, err := d.n.CreateCDATASection(s)
	return as[api.CDATASection](n), ex(err)
}
func (d *document) CreateProcessingInstruction(target, data string) (api.ProcessingInstruction, error) {
	n, err := d.n.CreateProcessingInstruction(target, data)
	return as[api.ProcessingInstruction](n), ex(err)
}
func (d *document) CreateAttribute(name string) (api.Attr, error) {
	n, err := d.n.CreateAttribute(name)
	return as[api.Attr](n), ex(err)
}
func (d *document) CreateAttributeNS(ns *string, name string) (api.Attr, error) {
	n, err := d.n.CreateAttributeNS(str(ns), name)
	return as[api.Attr](n), ex(err)
}
func (d *document) ImportNode(v api.Node, options any) (api.Node, error) {
	deep, _ := options.(bool)
	var fallback *registry
	fallbackSpecified := false
	if o, ok := options.(api.ImportNodeOptions); ok {
		deep = !o.SelfOnly
		if o.CustomElementRegistry.Set {
			fallbackSpecified = true
			var valid bool
			if o.CustomElementRegistry.Value != nil {
				fallback, valid = o.CustomElementRegistry.Value.(*registry)
			}
			if o.CustomElementRegistry.Value == nil || !valid {
				return nil, idl.TypeErrorf("customElementRegistry is not a CustomElementRegistry")
			}
		}
	}
	if !fallbackSpecified {
		fallback, _ = d.CustomElementRegistry().(*registry)
	}
	n := domNode(v)
	if n.Type == dom.DocumentNode || n.Type == dom.ShadowRootNode {
		return nil, notSupported("importing this node")
	}
	c, err := d.w.clone(n, deep)
	if err != nil {
		return nil, err
	}
	d.setImportNodeRegistries(n, c, fallback)
	if c.OwnerDocument != d.n {
		if err := d.n.AdoptNode(c); err != nil {
			return nil, ex(err)
		}
	}
	d.w.upgradeCustomElements(c)
	return as[api.Node](c), nil
}

func (d *document) setImportNodeRegistries(sourceRoot, cloneRoot *dom.Node, fallback *registry) {
	// Clone a node step 2 uses the import registry only for nodes with no
	// registry. NullRegistry is the explicit null boundary from declarative
	// markup and must survive an import option.
	type cloneRegistry struct {
		source, clone *dom.Node
		fallback      *registry
		keptNull      bool
	}
	stack := []cloneRegistry{{source: sourceRoot, clone: cloneRoot, fallback: fallback}}
	for len(stack) > 0 {
		last := len(stack) - 1
		item := stack[last]
		stack = stack[:last]
		source, clone, childFallback := item.source, item.clone, item.fallback
		if source.Type == dom.ShadowRootNode && source.KeepCustomElementRegistryNull {
			clone.SetCustomRegistry(dom.NullRegistry)
			childFallback = nil
			item.keptNull = true
		} else if source.CustomRegistry == dom.NullRegistry || nodeRegistry(d.w, source) == nil {
			if childFallback != nil && !item.keptNull {
				clone.SetCustomRegistry(childFallback)
			} else {
				clone.SetCustomRegistry(dom.NullRegistry)
			}
		} else if r := nodeRegistry(d.w, source); r != nil && !r.scoped && d.n != d.w.doc.n {
			clone.SetCustomRegistry(dom.NullRegistry)
		}
		srcChild, cloneChild := source.FirstChild, clone.FirstChild
		for srcChild != nil && cloneChild != nil {
			stack = append(stack, cloneRegistry{source: srcChild, clone: cloneChild, fallback: childFallback, keptNull: item.keptNull})
			srcChild, cloneChild = srcChild.NextSibling, cloneChild.NextSibling
		}
		if source.Shadow != nil && clone.Shadow != nil {
			stack = append(stack, cloneRegistry{source: source.Shadow, clone: clone.Shadow})
		}
		if source.Content != nil && clone.Content != nil {
			stack = append(stack, cloneRegistry{source: source.Content, clone: clone.Content, fallback: childFallback, keptNull: item.keptNull})
		}
	}
}
func (d *document) AdoptNode(v api.Node) (api.Node, error) {
	return v, ex(d.n.AdoptNode(domNode(v)))
}
func (d *document) GetElementsByName(name string) (api.NodeList, error) {
	return &nodeList{d.w, d.n.Live(func(n *dom.Node) bool {
		v, ok := n.GetAttributeNS("", "name")
		return ok && v == name && n.NamespaceURI == dom.HTML
	})}, nil
}

// named is the document's part of named access: forms, images and so on by
// name, and some also by id.
func (d *document) named(name string) []*dom.Node {
	if name == "" {
		return nil
	}
	var out []*dom.Node
	for _, n := range d.n.Info.ByName(name) {
		if n.Is(atom.Form) || n.Is(atom.Iframe) || n.Is(atom.Img) || n.Is(atom.Embed) || n.Is(atom.Object) {
			out = append(out, n)
		}
	}
	for _, n := range d.n.Info.ByID(name) {
		if n.Is(atom.Object) || n.Is(atom.Img) && n.HasAttributeNS("", "name") {
			if v, _ := n.GetAttributeNS("", "name"); v != name {
				out = append(out, n)
			}
		}
	}
	return out
}

func (d *document) Named(name string) (any, error) {
	switch list := d.named(name); len(list) {
	case 0:
		return nil, nil
	case 1:
		return as[api.Element](list[0]), nil
	}
	return d.live(func(n *dom.Node) bool {
		for _, v := range d.named(name) {
			if v == n {
				return true
			}
		}
		return false
	}), nil
}
func (d *document) SupportsName(name string) bool { return len(d.named(name)) > 0 }
func (d *document) SupportedNames() []string {
	var out []string
	seen := map[string]bool{}
	for n := d.n.FirstChild; n != nil; n = n.Next(d.n) {
		if n.Type != dom.ElementNode || n.NamespaceURI != dom.HTML {
			continue
		}
		for _, k := range []string{"id", "name"} {
			if v, _ := n.GetAttributeNS("", k); v != "" && !seen[v] && d.SupportsName(v) {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// implementation is document.implementation.
type implementation struct{ d *document }

func (*implementation) IDLName() string           { return "DOMImplementation" }
func (i *implementation) TraceJS(t idl.Trace)     { i.d.n.TraceTo(t) }
func (*implementation) HasFeature() (bool, error) { return true, nil }
func (i *implementation) CreateDocumentType(name, public, system string) (api.DocumentType, error) {
	if !dom.ValidDoctype(name) {
		return nil, ex(dom.InvalidCharacterError)
	}
	return as[api.DocumentType](i.d.n.CreateDocumentType(name, public, system)), nil
}
func (i *implementation) CreateDocument(ns *string, name string, doctype api.DocumentType) (api.XMLDocument, error) {
	d := i.d.w.adoptDocument(dom.NewDocument())
	d.Info.XML, d.Info.ContentType = true, "application/xml"
	switch str(ns) {
	case dom.HTML:
		d.Info.ContentType = "application/xhtml+xml"
	case dom.SVG:
		d.Info.ContentType = "image/svg+xml"
	}
	var e *dom.Node
	if name != "" {
		var err error
		if e, err = d.CreateElementNS(str(ns), name); err != nil {
			return nil, ex(err)
		}
	}
	if doctype != nil {
		if err := d.AppendChild(domNode(doctype)); err != nil {
			return nil, ex(err)
		}
	}
	if e != nil {
		d.AppendChild(e)
	}
	return as[api.XMLDocument](d), nil
}
func (i *implementation) CreateHTMLDocument(title idl.Optional[string]) (api.Document, error) {
	d := i.d.w.adoptDocument(dom.NewDocument())
	d.AppendChild(d.CreateDocumentType("html", "", ""))
	add := func(to *dom.Node, name string) *dom.Node {
		e, _ := d.CreateElement(name)
		to.AppendChild(e)
		return e
	}
	h := add(d, "html")
	head := add(h, "head")
	if title.Set {
		t := add(head, "title")
		t.AppendChild(d.CreateTextNode(title.Value))
	}
	add(h, "body")
	return as[api.Document](d), nil
}
