package web

import (
	"cmp"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"golang.org/x/net/html/atom"
)

// hook connects a document to the things that follow a change of its tree:
// scripts, custom elements, event handler attributes and clicks.
func (w *Window) hook(d *dom.Document) {
	d.Info.Hooks = dom.Hooks{
		RegistryDefault: func() (any, bool) { return w.registry, true },
		TreeChanged: func(_, child *dom.Node, _ bool) {
			if !w.formAssociatedCustomElements {
				return
			}
			dom.WalkShadows(child, func(n *dom.Node) {
				if customFormAssociated(n) {
					w.updateCustomForm(n)
				}
			})
		},
		Watch:        w.watch,
		Connected:    w.connected,
		Disconnected: w.disconnected,
		Moved:        w.moved,
		Attribute:    w.attribute,
		Children: func(n, child *dom.Node, added bool) func() {
			if w.page.opt.AllowHeavyResources && n.Is(atom.Picture) {
				if child.Is(atom.Source) {
					if added {
						w.pictureChanged(n, child)
					} else {
						next := child.NextSibling
						return func() { w.pictureSourceRemoved(n, next) }
					}
				} else if child.Is(atom.Img) {
					if added {
						w.loadImageForMutation(child)
					} else {
						return func() { w.loadImageForMutation(child) }
					}
				}
			}
			if added && n.DataAtom == atom.Script && !w.parsing { // also of SVG
				w.prepare(n, nil)
			}
			return nil
		},
		SlotsChanged:  func() { w.slotsChanged(d) },
		Created:       w.created,
		ParserElement: w.parserElement,
		Adopted: func(n *dom.Node, from *dom.Document) {
			if n.CustomRegistrySet && n.CustomRegistry == nil {
				n.CustomRegistry = w.registry
			}
			if from == nil || from.Info == nil || from.Info.Host == nil {
				w.created(n) // by a parser
				return
			}
			if t, ok := n.Wrapper.(targeter); ok {
				t.events().w = w
			}
			if n.Is(atom.Img) || isImageInput(n) {
				w.loadImage(n)
			}
			if b, ok := n.Wrapper.(based); ok && b.base().ce != nil {
				w.callback(b.base(), "adoptedCallback", w.obj(from), w.obj(n.Document()))
			}
		},
		Activation: w.activation,
	}
}

// hookInert keeps custom-element reactions working in documents without a
// browsing context. These documents are used to inspect untrusted markup, so
// they must not start loads, run handlers, apply policies, or upgrade elements.
func (w *Window) hookInert(d *dom.Document) {
	d.Info.Hooks = dom.Hooks{
		RegistryDefault: func() (any, bool) {
			if d.Info.View != nil {
				return w.registry, true
			}
			return nil, false
		},
		Watch: func(n *dom.Node) bool {
			b, ok := n.Wrapper.(based)
			return ok && b.base().ce != nil && b.base().ce.custom && b.base().ce.def != nil
		},
		Connected: func(list []*dom.Node) {
			for _, n := range list {
				if b, ok := n.Wrapper.(based); ok && b.base().ce != nil && b.base().ce.custom {
					w.callback(b.base(), "connectedCallback")
				}
			}
		},
		Disconnected: func(list []*dom.Node) {
			for _, n := range list {
				if b, ok := n.Wrapper.(based); ok && b.base().ce != nil && b.base().ce.custom {
					w.callback(b.base(), "disconnectedCallback")
				}
			}
		},
		Moved: func(list []*dom.Node) {
			for _, n := range list {
				b, ok := n.Wrapper.(based)
				if !ok || b.base().ce == nil || !b.base().ce.custom {
					continue
				}
				if b.base().ce.def.calls["connectedMoveCallback"] != nil {
					w.callback(b.base(), "connectedMoveCallback")
					continue
				}
				w.callback(b.base(), "disconnectedCallback")
				w.callback(b.base(), "connectedCallback")
			}
		},
		Attribute: func(n *dom.Node, ns, name string, old, value *string) {
			if b, ok := n.Wrapper.(based); ok && b.base().ce != nil && b.base().ce.custom && ns == "" {
				w.attributeChanged(b.base(), name, ns, old, value)
			}
		},
		Adopted: func(n *dom.Node, from *dom.Document) {
			if d.Info.View != nil && n.CustomRegistrySet && n.CustomRegistry == nil {
				n.CustomRegistry = w.registry
			}
			if from == nil || from.Info == nil || from.Info.Host == nil {
				return
			}
			if b, ok := n.Wrapper.(based); ok && b.base().ce != nil && b.base().ce.custom {
				w.callback(b.base(), "adoptedCallback", w.obj(from), w.obj(n.Document()))
			}
		},
		SlotsChanged: func() { w.slotsChanged(d) },
	}
}

func (w *Window) watch(n *dom.Node) bool {
	if w.formAssociatedCustomElements && n.Is(atom.Legend) {
		return true
	}
	if w.formAssociatedCustomElements && n.Is(atom.Fieldset) {
		return true
	}
	if len(w.formAttrs) != 0 && (n.NamespaceURI == dom.HTML && n.Is(atom.Form) || n.HasAttributeNS("", "id")) {
		return true
	}
	if w.page.opt.AllowHeavyResources && (n.Is(atom.Img) || n.Is(atom.Video)) {
		return true
	}
	if n.NamespaceURI == dom.HTML && (n.DataAtom == atom.Script || n.DataAtom == atom.Meta || n.DataAtom == atom.Style || n.DataAtom == atom.Link || n.DataAtom == atom.Iframe || n.DataAtom == atom.Frame || strings.Contains(n.Data, "-") || n.HasAttributeNS("", "is")) || n.HasAttributeNS("", "nonce") {
		return true
	}
	if n.NamespaceURI == dom.SVG && (n.Data == "script" || n.Data == "style") {
		return true
	}
	b, ok := n.Wrapper.(based)
	return ok && b.base().ce != nil
}

func (w *Window) connected(list []*dom.Node) {
	parsing := w.parsing
	refreshOwners := false
	var legendFieldsets []*dom.Node
	for _, n := range list {
		w.hideNonce(n)
		switch {
		case isScript(n):
			if !parsing {
				w.prepare(n, nil)
			}
			continue
		case n.Is(atom.Meta):
			w.metaPolicy(n)
			continue
		case isSheetOwner(n):
			w.ownSheet(n)
			continue
		case isFrame(n):
			w.addFrame(n)
		case w.page.opt.AllowHeavyResources && (n.Is(atom.Img) || isImageInput(n)):
			w.loadImage(n)
		case w.page.opt.AllowHeavyResources && n.Is(atom.Video):
			w.video(n)
		}
		if b, ok := n.Wrapper.(based); ok && b.base().ce != nil && b.base().ce.def != nil {
			w.callback(b.base(), "connectedCallback")
			w.updateCustomForm(n)
		} else {
			w.tryUpgrade(n)
		}
		if w.formAssociatedCustomElements && n.Is(atom.Legend) && n.Parent != nil && n.Parent.Is(atom.Fieldset) {
			if w.legendSets == nil {
				w.legendSets = make(map[*dom.Node]*dom.Node)
			}
			w.legendSets[n] = n.Parent
			legendFieldsets = append(legendFieldsets, n.Parent)
		}
		if len(w.formAttrs) != 0 && (n.Is(atom.Form) || n.HasAttributeNS("", "id")) {
			refreshOwners = true
		}
	}
	if refreshOwners {
		w.refreshFormAttributeOwners()
	}
	w.refreshCustomFormDisabled(legendFieldsets)
}

func (w *Window) disconnected(list []*dom.Node) {
	refreshOwners := false
	var legendFieldsets []*dom.Node
	for _, n := range list {
		if w.pointerDown == n {
			w.pointerDown = nil
		}
		if w.pointerTarget == n {
			w.pointerTarget = nil
		}
		if w.sheets.owners[n] {
			w.disownSheet(n)
		}
		if isFrame(n) {
			w.removeFrame(n)
		}
		if b, ok := n.Wrapper.(based); ok {
			w.callback(b.base(), "disconnectedCallback")
			if customFormAssociated(n) {
				w.updateCustomForm(n)
			}
		}
		if w.formAssociatedCustomElements && n.Is(atom.Legend) {
			if fieldset := w.legendSets[n]; fieldset != nil {
				legendFieldsets = append(legendFieldsets, fieldset)
				delete(w.legendSets, n)
			}
		}
		if len(w.formAttrs) != 0 && (n.Is(atom.Form) || n.HasAttributeNS("", "id")) {
			refreshOwners = true
		}
	}
	if refreshOwners {
		w.refreshFormAttributeOwners()
	}
	w.refreshCustomFormDisabled(legendFieldsets)
}

func (w *Window) refreshCustomFormDisabled(fieldsets []*dom.Node) {
	if len(fieldsets) == 0 {
		return
	}
	seen := make(map[*dom.Node]struct{}, len(fieldsets))
	for _, fieldset := range fieldsets {
		if _, ok := seen[fieldset]; ok {
			continue
		}
		seen[fieldset] = struct{}{}
		for n := fieldset; n != nil; n = n.Next(fieldset) {
			if customFormAssociated(n) {
				w.updateCustomForm(n)
			}
		}
	}
}

func (w *Window) enableFormAssociatedCustomElements() {
	if w.formAssociatedCustomElements {
		return
	}
	w.formAssociatedCustomElements = true
	w.legendSets = make(map[*dom.Node]*dom.Node)
	dom.WalkShadows(w.doc.n, func(n *dom.Node) {
		if n.Is(atom.Legend) && n.Parent != nil && n.Parent.Is(atom.Fieldset) {
			w.legendSets[n] = n.Parent
		}
	})
}

func (w *Window) moved(list []*dom.Node) {
	for _, n := range list {
		if w.sheets.owners[n] {
			w.sheetsChanged() // the order is another one
		}
		b, ok := n.Wrapper.(based)
		if !ok || b.base().ce == nil || b.base().ce.def == nil {
			continue
		}
		if b.base().ce.def.calls["connectedMoveCallback"] != nil {
			w.callback(b.base(), "connectedMoveCallback")
			w.updateCustomForm(n)
			continue
		}
		w.callback(b.base(), "disconnectedCallback")
		w.callback(b.base(), "connectedCallback")
		w.updateCustomForm(n)
	}
}

func (w *Window) attribute(n *dom.Node, ns, name string, old, value *string) {
	if b, ok := n.Wrapper.(based); ok {
		base := b.base()
		if ns == "" {
			delete(base.ariaExplicit, name)
		}
		if base.ce != nil {
			w.attributeChanged(base, name, ns, old, value)
			if ns == "" && name == "form" {
				w.updateCustomForm(n)
			}
		}
	}
	if ns == "" && name == "disabled" && (customFormAssociated(n) || n.Is(atom.Fieldset)) {
		for v := n; v != nil; v = v.Next(n) {
			if customFormAssociated(v) {
				w.updateCustomForm(v)
			}
		}
	}
	if ns == "" && name == "id" && len(w.formAttrs) != 0 {
		w.refreshFormAttributeOwners()
	}
	if ns != "" {
		return
	}
	switch {
	case n.Is(atom.Input) && name == "type":
		oldType := "text"
		if old != nil {
			oldType = lower(*old)
			if !slices.Contains(inputTypes, oldType) {
				oldType = "text"
			}
		}
		w.inputTypeChanged(n, oldType)
		if oldType == "image" && inputType(n) != "image" {
			image := w.obj(n).(*node)
			if pending := w.images.pending[image]; pending != nil {
				pending.stop()
			}
			image.image = nil
			w.imageChanged()
		} else if inputType(n) == "image" && oldType != "image" {
			w.loadImage(n)
		}
	case name == "nonce":
		n.Nonce = nil
	case name == "open" && n.Is(atom.Details) && (old == nil) != (value == nil):
		w.toggled(n, value != nil)
	case len(name) > 2 && name[:2] == "on":
		w.attributeHandler(n, name[2:], value)
	case isSheetOwner(n):
		w.sheetAttribute(n, name, value)
	case w.page.opt.AllowHeavyResources && n.Is(atom.Source) && n.Parent != nil && n.Parent.Is(atom.Picture) && (name == "srcset" || name == "sizes" || name == "media" || name == "type"):
		w.pictureChanged(n.Parent, n)
	case w.page.opt.AllowHeavyResources && n.Is(atom.Video) && name == "src" && n.Connected():
		w.video(n)
	case n.Is(atom.Img) && (name == "src" || name == "srcset" || name == "sizes" || relevantImageStateChange(n, name, old, value)):
		w.loadImageForMutation(n)
	case isImageInput(n) && name == "src":
		w.loadImage(n)
	case isFrame(n):
		w.frameAttribute(n, name, value)
	case name == "src" && old == nil && n.Is(atom.Script) && !w.parsing:
		w.prepare(n, nil)
	}
}

func relevantImageStateChange(n *dom.Node, name string, old, value *string) bool {
	if !imageHasSource(n) {
		return false
	}
	switch name {
	case "crossorigin":
		return crossOriginState(old) != crossOriginState(value)
	case "referrerpolicy":
		return referrerPolicyState(old) != referrerPolicyState(value)
	case "loading":
		return loadingState(old) != loadingState(value)
	}
	return false
}

func imageHasSource(n *dom.Node) bool {
	if n.HasAttributeNS("", "src") || n.HasAttributeNS("", "srcset") {
		return true
	}
	for s := n.PrevSibling; s != nil && n.Parent != nil && n.Parent.Is(atom.Picture); s = s.PrevSibling {
		if s.Is(atom.Source) && s.HasAttributeNS("", "srcset") {
			return true
		}
	}
	return false
}

func crossOriginState(value *string) string {
	if value == nil {
		return "no-cors"
	}
	if lower(strings.TrimSpace(*value)) == "use-credentials" {
		return "use-credentials"
	}
	return "anonymous"
}

func referrerPolicyState(value *string) string {
	if value == nil {
		return "default"
	}
	switch lower(strings.TrimSpace(*value)) {
	case "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url":
		return "explicit:" + lower(strings.TrimSpace(*value))
	default:
		return "default"
	}
}

func loadingState(value *string) string {
	if value == nil {
		return "eager"
	}
	switch lower(strings.TrimSpace(*value)) {
	case "lazy":
		return "lazy"
	default:
		return "eager"
	}
}

// created looks at the attributes of an element that came with some.
func (w *Window) created(n *dom.Node) {
	if n.Is(atom.Img) || isImageInput(n) {
		w.loadImage(n)
	}
	for i := range n.Attributes {
		if a := &n.Attributes[i]; a.Namespace == "" && len(a.Key) > 2 && a.Key[:2] == "on" {
			w.attributeHandler(n, a.Key[2:], &a.Val)
		}
	}
}

func isImageInput(n *dom.Node) bool {
	return n.Is(atom.Input) && inputType(n) == "image"
}

// policy is the content security policy. The host enforces the one of the
// response for requests, whatever this process does. The rest happens here:
// inline scripts, eval and meta elements.
type policy struct {
	header, meta csp.List
	text         []string // of meta
}

func (w *Window) setPolicy(header []string) error {
	w.policy = policy{}
	for _, h := range header {
		w.policy.header = append(w.policy.header, csp.Parse(h)...)
	}
	return w.applyPolicy()
}

func (w *Window) policies() csp.List {
	return append(w.policy.header[:len(w.policy.header):len(w.policy.header)], w.policy.meta...)
}

func (w *Window) applyPolicy() error {
	l := w.policies()
	if !l.Eval() {
		w.rl.ForbidEval()
	}
	if !l.Wasm() {
		_, err := w.rl.Delete(w.rl.Global(), "WebAssembly")
		return err
	}
	return nil
}

func (w *Window) metaPolicy(n *dom.Node) {
	if lower(getAttr(n, "http-equiv")) != "content-security-policy" || n.Document() != w.doc.n || !n.Parent.Is(atom.Head) || len(w.policy.meta) > 32 {
		return
	}
	w.policy.meta = append(w.policy.meta, csp.Parse(getAttr(n, "content")).WithoutMeta()...)
	w.policy.text = append(w.policy.text, getAttr(n, "content"))
	w.report(w.applyPolicy())
}

func (w *Window) inlineAllowed(directive string, n *dom.Node, source string) bool {
	nonce := ""
	if b, ok := as[any](n).(based); ok {
		nonce = b.base().Nonce()
	}
	if w.policies().Inline(directive, nonce, js.USVString(source)) {
		return true
	}
	what := "script"
	if directive == "style-src-elem" {
		what = "style sheet"
	}
	w.host.Console("error", "the content security policy forbids an inline "+what)
	return false
}

func (w *Window) evalAllowed() bool { return w.policies().Eval() }

// allows judges a request of the page by the policies in meta elements. The
// host does it again with those of the response.
func (w *Window) allows(r Request) bool {
	u, err := url.Parse(r.URL, nil)
	self, serr := url.Parse(cmp.Or(w.self, w.doc.n.Info.URL), nil)
	if err != nil || serr != nil {
		return false
	}
	if w.scope != nil && (r.Destination == "script" || r.Destination == "json") {
		r.Destination = "worker-script"
	}
	return w.policies().Allows(csp.Request{URL: u, Self: self, Destination: r.Destination, Nonce: r.Nonce, ParserInserted: r.ParserInserted})
}

func isBase(n *dom.Node) bool { return n.Is(atom.Base) && n.HasAttributeNS("", "href") }

// baseElement is the first base element with an address. It is looked up once
// for each change of the tree.
func (w *Window) baseElement(d *dom.Document) *dom.Node {
	c := &w.baseCache
	if v := d.Version(); c.doc != d || c.version != v {
		c.doc, c.version, c.node = d, v, find(d, isBase)
		if c.node != nil && d == w.doc.n {
			if u, err := url.Parse(getAttr(c.node, "href"), nil); err == nil && !w.allows(Request{URL: u.Href(), Destination: "base"}) {
				c.node = nil
			}
		}
	}
	return c.node
}

// activation is what a click on an element does.
type activation struct {
	w *Window
	n *dom.Node
}

func (w *Window) activation(n *dom.Node) dom.Activation {
	if n.NamespaceURI != dom.HTML {
		return nil
	}
	switch n.DataAtom {
	case atom.A, atom.Area:
		if !n.HasAttributeNS("", "href") {
			return nil
		}
	case atom.Button:
	case atom.Input:
		// Input's activation behavior depends on its type when the click
		// event finishes. A listener can change a text input into a submit
		// button before its default action runs.
	case atom.Label:
	case atom.Summary:
		if p := n.Parent; !p.Is(atom.Details) || child(p, atom.Summary) != n {
			return nil
		}
	default:
		return nil
	}
	return &activation{w, n}
}

func (a *activation) node() *node { return a.w.obj(a.n).(based).base() }

func (a *activation) Before(*dom.Event) {
	if !a.n.Is(atom.Input) || disabled(a.n) {
		return
	}
	s := a.node().state()
	switch inputType(a.n) {
	case "checkbox":
		s.wasChecked, s.wasUncertain = isChecked(a.n), s.indeterminate
		s.checked, s.dirtyChecked, s.indeterminate = !s.wasChecked, true, false
	case "radio":
		s.before = nil
		for _, r := range append(radios(a.n), a.n) {
			if isChecked(r) {
				s.before = append(s.before, r)
			}
		}
		a.node().SetChecked(true)
	}
	a.n.Changed()
}

func (a *activation) Canceled(*dom.Event) {
	if !a.n.Is(atom.Input) || disabled(a.n) {
		return
	}
	s := a.node().state()
	switch inputType(a.n) {
	case "checkbox":
		s.checked, s.indeterminate = s.wasChecked, s.wasUncertain
	case "radio":
		s.checked = false
		for _, r := range s.before {
			if r.Is(atom.Input) && inputType(r) == "radio" {
				a.w.obj(r).(*node).SetChecked(true)
			}
		}
		s.before = nil
	}
	a.n.Changed()
}

func (a *activation) Activate(e *dom.Event) {
	w, n := a.w, a.n
	switch n.DataAtom {
	case atom.A, atom.Area:
		if n.HasAttributeNS("", "download") {
			return
		}
		if u, err := w.resolve(n.Document(), getAttr(n, "href")); err == nil && n.Connected() {
			w.follow(n, w.targetOf(n, "target"), Navigation{URL: u.Href(), Method: "GET", ReferrerPolicy: getAttr(n, "referrerpolicy")})
		}
	case atom.Summary:
		d := a.w.obj(n.Parent).(*node)
		d.put("open", "", !d.has("open"))
	case atom.Label:
		c, _ := a.node().Control().(*node)
		if c == nil || disabled(c.n) {
			return
		}
		// A click on the control itself is not one on its label.
		if t, ok := e.Target.(*dom.Node); ok {
			for ; t != nil && t != n; t = t.Parent {
				if t == c.n || t.Is(atom.A) || t.Is(atom.Button) || t.Is(atom.Input) {
					return
				}
			}
		}
		c.Focus(api.FocusOptions{})
		c.Click()
	default:
		if disabled(n) {
			return
		}
		f := formOwner(n)
		switch typ := inputType(n); {
		case n.Is(atom.Input) && (typ == "checkbox" || typ == "radio"):
			if s := a.node().state(); typ == "radio" && len(s.before) == 1 && s.before[0] == n {
				return // it was checked before
			}
			if n.Connected() {
				w.fire(n, "input", true, false)
				w.fire(n, "change", true, false)
			}
		case f == nil:
		case isSubmit(n):
			w.obj(f).(*form).submit(n)
		case lower(getAttr(n, "type")) == "reset":
			w.obj(f).(*form).Reset()
		}
	}
}

var _ api.HTMLScriptElement = (*node)(nil)

// toggled follows a details element that opened or closed. Those of a name
// have one that is open at most.
func (w *Window) toggled(n *dom.Node, open bool) {
	if group := getAttr(n, "name"); open && group != "" {
		r := n.Root()
		for v := r; v != nil; v = v.Next(r) {
			if v != n && v.Is(atom.Details) && getAttr(v, "name") == group && v.HasAttributeNS("", "open") {
				v.RemoveAttributeNS("", "open")
			}
		}
	}
	states := [2]string{"closed", "open"}
	before, after := states[b2i(!open)], states[b2i(open)]
	w.post(func() error {
		e := &toggleEvent{event{w: w}, api.ToggleEventInit{OldState: before, NewState: after}}
		e.init("toggle", api.EventInit{})
		w.fireEvent(n, e)
		return nil
	})
}

// autofocus focuses what a modal dialog starts with.
func (w *Window) autofocus(d *dom.Node) {
	var first *node
	for v := d; v != nil; v = v.Next(d) {
		if v.Type != dom.ElementNode {
			continue
		}
		b, ok := w.obj(v).(based)
		if !ok || v == d || !b.base().focusable() {
			continue
		}
		if v.HasAttributeNS("", "autofocus") {
			first = b.base()
			break
		}
		if first == nil {
			first = b.base()
		}
	}
	if first == nil {
		w.focus(d)
		return
	}
	w.focus(first.n)
}
