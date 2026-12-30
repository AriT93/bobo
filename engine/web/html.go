package web

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// The members of HTML elements that do more than reflect an attribute.

// inherited walks up until an attribute decides.
func (n *node) inherited(name string, decide func(string) (bool, bool)) (value, ok bool) {
	for e := n.n; e != nil && e.Type == dom.ElementNode; e = e.Parent {
		if v, has := e.GetAttributeNS("", name); has {
			if value, ok = decide(lower(v)); ok {
				return value, true
			}
		}
	}
	return false, false
}

func (n *node) Translate() bool {
	v, ok := n.inherited("translate", func(v string) (bool, bool) { return v != "no", v == "" || v == "yes" || v == "no" })
	return v || !ok
}
func (n *node) SetTranslate(v bool) error {
	n.set("translate", map[bool]string{true: "yes", false: "no"}[v])
	return nil
}
func (n *node) Hidden() any {
	v, ok := n.n.GetAttributeNS("", "hidden")
	if ok && lower(v) == "until-found" {
		return "until-found"
	}
	return ok
}
func (n *node) SetHidden(v any) error {
	switch v := v.(type) {
	case string:
		if lower(v) == "until-found" {
			n.set("hidden", "until-found")
			return nil
		}
		n.put("hidden", "", v != "")
	case bool:
		n.put("hidden", "", v)
	case float64:
		n.put("hidden", "", v != 0 && v == v)
	default:
		n.put("hidden", "", false)
	}
	return nil
}
func (n *node) Draggable() bool {
	switch lower(n.attr("draggable")) {
	case "true":
		return true
	case "false":
		return false
	}
	return n.n.Is(atom.Img) || n.n.Is(atom.A) && n.has("href")
}
func (n *node) SetDraggable(v bool) error { n.set("draggable", strconv.FormatBool(v)); return nil }
func (n *node) Spellcheck() bool {
	v, ok := n.inherited("spellcheck", func(v string) (bool, bool) { return v != "false", v == "" || v == "true" || v == "false" })
	return v || !ok
}
func (n *node) SetSpellcheck(v bool) error { n.set("spellcheck", strconv.FormatBool(v)); return nil }
func (n *node) WritingSuggestions() string {
	v, ok := n.inherited("writingsuggestions", func(v string) (bool, bool) { return v != "false", true })
	return strconv.FormatBool(v || !ok)
}
func (n *node) Autocapitalize() string {
	v, ok := n.n.GetAttributeNS("", "autocapitalize")
	if f := formOwner(n.n); !ok && f != nil {
		v, _ = f.GetAttributeNS("", "autocapitalize")
	}
	switch v = lower(v); v {
	case "":
		return ""
	case "off", "none":
		return "none"
	case "words", "characters":
		return v
	}
	return "sentences"
}
func (n *node) ContentEditable() string {
	v, ok := n.n.GetAttributeNS("", "contenteditable")
	switch v = lower(v); {
	case ok && v == "":
		return "true"
	case v == "true" || v == "false" || v == "plaintext-only":
		return v
	}
	return "inherit"
}
func (n *node) SetContentEditable(v string) error {
	switch v = lower(v); v {
	case "inherit":
		n.n.RemoveAttributeNS("", "contenteditable")
	case "true", "false", "plaintext-only":
		n.set("contenteditable", v)
	default:
		return syntaxError("%q is not a value of contenteditable", v)
	}
	return nil
}
func (n *node) IsContentEditable() bool {
	v, _ := n.inherited("contenteditable", func(v string) (bool, bool) {
		return v != "false", v == "" || v == "true" || v == "false" || v == "plaintext-only"
	})
	return v
}
func (n *node) Dataset() api.DOMStringMap { return &stringMap{n} }

// Nonce is what the content security policy checks. It hides from the
// attribute once the element is connected, so that style sheets cannot read it.
func (n *node) Nonce() string {
	if n.n.Nonce != nil {
		return *n.n.Nonce
	}
	return n.attr("nonce")
}
func (n *node) SetNonce(v string) error { n.n.Nonce = &v; return nil }

// hideNonce empties the attribute of an element that was connected, if the
// response had a policy.
func (w *Window) hideNonce(n *dom.Node) {
	v, ok := n.GetAttributeNS("", "nonce")
	if !ok || v == "" || len(w.policy.header) == 0 || n.Document() != w.doc.n || n.NamespaceURI != dom.HTML && n.NamespaceURI != dom.SVG {
		return
	}
	w.report(n.SetAttributeNS("", "nonce", ""))
	n.Nonce = &v
}

func (n *node) TabIndex() int32 {
	if v := bind.ParseInteger(n.attr("tabindex")); v == v && v >= -1<<31 && v < 1<<31 {
		return int32(v)
	}
	switch n.n.DataAtom {
	case atom.A, atom.Area:
		if n.has("href") {
			return 0
		}
	case atom.Button, atom.Frame, atom.Iframe, atom.Input, atom.Object, atom.Select, atom.Textarea:
		return 0
	case atom.Summary:
		if p := n.n.Parent; p.Is(atom.Details) && child(p, atom.Summary) == n.n {
			return 0
		}
	}
	return -1
}

func (n *node) focusable() bool {
	if n.n.Shadow != nil && n.n.Shadow.DelegatesFocus && delegatedFocusTarget(n.n) != nil {
		return n.n.Connected() && !inert(n.n)
	}
	return n.baseFocusable()
}

func (n *node) baseFocusable() bool {
	_, ok := tabOrder(n.n)
	return ok && n.n.Connected() && !disabled(n.n) && !inert(n.n)
}

func delegatedFocusTarget(host *dom.Node) *dom.Node {
	if host == nil || host.Shadow == nil || !host.Shadow.DelegatesFocus {
		return nil
	}
	var visit func(*dom.Node) *dom.Node
	visit = func(root *dom.Node) *dom.Node {
		for n := root.FirstChild; n != nil; n = n.Next(root) {
			if n.Type == dom.ElementNode {
				if _, ok := tabOrder(n); ok && n.Connected() && !disabled(n) && !inert(n) {
					return n
				}
				if target := delegatedFocusTarget(n); target != nil {
					return target
				}
			}
			if target := visit(n); target != nil {
				return target
			}
		}
		return nil
	}
	return visit(host.Shadow)
}

func (n *node) Focus(api.FocusOptions) error {
	if n.focusable() {
		if target := delegatedFocusTarget(n.n); target != nil {
			n.w.focus(target)
		} else {
			n.w.focus(n.n)
		}
	}
	return nil
}
func (n *node) Blur() error {
	if n.w.doc.focused == n.n || n.n.Shadow != nil && n.w.doc.focused != nil && n.w.doc.focused.Root() == n.n.Shadow {
		n.w.focus(nil)
	}
	return nil
}

// focus moves the focus and tells both elements.
func (w *Window) focus(n *dom.Node) {
	d := w.doc
	old := d.focused
	if old == n {
		return
	}
	if old != nil {
		w.commitChange(old)
	}
	d.focused = nil
	changed := func(at *dom.Node) {
		if at != nil {
			at.Changed()
		}
	}
	changed(old)
	send := func(at *dom.Node, name string, bubbles bool, related *dom.Node) {
		if at == nil {
			return
		}
		e := &focusEvent{uiEvent{event: event{w: w}}}
		e.initUI(name, api.UIEventInit{EventInit: api.EventInit{Bubbles: bubbles, Composed: true}, View: w})
		if related != nil {
			e.Related = related
		}
		w.fireEvent(at, e)
	}
	send(old, "blur", false, n)
	send(old, "focusout", true, n)
	if d.focused != nil {
		return // a listener moved it
	}
	d.focused = n
	changed(n)
	if n != nil && (n.Is(atom.Input) || n.Is(atom.Textarea)) {
		v := w.obj(n).(based).base()
		v.state().lastChange = v.Value()
	}
	send(n, "focus", false, old)
	send(n, "focusin", true, old)
}

func (n *node) Click() error {
	if disabled(n.n) || n.clicking {
		return nil
	}
	n.clicking = true
	defer func() { n.clicking = false }()
	e := &pointerEvent{mouseEvent: mouseEvent{uiEvent: uiEvent{event: event{w: n.w}}}}
	e.initMouse("click", api.MouseEventInit{EventModifierInit: api.EventModifierInit{UIEventInit: api.UIEventInit{
		EventInit: api.EventInit{Bubbles: true, Cancelable: true, Composed: true}, View: n.w}}})
	e.pi.PointerId = -1
	e.Event.Host = e
	_, err := n.w.dispatch(&e.Event, n.n, n.n)
	return err
}

// Text of several elements.
func (n *node) Text() string {
	if n.n.Is(atom.A) {
		return n.n.TextContent()
	}
	return childText(n.n)
}
func (n *node) SetText(v string) error { n.n.SetTextContent(v); return nil }
func (n *node) InnerText() string {
	if n.n.Document() != n.w.doc.n {
		return n.n.TextContent()
	}
	s, err := n.w.view().InnerText(n.n)
	n.w.report(err)
	return s
}
func (n *node) OuterText() string           { return n.InnerText() }
func (n *node) SetInnerText(v string) error { return ex(n.n.ReplaceAll(rendered(n.n, v))) }
func (n *node) SetOuterText(v string) error {
	p := n.n.Parent
	if p == nil {
		return idl.NewDOMException("NoModificationAllowedError", "the element has no parent")
	}
	f, before, after := rendered(n.n, v), n.n.PrevSibling, n.n.NextSibling
	if f == nil {
		f = n.n.CreateTextNode("")
	}
	if err := p.ReplaceChild(f, n.n); err != nil {
		return ex(err)
	}
	for _, t := range []*dom.Node{before, after} {
		if t == after && t != nil {
			t = t.PrevSibling
		}
		if t == nil || t.Type != dom.TextNode {
			continue
		}
		if next := t.NextSibling; next != nil && next.Type == dom.TextNode {
			if err := t.ReplaceData(t.Length(), 0, next.Data); err != nil {
				return ex(err)
			}
			next.Remove()
		}
	}
	return nil
}

// rendered is "the rendered text fragment": text with a br for each line break.
func rendered(n *dom.Node, s string) *dom.Node {
	if s == "" {
		return nil
	}
	f := n.CreateDocumentFragment()
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			br, _ := n.CreateElementNS(dom.HTML, "br")
			f.AppendChild(br)
		}
		if line != "" {
			f.AppendChild(n.CreateTextNode(line))
		}
	}
	return f
}

func (n *node) Src() string           { return n.urlAttr("src") }
func (n *node) SetSrc(v string) error { n.set("src", v); return nil }
func (n *node) urlAttr(name string) string {
	if v, ok := n.n.GetAttributeNS("", name); ok {
		return n.ReflectURL(js.USVString(v))
	}
	return ""
}
func (n *node) Async() bool { return n.forceAsync || n.has("async") }
func (n *node) SetAsync(v bool) error {
	n.forceAsync = false
	n.put("async", "", v)
	return nil
}

// Links.

func (n *node) Href() string {
	v, ok := n.n.GetAttributeNS("", "href")
	if n.n.Is(atom.Base) {
		// Relative to the fallback base URL, not to itself.
		fallback, _ := url.Parse(n.n.Document().Info.URL, nil)
		if u, err := url.Parse(js.USVString(v), fallback); err == nil {
			return u.Href()
		}
		return v
	}
	if !ok {
		return ""
	}
	return n.ReflectURL(js.USVString(v))
}

func (n *node) link() *url.URL {
	v, ok := n.n.GetAttributeNS("", "href")
	if !ok {
		return nil
	}
	u, _ := n.w.resolve(n.n.Document(), v)
	return u
}

func (n *node) part(get func(*url.URL) string) string {
	if u := n.link(); u != nil {
		return get(u)
	}
	return ""
}

func (n *node) change(set func(*url.URL)) error {
	if u := n.link(); u != nil {
		set(u)
		n.set("href", u.Href())
	}
	return nil
}

func (n *node) Origin() string { return n.part((*url.URL).Origin) }
func (n *node) Protocol() string {
	if u := n.link(); u != nil {
		return u.Protocol()
	}
	return ":"
}
func (n *node) Username() string { return n.part((*url.URL).Username) }
func (n *node) Password() string { return n.part((*url.URL).Password) }
func (n *node) Host() string     { return n.part((*url.URL).Host) }
func (n *node) Hostname() string { return n.part((*url.URL).Hostname) }
func (n *node) Port() string     { return n.part((*url.URL).Port) }
func (n *node) Pathname() string { return n.part((*url.URL).Pathname) }
func (n *node) Search() string   { return n.part((*url.URL).Search) }
func (n *node) Hash() string     { return n.part((*url.URL).Hash) }

func (n *node) SetProtocol(v string) error { return n.change(func(u *url.URL) { u.SetProtocol(v) }) }
func (n *node) SetUsername(v string) error { return n.change(func(u *url.URL) { u.SetUsername(v) }) }
func (n *node) SetPassword(v string) error { return n.change(func(u *url.URL) { u.SetPassword(v) }) }
func (n *node) SetHost(v string) error     { return n.change(func(u *url.URL) { u.SetHost(v) }) }
func (n *node) SetHostname(v string) error { return n.change(func(u *url.URL) { u.SetHostname(v) }) }
func (n *node) SetPort(v string) error     { return n.change(func(u *url.URL) { u.SetPort(v) }) }
func (n *node) SetPathname(v string) error { return n.change(func(u *url.URL) { u.SetPathname(v) }) }
func (n *node) SetSearch(v string) error   { return n.change(func(u *url.URL) { u.SetSearch(v) }) }
func (n *node) SetHash(v string) error     { return n.change(func(u *url.URL) { u.SetHash(v) }) }

// Embedded content, which is never loaded here.

func (n *node) size(name string) uint32 {
	if v := bind.ParseInteger(n.attr(name)); v >= 0 && v < 1<<31 {
		return uint32(v)
	}
	if n.n.Is(atom.Canvas) {
		return map[string]uint32{"width": 300, "height": 150}[name]
	}
	return 0
}
func (n *node) setSize(name string, v uint32) error {
	if v > 1<<31-1 {
		v = map[string]uint32{"width": 300, "height": 150}[name]
	}
	n.set(name, strconv.Itoa(int(v)))
	return nil
}
func (n *node) SetWidth(v uint32) error  { return n.setSize("width", v) }
func (n *node) SetHeight(v uint32) error { return n.setSize("height", v) }
func (n *node) Srcdoc() string           { return n.attr("srcdoc") }
func (n *node) SetSrcdoc(v string) error { n.set("srcdoc", v); return nil }
func (n *node) NetworkState() uint16     { return 0 }
func (n *node) ReadyState() uint16       { return 0 }
func (n *node) Paused() bool             { return true }
func (n *node) Load() error              { return nil }
func (n *node) Pause() error             { return nil }
func (n *node) Start() error             { return nil }
func (n *node) Stop() error              { return nil }
func (n *node) Loop() int32 {
	if v := bind.ParseInteger(n.attr("loop")); v > 0 && v < 1<<31 {
		return int32(v)
	}
	return -1
}
func (n *node) SetLoop(v int32) error {
	if v == 0 || v < -1 {
		return ex(dom.IndexSizeError)
	}
	n.set("loop", strconv.Itoa(int(v)))
	return nil
}
func (n *node) Areas() api.HTMLCollection {
	return n.live(func(n *dom.Node) bool { return n.Is(atom.Area) })
}

func (n *node) Content() api.DocumentFragment { return as[api.DocumentFragment](n.n.Content) }

func (n *node) AssignedNodes(o api.AssignedNodesOptions) ([]api.Node, error) {
	out := []api.Node{}
	for _, v := range n.n.AssignedNodes(o.Flatten) {
		out = append(out, as[api.Node](v))
	}
	return out, nil
}
func (n *node) AssignedElements(o api.AssignedNodesOptions) ([]api.Element, error) {
	out := []api.Element{}
	for _, v := range n.n.AssignedNodes(o.Flatten) {
		if v.Type == dom.ElementNode {
			out = append(out, as[api.Element](v))
		}
	}
	return out, nil
}
func (n *node) Assign(vs ...any) error {
	var list []*dom.Node
	for _, v := range vs {
		list = append(list, domNode(v))
	}
	n.n.AssignSlot(list)
	return nil
}

// Dialogs.

func (n *node) ReturnValue() string { return n.state().value }
func (n *node) SetReturnValue(v string) error {
	n.state().value = v
	return nil
}
func (n *node) ClosedBy() string {
	switch v := lower(n.attr("closedby")); v {
	case "any", "closerequest", "none":
		return v
	}
	if n.state().modal {
		return "closerequest"
	}
	return "none"
}
func (n *node) Show() error {
	if n.has("open") {
		if !n.state().modal {
			return nil
		}
		return ex(dom.InvalidStateError)
	}
	n.set("open", "")
	return nil
}
func (n *node) ShowModal() error {
	if n.has("open") && n.state().modal {
		return nil
	}
	if n.has("open") || !n.n.Connected() {
		return ex(dom.InvalidStateError)
	}
	n.set("open", "")
	s := n.state()
	s.modal = true
	if n.n.Document() == n.w.doc.n {
		s.opener = n.w.doc.focused
		n.w.autofocus(n.n)
	}
	n.n.Changed()
	return nil
}
func (n *node) Close(v idl.Optional[string]) error {
	if !n.has("open") {
		return nil
	}
	n.n.RemoveAttributeNS("", "open")
	s := n.state()
	s.modal = false
	if o := s.opener; o != nil {
		s.opener = nil
		if o.Connected() && o.Document() == n.w.doc.n {
			n.w.focus(o)
		}
	}
	n.n.Changed()
	if v.Set {
		n.state().value = v.Value
	}
	n.w.post(func() error { n.w.fire(n.n, "close", false, false); return nil })
	return nil
}
func (n *node) RequestClose(v idl.Optional[string]) error {
	if n.has("open") && n.w.fire(n.n, "cancel", false, true) {
		return n.Close(v)
	}
	return nil
}

// Tables.

func isRow(n *dom.Node) bool     { return n.Is(atom.Tr) }
func isCell(n *dom.Node) bool    { return n.Is(atom.Td) || n.Is(atom.Th) }
func isSection(n *dom.Node) bool { return n.Is(atom.Thead) || n.Is(atom.Tbody) || n.Is(atom.Tfoot) }

func (n *node) section(name atom.Atom) *dom.Node { return child(n.n, name) }

// create makes a part of a table unless it has one.
func (n *node) create(name atom.Atom, before func(*dom.Node) bool) *dom.Node {
	if s := n.section(name); s != nil {
		return s
	}
	e := n.make(name)
	n.place(e, before)
	return e
}

func (n *node) make(name atom.Atom) *dom.Node {
	e, _ := n.n.Document().CreateElementNS(dom.HTML, name.String())
	return e
}

func (n *node) place(e *dom.Node, before func(*dom.Node) bool) error {
	c := n.n.FirstChild
	for c != nil && !(c.Type == dom.ElementNode && before(c)) {
		c = c.NextSibling
	}
	return n.n.InsertBefore(e, c)
}

func always(*dom.Node) bool      { return true }
func never(*dom.Node) bool       { return false }
func afterHead(n *dom.Node) bool { return !n.Is(atom.Caption) && !n.Is(atom.Colgroup) }

func (n *node) drop(name atom.Atom) error {
	if s := n.section(name); s != nil {
		s.Remove()
	}
	return nil
}

func (n *node) Caption() api.HTMLTableCaptionElement {
	return as[api.HTMLTableCaptionElement](n.section(atom.Caption))
}
func (n *node) SetCaption(v api.HTMLTableCaptionElement) error {
	n.drop(atom.Caption)
	if v != nil {
		return ex(n.n.InsertBefore(domNode(v), n.n.FirstChild))
	}
	return nil
}
func (n *node) THead() api.HTMLTableSectionElement {
	return as[api.HTMLTableSectionElement](n.section(atom.Thead))
}
func (n *node) TFoot() api.HTMLTableSectionElement {
	return as[api.HTMLTableSectionElement](n.section(atom.Tfoot))
}
func (n *node) setSection(v api.HTMLTableSectionElement, name atom.Atom, before func(*dom.Node) bool) error {
	if v != nil && !domNode(v).Is(name) {
		return ex(dom.HierarchyRequestError)
	}
	n.drop(name)
	if v != nil {
		return ex(n.place(domNode(v), before))
	}
	return nil
}
func (n *node) SetTHead(v api.HTMLTableSectionElement) error {
	return n.setSection(v, atom.Thead, afterHead)
}
func (n *node) SetTFoot(v api.HTMLTableSectionElement) error {
	return n.setSection(v, atom.Tfoot, never)
}
func (n *node) CreateCaption() (api.HTMLTableCaptionElement, error) {
	return as[api.HTMLTableCaptionElement](n.create(atom.Caption, always)), nil
}
func (n *node) CreateTHead() (api.HTMLTableSectionElement, error) {
	return as[api.HTMLTableSectionElement](n.create(atom.Thead, afterHead)), nil
}
func (n *node) CreateTFoot() (api.HTMLTableSectionElement, error) {
	return as[api.HTMLTableSectionElement](n.create(atom.Tfoot, never)), nil
}
func (n *node) CreateTBody() (api.HTMLTableSectionElement, error) {
	b := n.make(atom.Tbody)
	var last *dom.Node
	for c := n.n.FirstChild; c != nil; c = c.NextSibling {
		if c.Is(atom.Tbody) {
			last = c
		}
	}
	var before *dom.Node
	if last != nil {
		before = last.NextSibling
	}
	return as[api.HTMLTableSectionElement](b), ex(n.n.InsertBefore(b, before))
}
func (n *node) DeleteCaption() error { return n.drop(atom.Caption) }
func (n *node) DeleteTHead() error   { return n.drop(atom.Thead) }
func (n *node) DeleteTFoot() error   { return n.drop(atom.Tfoot) }
func (n *node) TBodies() api.HTMLCollection {
	t := n.n
	return n.live(func(n *dom.Node) bool { return n.Parent == t && n.Is(atom.Tbody) })
}

// tableRows are the rows of a table in the order of table.rows, or those of a
// section.
func tableRows(t *dom.Node) (out []*dom.Node) {
	rows := func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if isRow(c) {
				out = append(out, c)
			}
		}
	}
	if !t.Is(atom.Table) {
		rows(t)
		return out
	}
	for _, part := range []atom.Atom{atom.Thead, atom.Tbody, atom.Tfoot} {
		for c := t.FirstChild; c != nil; c = c.NextSibling {
			if c.Is(part) {
				rows(c)
			} else if part == atom.Tbody && isRow(c) {
				out = append(out, c)
			}
		}
	}
	return out
}

func (n *node) Rows() api.HTMLCollection {
	t := n.n
	return &collection{nodeList{n.w, t.LiveList(func() []*dom.Node { return tableRows(t) })}}
}

func (n *node) InsertRow(i int32) (api.HTMLTableRowElement, error) {
	rows := tableRows(n.n)
	if i < -1 || int(i) > len(rows) {
		return nil, ex(dom.IndexSizeError)
	}
	r := n.make(atom.Tr)
	var err error
	switch {
	case i >= 0 && int(i) < len(rows):
		err = rows[i].Parent.InsertBefore(r, rows[i])
	case len(rows) > 0:
		err = rows[len(rows)-1].Parent.AppendChild(r)
	case n.n.Is(atom.Table):
		var last *dom.Node
		for c := n.n.FirstChild; c != nil; c = c.NextSibling {
			if c.Is(atom.Tbody) {
				last = c
			}
		}
		if last == nil {
			last = n.make(atom.Tbody)
			n.n.AppendChild(last)
		}
		err = last.AppendChild(r)
	default:
		err = n.n.AppendChild(r)
	}
	return as[api.HTMLTableRowElement](r), ex(err)
}

func removeAt(list []*dom.Node, i int32) error {
	if i == -1 {
		if len(list) == 0 {
			return nil
		}
		i = int32(len(list) - 1)
	}
	if i < 0 || int(i) >= len(list) {
		return ex(dom.IndexSizeError)
	}
	list[i].Remove()
	return nil
}

func (n *node) DeleteRow(i int32) error { return removeAt(tableRows(n.n), i) }
func (n *node) RowIndex() int32 {
	p := n.n.Parent
	if p != nil && isSection(p) {
		p = p.Parent
	}
	if !p.Is(atom.Table) {
		return -1
	}
	return int32(slices.Index(tableRows(p), n.n))
}
func (n *node) SectionRowIndex() int32 {
	p := n.n.Parent
	if p == nil || !isSection(p) && !p.Is(atom.Table) {
		return -1
	}
	return int32(slices.Index(tableRows(p), n.n))
}

func cells(r *dom.Node) (out []*dom.Node) {
	for c := r.FirstChild; c != nil; c = c.NextSibling {
		if isCell(c) {
			out = append(out, c)
		}
	}
	return out
}
func (n *node) Cells() api.HTMLCollection {
	r := n.n
	return n.live(func(n *dom.Node) bool { return n.Parent == r && isCell(n) })
}
func (n *node) InsertCell(i int32) (api.HTMLTableCellElement, error) {
	list := cells(n.n)
	if i < -1 || int(i) > len(list) {
		return nil, ex(dom.IndexSizeError)
	}
	c := n.make(atom.Td)
	var before *dom.Node
	if i >= 0 && int(i) < len(list) {
		before = list[i]
	}
	return as[api.HTMLTableCellElement](c), ex(n.n.InsertBefore(c, before))
}
func (n *node) DeleteCell(i int32) error { return removeAt(cells(n.n), i) }
func (n *node) CellIndex() int32 {
	if !n.n.Parent.Is(atom.Tr) {
		return -1
	}
	return int32(slices.Index(cells(n.n.Parent), n.n))
}

// The factories: new Image() and so on.

type images struct{ w *Window }

func (s images) Image(width, height idl.Optional[uint32]) (api.HTMLImageElement, error) {
	n, err := s.w.doc.n.CreateElementNS(dom.HTML, "img")
	if width.Set {
		n.SetAttribute("width", strconv.Itoa(int(width.Value)))
	}
	if height.Set {
		n.SetAttribute("height", strconv.Itoa(int(height.Value)))
	}
	return as[api.HTMLImageElement](n), ex(err)
}

type audios struct{ w *Window }

func (s audios) Audio(src idl.Optional[string]) (api.HTMLAudioElement, error) {
	n, err := s.w.doc.n.CreateElementNS(dom.HTML, "audio")
	n.SetAttribute("preload", "auto")
	if src.Set {
		n.SetAttribute("src", src.Value)
	}
	return as[api.HTMLAudioElement](n), ex(err)
}

type options struct{ w *Window }

func (s options) Option(text string, value idl.Optional[string], defaultSelected, selected bool) (api.HTMLOptionElement, error) {
	n, err := s.w.doc.n.CreateElementNS(dom.HTML, "option")
	if text != "" {
		n.AppendChild(n.CreateTextNode(text))
	}
	if value.Set {
		n.SetAttribute("value", value.Value)
	}
	if defaultSelected {
		n.SetAttribute("selected", "")
	}
	s.w.obj(n).(*option).state().checked = selected
	return as[api.HTMLOptionElement](n), ex(err)
}

type scripts struct{}

func (scripts) Supports(kind string) (bool, error) {
	return slices.Contains([]string{"classic", "module", "importmap"}, kind), nil
}
