package web

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// Custom elements. An element with a definition has a queue of reactions, which
// run when the operation that caused them ends: package bind calls Push and Pop
// around each one.

// definition is what customElements.define() was told.
type definition struct {
	name           string // of the elements, or with extends the value of is
	local          string
	ctor           api.CustomElementConstructor
	ref            *js.Ref
	calls          map[string]*js.Ref
	observed       map[string]bool
	noShadow       bool
	noInternals    bool
	formAssociated bool
	registry       *registry
	stack          []*node // elements being upgraded; nil once the constructor had it
}

// elementState is the custom element part of an element.
type elementState struct {
	is                string
	def               *definition
	failed            bool
	unknown           bool // createElement failed and gave an HTMLUnknownElement
	constructing      bool
	custom            bool
	internals         *elementInternals
	form              *dom.Node
	formDisabled      bool
	disabledKnown     bool
	formValue         []formEntry
	formValueFormData bool
	formState         idl.Any
	formValueSet      bool
	validityFlags     flaws
	validationMessage string
	validityAnchor    *dom.Node
	queue             []func() error
}

type registry struct {
	w      *Window
	scoped bool
	defs   map[string]*definition
	ctors  map[*js.Ref]*definition
	wanted map[string]*idl.Promise[api.CustomElementConstructor]
	busy   bool
}

func newRegistry(w *Window, scoped bool) *registry {
	r := &registry{w: w, defs: map[string]*definition{}, ctors: map[*js.Ref]*definition{},
		wanted: map[string]*idl.Promise[api.CustomElementConstructor]{}}
	r.scoped = scoped
	return r
}

type registries struct{ w *Window }

func (r registries) New() (api.CustomElementRegistry, error) {
	return newRegistry(r.w, true), nil
}

func (*registry) IDLName() string { return "CustomElementRegistry" }

var customRE = regexp.MustCompile(`^[a-z][^\t\n\f\r \x00/>A-Z]*$`)

func validCustomName(s string) bool {
	if !strings.Contains(s, "-") || !customRE.MatchString(s) {
		return false
	}
	switch s {
	case "annotation-xml", "color-profile", "font-face", "font-face-src", "font-face-uri", "font-face-format", "font-face-name", "missing-glyph":
		return false
	}
	return true
}

// definition finds the definition for a local name.
func (w *Window) definition(name string) *definition {
	if d := w.registry.defs[name]; d != nil && d.name == d.local {
		return d
	}
	return nil
}

func (r *registry) lookup(n *dom.Node, is string) *definition {
	if n.NamespaceURI != dom.HTML {
		return nil
	}
	if d := r.defs[n.Data]; d != nil && d.name == d.local {
		return d
	}
	if is != "" {
		if d := r.defs[is]; d != nil && d.local == n.Data {
			return d
		}
	}
	return nil
}

var callbackNames = []string{"connectedCallback", "disconnectedCallback", "connectedMoveCallback", "adoptedCallback", "attributeChangedCallback", "formAssociatedCallback", "formDisabledCallback", "formResetCallback", "formStateRestoreCallback"}

func (r *registry) Define(name string, ctor api.CustomElementConstructor, o api.ElementDefinitionOptions) error {
	w, rl := r.w, r.w.rl
	v, err := bind.ToCallback(nil, ctor)
	if err != nil {
		return err
	}
	if ok, err := w.isConstructor(v); err != nil || !ok {
		return idl.TypeErrorf("the argument is not a constructor")
	}
	if !validCustomName(name) {
		return syntaxError("%q is not a valid custom element name", name)
	}
	ref, err := w.rt.NewRef(r, v)
	if err != nil {
		return err
	}
	if r.defs[name] != nil || r.ctors[ref] != nil {
		return notSupported("defining the name or constructor again")
	}
	d := &definition{name: name, local: name, ctor: ctor, ref: ref, calls: map[string]*js.Ref{}, observed: map[string]bool{}, registry: r}
	if o.Extends.Set {
		if r.scoped {
			return notSupported("a scoped registry cannot extend a built-in element")
		}
		if validCustomName(o.Extends.Value) {
			return notSupported("extending a custom element")
		}
		if _, ok := interfaces[o.Extends.Value]; !ok {
			return notSupported("extending an unknown element")
		}
		d.local = o.Extends.Value
	}
	if r.busy {
		return notSupported("define() inside itself")
	}
	r.busy = true
	defer func() { r.busy = false }()
	proto, err := rl.Get(v, "prototype")
	if err != nil {
		return err
	}
	if !proto.IsObject() {
		return idl.TypeErrorf("the prototype is not an object")
	}
	for _, k := range callbackNames {
		f, err := rl.Get(proto, k)
		if err != nil {
			return err
		}
		if f.IsUndefined() {
			continue
		}
		if !w.rt.IsCallable(f) {
			return idl.TypeErrorf("%s is not a function", k)
		}
		if d.calls[k], err = w.rt.NewRef(r, f); err != nil {
			return err
		}
	}
	strs := func(k string) ([]string, error) {
		x, err := rl.Get(v, k)
		if err != nil || x.IsUndefined() {
			return nil, err
		}
		return bind.Sequence(bind.DOMString)(&bind.Ctx{Realm: rl}, x)
	}
	if d.calls["attributeChangedCallback"] != nil {
		names, err := strs("observedAttributes")
		if err != nil {
			return err
		}
		for _, n := range names {
			d.observed[n] = true
		}
	}
	off, err := strs("disabledFeatures")
	if err != nil {
		return err
	}
	d.noShadow = slices.Contains(off, "shadow")
	d.noInternals = slices.Contains(off, "internals")
	formAssociated, err := rl.Get(v, "formAssociated")
	if err != nil {
		return err
	}
	d.formAssociated = w.rt.ToBool(formAssociated)
	r.busy = false
	r.defs[name], r.ctors[ref] = d, d
	if d.formAssociated {
		w.enableFormAssociatedCustomElements()
	}

	// Upgrade what is in the document already.
	doc := w.doc.n
	dom.WalkShadows(doc, func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.NamespaceURI == dom.HTML && n.Data == d.local {
			r.tryUpgrade(n)
		}
	})
	if p := r.wanted[name]; p != nil {
		p.Resolve(ctor)
		delete(r.wanted, name)
	}
	return nil
}

// isConstructor checks for [[Construct]] without calling anything.
func (w *Window) isConstructor(v js.Value) (bool, error) {
	test := w.rl.Cached("web.isConstructor")
	if test.IsUndefined() {
		var err error
		test, err = w.rl.Eval("start", "(P => (c => { try { new new P(c, { construct() { return {} } }); return true } catch { return false } }))(Proxy)")
		if err != nil {
			return false, err
		}
		w.rl.SetCached("web.isConstructor", test)
	}
	r, err := w.rl.Call(test, js.Undefined, v)
	return r == js.True, err
}

func (r *registry) Get(name string) (any, error) {
	if d := r.defs[name]; d != nil {
		return d.ctor, nil
	}
	return idl.Undefined{}, nil
}

func (r *registry) GetName(ctor api.CustomElementConstructor) (*string, error) {
	for _, d := range r.defs {
		if d.ctor == ctor {
			return &d.name, nil
		}
	}
	return nil, nil
}

func (r *registry) WhenDefined(name string) (*idl.Promise[api.CustomElementConstructor], error) {
	if !validCustomName(name) {
		return nil, syntaxError("%q is not a valid custom element name", name)
	}
	if d := r.defs[name]; d != nil {
		p := &idl.Promise[api.CustomElementConstructor]{}
		p.Resolve(d.ctor)
		return p, nil
	}
	p := r.wanted[name]
	if p == nil {
		p = &idl.Promise[api.CustomElementConstructor]{}
		r.wanted[name] = p
	}
	return p, nil
}

func (r *registry) Upgrade(root api.Node) error {
	dom.WalkShadows(domNode(root), func(n *dom.Node) {
		if n.Type == dom.ElementNode {
			r.tryUpgrade(n)
		}
	})
	return nil
}
func (r *registry) Initialize(root api.Node) error {
	n := domNode(root)
	if n == nil {
		return nil
	}
	if n.Type == dom.DocumentNode {
		if !r.scoped {
			return notSupported("a non-scoped registry cannot initialize a document")
		}
		if n.CustomRegistry != nil && n.CustomRegistry != dom.NullRegistry {
			return notSupported("the document already has a registry")
		}
		n.CustomRegistry = r
		return nil
	}
	dom.WalkAll(n, func(n *dom.Node) {
		if n.Type == dom.ElementNode || n.Type == dom.ShadowRootNode {
			if nodeRegistry(r.w, n) == nil {
				setNodeRegistry(r.w, n, r)
				if n.Type == dom.ElementNode {
					r.tryUpgrade(n)
				}
			}
		}
	})
	return nil
}

func (r *registry) tryUpgrade(e *dom.Node) {
	if r == nil || e.Document() != r.w.doc.n {
		return
	}
	if nodeRegistry(r.w, e) != r {
		return
	}
	is := getAttr(e, "is")
	if b, ok := e.Wrapper.(based); ok && b.base().ce != nil {
		c := b.base().ce
		if c.def != nil || c.failed {
			return
		}
		if c.is != "" {
			is = c.is
		}
	}
	if !strings.Contains(e.Data, "-") && is == "" {
		return
	}
	d := r.lookup(e, is)
	if d == nil {
		return
	}
	n := r.w.obj(e).(based).base()
	if n.ce == nil {
		n.ce = &elementState{is: is}
	}
	if len(n.ce.queue) > 0 {
		return
	}
	r.w.react(n, func() error { r.w.upgrade(n, d); return nil })
}

func nodeRegistry(w *Window, n *dom.Node) *registry {
	if n == nil {
		return nil
	}
	if n.CustomRegistry != nil {
		if n.CustomRegistry == dom.NullRegistry || n.CustomRegistry == dom.KeepNullRegistry {
			return nil
		}
		r, _ := n.CustomRegistry.(*registry)
		return r
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.CustomRegistry == nil {
			continue
		}
		if parent.CustomRegistry == dom.NullRegistry || parent.CustomRegistry == dom.KeepNullRegistry {
			return nil
		}
		r, _ := parent.CustomRegistry.(*registry)
		return r
	}
	d := n.Document()
	if d == nil {
		return nil
	}
	if d.CustomRegistry != nil {
		if d.CustomRegistry == dom.NullRegistry {
			return nil
		}
		r, _ := d.CustomRegistry.(*registry)
		return r
	}
	if d.Info != nil && d.Info.Hooks.RegistryDefault != nil {
		if value, ok := d.Info.Hooks.RegistryDefault(); ok {
			r, _ := value.(*registry)
			return r
		}
	}
	return nil
}

func setNodeRegistry(w *Window, n *dom.Node, r *registry) {
	if n == nil {
		return
	}
	// The window registry is the document default, so ordinary page elements
	// need no per-node registry state.
	if r != nil && n.Document() == w.doc.n && r == w.registry {
		n.CustomRegistry = nil
		return
	}
	if r == nil {
		n.CustomRegistry = dom.NullRegistry
	} else {
		n.CustomRegistry = r
	}
}

func registryOption(current *registry, option idl.Optional[api.CustomElementRegistry]) (*registry, bool, error) {
	if !option.Set {
		return current, false, nil
	}
	if option.Value == nil {
		return nil, true, nil
	}
	r, ok := option.Value.(*registry)
	if !ok || r == nil {
		return nil, true, idl.TypeErrorf("customElementRegistry is not a CustomElementRegistry")
	}
	return r, true, nil
}

// construct is the HTMLElement constructor that a custom element calls.
func (w *Window) construct(call *js.Call, class string) (any, error) {
	target := call.NewTarget()
	active := w.activeRegistry
	if active == nil {
		active = w.registry
	}
	ref, err := w.rt.NewRef(active, target)
	if err != nil {
		return nil, err
	}
	d := active.ctors[ref]
	if d == nil && active != w.registry {
		ref, err = w.rt.NewRef(w.registry, target)
		if err != nil {
			return nil, err
		}
		d = w.registry.ctors[ref]
	}
	if d == nil {
		return nil, idl.TypeErrorf("Illegal constructor")
	}
	want := "HTMLElement"
	if d.local != d.name {
		want = "HTML" + interfaces[d.local] + "Element"
	}
	if class != want {
		return nil, idl.TypeErrorf("Illegal constructor: %s elements are not of the class %s", d.local, class)
	}
	if len(d.stack) == 0 {
		e, err := w.doc.n.CreateElementNS(dom.HTML, d.local)
		if err != nil {
			return nil, ex(err)
		}
		n := w.obj(e).(based).base()
		n.ce = &elementState{def: d, constructing: true, custom: true}
		if d.local != d.name {
			n.ce.is = d.name
		}
		return w.obj(e), nil
	}
	n := d.stack[len(d.stack)-1]
	if n == nil {
		return nil, idl.TypeErrorf("the element was constructed already")
	}
	d.stack[len(d.stack)-1] = nil
	return n.n.Wrapper, nil
}

// elementInternals is the single object returned by attachInternals.
type elementInternals struct {
	node         *node
	ariaExplicit map[string][]*dom.Node
	ariaValues   map[string]string
	ariaPresent  map[string]bool
	states       *customStateSet
}

func (*elementInternals) IDLName() string { return "ElementInternals" }
func (i *elementInternals) TraceJS(t idl.Trace) {
	i.node.n.TraceTo(t)
	for _, refs := range i.ariaExplicit {
		for _, ref := range refs {
			keepAll(t, i.node.w.obj(ref))
		}
	}
	if i.states != nil {
		t.Keep(i.states)
	}
}
func (i *elementInternals) ShadowRoot() api.ShadowRoot {
	if i.node.n.Shadow == nil || !i.node.n.Shadow.InternalsAvailable {
		return nil
	}
	return as[api.ShadowRoot](i.node.n.Shadow)
}
func (i *elementInternals) States() api.CustomStateSet {
	if i.states == nil {
		i.states = newCustomStateSet(i.node.n)
	}
	return i.states
}

func (i *elementInternals) requireFormAssociated() error {
	if !customFormAssociated(i.node.n) {
		return notSupported("element is not form-associated")
	}
	return nil
}
func (i *elementInternals) Form() (api.HTMLFormElement, error) {
	if err := i.requireFormAssociated(); err != nil {
		return nil, err
	}
	if i.node.ce == nil {
		return nil, nil
	}
	return as[api.HTMLFormElement](i.node.ce.form), nil
}
func (i *elementInternals) Labels() (api.NodeList, error) {
	if err := i.requireFormAssociated(); err != nil {
		return nil, err
	}
	return i.node.Labels(), nil
}
func (i *elementInternals) WillValidate() (bool, error) {
	if err := i.requireFormAssociated(); err != nil {
		return false, err
	}
	return i.node.WillValidate(), nil
}
func (i *elementInternals) Validity() (api.ValidityState, error) {
	if err := i.requireFormAssociated(); err != nil {
		return nil, err
	}
	return i.node.Validity(), nil
}
func (i *elementInternals) ValidationMessage() (string, error) {
	if err := i.requireFormAssociated(); err != nil {
		return "", err
	}
	if !i.node.WillValidate() {
		return "", nil
	}
	return i.node.ce.validationMessage, nil
}
func (i *elementInternals) SetFormValue(value idl.Any, state idl.Optional[idl.Any]) error {
	if !customFormAssociated(i.node.n) {
		return notSupported("element is not form-associated")
	}
	if _, undefined := value.(idl.Undefined); undefined {
		value = nil
	}
	isFormData := false
	if value != nil {
		v, err := bind.ToAny(nil)(&bind.Ctx{Realm: i.node.w.rl}, value)
		if err != nil {
			return err
		}
		file, err := i.node.w.call("blob", "isFile", v)
		if err != nil {
			return err
		}
		formData, err := i.node.w.call("formdata", "is", v)
		if err != nil {
			return err
		}
		if v.Kind() != js.KindString && file != js.True && formData != js.True {
			return idl.TypeErrorf("value must be a string, File, FormData, or null")
		}
		isFormData = formData == js.True
	}
	var entries []formEntry
	if value != nil {
		if err := i.node.w.customFormEntries(&entries, "", value); err != nil {
			return err
		}
	}
	i.node.ce.formValue, i.node.ce.formValueSet = entries, value != nil
	i.node.ce.formValueFormData = isFormData
	i.node.ce.formState = value
	if state.Set {
		i.node.ce.formState = state.Value
		if state.Value != nil {
			if _, undefined := state.Value.(idl.Undefined); !undefined {
				stateJS, err := bind.ToAny(nil)(&bind.Ctx{Realm: i.node.w.rl}, state.Value)
				if err != nil {
					return err
				}
				isFormData, err := i.node.w.call("formdata", "is", stateJS)
				if err != nil {
					return err
				}
				if isFormData == js.True {
					var snapshot []formEntry
					if err := i.node.w.customFormEntries(&snapshot, "", state.Value); err != nil {
						return err
					}
					i.node.ce.formState = snapshot
				}
			}
		}
	}
	return nil
}
func (i *elementInternals) SetValidity(flags api.ValidityStateFlags, message string, anchor idl.Optional[api.HTMLElement]) error {
	if !customFormAssociated(i.node.n) {
		return notSupported("element is not form-associated")
	}
	var f flaws
	vals := []bool{flags.ValueMissing, flags.TypeMismatch, flags.PatternMismatch, flags.TooLong, flags.TooShort, flags.RangeUnderflow, flags.RangeOverflow, flags.StepMismatch, flags.BadInput, flags.CustomError}
	for k, set := range vals {
		if set {
			f |= 1 << k
		}
	}
	if f != 0 && message == "" {
		return idl.TypeErrorf("a validation message is required for invalid states")
	}
	if anchor.Set && anchor.Value != nil && !shadowIncludingContains(i.node.n, domNode(anchor.Value)) {
		return ex(dom.NotFoundError)
	}
	i.node.ce.validityFlags, i.node.ce.validationMessage = f, newlines(message)
	if f == 0 {
		i.node.ce.validationMessage = ""
	}
	i.node.ce.validityAnchor = nil
	if anchor.Set && anchor.Value != nil {
		i.node.ce.validityAnchor = domNode(anchor.Value)
	}
	i.node.n.Changed()
	return nil
}
func (i *elementInternals) CheckValidity() (bool, error) {
	if !customFormAssociated(i.node.n) {
		return false, notSupported("element is not form-associated")
	}
	return i.node.CheckValidity()
}
func (i *elementInternals) ReportValidity() (bool, error) {
	if !customFormAssociated(i.node.n) {
		return false, notSupported("element is not form-associated")
	}
	return i.node.ReportValidity()
}

func shadowIncludingContains(root, n *dom.Node) bool {
	for n != nil {
		if n == root {
			return true
		}
		if n.Parent != nil {
			n = n.Parent
		} else if n.Type == dom.ShadowRootNode {
			n = n.Host
		} else {
			n = nil
		}
	}
	return false
}

func (n *node) AttachInternals() (api.ElementInternals, error) {
	if n.ce == nil || n.ce.def == nil || n.ce.def.local != n.ce.def.name || n.ce.def.noInternals || (!n.ce.custom && !n.ce.constructing) {
		return nil, notSupported("element does not allow attachInternals")
	}
	if n.ce.internals != nil {
		return nil, notSupported("attachInternals() was already called")
	}
	n.ce.internals = &elementInternals{node: n}
	return n.ce.internals, nil
}

func (w *Window) updateCustomForm(n *dom.Node) {
	if !customFormAssociated(n) {
		return
	}
	x := w.obj(n).(based).base()
	if w.formAttrs == nil {
		w.formAttrs = make(map[*dom.Node]struct{})
	}
	if n.Connected() && n.HasAttributeNS("", "form") {
		w.formAttrs[n] = struct{}{}
	} else {
		delete(w.formAttrs, n)
	}
	f := formOwner(n)
	if x.ce.form != f {
		x.ce.form = f
		w.callback(x, "formAssociatedCallback", as[api.HTMLFormElement](f))
	}
	disabled := disabled(n)
	if !x.ce.disabledKnown {
		x.ce.formDisabled, x.ce.disabledKnown = disabled, true
		if disabled {
			w.callback(x, "formDisabledCallback", true)
		}
	} else if x.ce.formDisabled != disabled {
		x.ce.formDisabled, x.ce.disabledKnown = disabled, true
		w.callback(x, "formDisabledCallback", disabled)
	}
}

func (w *Window) refreshFormAttributeOwners() {
	nodes := make([]*dom.Node, 0, len(w.formAttrs))
	for n := range w.formAttrs {
		if n.Connected() {
			nodes = append(nodes, n)
		} else {
			delete(w.formAttrs, n)
		}
	}
	slices.SortFunc(nodes, func(a, b *dom.Node) int {
		if a == b {
			return 0
		}
		if a.CompareDocumentPosition(b)&dom.Following != 0 {
			return -1
		}
		return 1
	})
	for _, n := range nodes {
		w.updateCustomForm(n)
	}
}

// newElement finishes createElement: it runs the constructor of a custom
// element from the registry.
func (w *Window) newElement(e *dom.Node, options any, registry *registry) (api.Element, error) {
	is, _ := isOption(options)
	if e.Is(atom.Script) {
		w.obj(e).(*node).forceAsync = true
	}
	if is == "" && (e.NamespaceURI != dom.HTML || !strings.Contains(e.Data, "-")) {
		return as[api.Element](e), nil
	}
	var d *definition
	if registry != nil {
		d = registry.lookup(e, is)
	}
	if is != "" {
		w.obj(e).(based).base().ce = &elementState{is: is}
	}
	if d == nil || e.Document() != w.doc.n {
		return as[api.Element](e), nil
	}
	if d.local != d.name {
		obj := w.obj(e).(based).base()
		setNodeRegistry(w, e, registry)
		w.upgrade(obj, d)
		return as[api.Element](e), nil
	}
	n, err := w.constructElement(d)
	if err == nil {
		switch v := n.n; {
		case v.Data != d.local || v.NamespaceURI != dom.HTML:
			err = notSupported("an element with another name")
		case len(v.Attributes) > 0 || v.FirstChild != nil || v.Parent != nil:
			err = notSupported("a constructor that adds attributes, children or a parent")
		case v.OwnerDocument != e.OwnerDocument:
			err = notSupported("an element of another document")
		}
	}
	if err != nil {
		w.report(bind.Throwable(err))
		w.obj(e).(based).base().ce = &elementState{failed: true, unknown: true}
		return as[api.Element](e), nil
	}
	n.n.Prefix = e.Prefix
	setNodeRegistry(w, n.n, registry)
	return n.n.Wrapper.(api.Element), nil
}

func (w *Window) constructElement(d *definition) (n *node, err error) {
	previousRegistry := w.activeRegistry
	w.activeRegistry = d.registry
	defer func() { w.activeRegistry = previousRegistry }()
	err = w.rt.Scope(func() error {
		ctor, _ := d.ref.Value()
		v, err := w.rl.Construct(ctor)
		if err != nil {
			return err
		}
		o, _ := w.rt.Unwrap(v)
		b, ok := o.(based)
		if !ok || b.base().n.Type != dom.ElementNode {
			return idl.TypeErrorf("the constructor did not give an element")
		}
		n = b.base()
		return nil
	})
	if cerr := w.rt.Checkpoint(); err == nil {
		err = cerr
	}
	return n, err
}

// tryUpgrade queues the upgrade of an element that has a definition by now.
func (w *Window) tryUpgrade(e *dom.Node) {
	if r := nodeRegistry(w, e); r != nil {
		r.tryUpgrade(e)
	}
}

// upgrade runs the constructor on an element that exists.
func (w *Window) upgrade(n *node, d *definition) {
	previousRegistry := w.activeRegistry
	w.activeRegistry = d.registry
	defer func() { w.activeRegistry = previousRegistry }()
	if n.ce == nil {
		n.ce = &elementState{}
	}
	if n.ce.def != nil || n.ce.failed {
		return
	}
	n.ce.def = d
	n.n.Changed() // it is defined now
	for _, a := range n.n.Attributes {
		w.attributeChanged(n, a.Key, a.Namespace, nil, &a.Val)
	}
	if n.n.Connected() {
		w.callback(n, "connectedCallback")
	}
	d.stack = append(d.stack, n)
	n.ce.constructing = true
	size := len(d.stack)
	err := w.rt.Scope(func() error {
		if d.noShadow && n.n.Shadow != nil {
			return notSupported("a shadow root for this element")
		}
		// The wrapper has to be there, as the constructor gives it.
		if _, err := binding.Classes.Wrap(w.rl, n.n.Wrapper.(idl.Object)); err != nil {
			return err
		}
		ctor, _ := d.ref.Value()
		v, err := w.rl.Construct(ctor)
		if err != nil {
			return err
		}
		if o, _ := w.rt.Unwrap(v); o != n.n.Wrapper {
			return idl.TypeErrorf("the constructor gave another object")
		}
		return nil
	})
	d.stack = d.stack[:size-1]
	n.ce.constructing = false
	if err != nil {
		n.ce.def, n.ce.failed, n.ce.queue = nil, true, nil
		if ctor, ok := d.ref.Value(); ok {
			if realm := w.rt.RealmOf(ctor); realm != nil {
				if target := w.page.all.windows[realm]; target != nil {
					target.report(bind.Throwable(err))
					return
				}
			}
		}
		w.report(bind.Throwable(err))
	} else {
		n.ce.custom = true
		w.updateCustomForm(n.n)
	}
}

// callback queues a callback of the definition with arguments.
func (w *Window) callback(n *node, name string, args ...any) {
	if n.ce == nil || n.ce.def == nil {
		return
	}
	ref := n.ce.def.calls[name]
	if ref == nil {
		return
	}
	w.react(n, func() error {
		if w.rt.Interrupted() {
			return js.ErrInterrupted
		}
		err := w.rt.Scope(func() error {
			f, _ := ref.Value()
			c := &bind.Ctx{Realm: w.rl}
			this, err := binding.Classes.Wrap(w.rl, n.n.Wrapper.(idl.Object))
			if err != nil {
				return err
			}
			var vs []js.Value
			for _, a := range args {
				if s, ok := a.(*string); ok {
					if a = nil; s != nil {
						a = *s
					}
				}
				v, err := bind.ToAny(binding.Classes)(c, a)
				if err != nil {
					return err
				}
				vs = append(vs, v)
			}
			_, err = w.rl.Call(f, this, vs...)
			return err
		})
		if cerr := w.rt.Checkpoint(); err == nil {
			err = cerr
		}
		return err
	})
}

func (w *Window) attributeChanged(n *node, name, ns string, old, value *string) {
	if n.ce != nil && n.ce.def != nil && n.ce.def.observed[name] {
		w.callback(n, "attributeChangedCallback", name, old, value, opt(ns))
	}
}

// reactions is the custom element reactions stack.
type reactions struct {
	w      *Window
	stack  *reactionStack
	backup []*node
}

type reactionStack struct{ stack [][]*node }

func (r *reactions) Push() { r.stack.stack = append(r.stack.stack, nil) }
func (r *reactions) Pop() {
	list := r.stack.stack[len(r.stack.stack)-1]
	r.stack.stack = r.stack.stack[:len(r.stack.stack)-1]
	r.run(list)
}

func (r *reactions) run(list []*node) {
	clearQueues := func() {
		for _, n := range list {
			n.ce.queue = nil
		}
	}
	for _, n := range list {
		for len(n.ce.queue) > 0 {
			f := n.ce.queue[0]
			n.ce.queue = n.ce.queue[1:]
			err := f()
			if errors.Is(err, js.ErrInterrupted) {
				clearQueues()
				return
			}
			r.w.report(err)
			if r.w.rt.Interrupted() {
				clearQueues()
				return
			}
		}
	}
}

// parserElement applies the dynamic markup insertion counter while the parser
// creates an element for which a custom-element definition already exists.
func (w *Window) parserElement(n *dom.Node, create func()) {
	target := w
	if n.Document() != nil && n.Document().Info != nil {
		if owner, ok := n.Document().Info.Host.(*Window); ok {
			target = owner
		}
	}
	r := nodeRegistry(target, n)
	if r == nil || r.lookup(n, getAttr(n, "is")) == nil {
		create()
		return
	}
	documents := []*document{w.doc}
	if target.doc != w.doc {
		documents = append(documents, target.doc)
	}
	for _, d := range documents {
		d.dynamicMarkupInsertionCounter++
	}
	defer func() {
		for _, d := range documents {
			d.dynamicMarkupInsertionCounter--
		}
	}()
	target.reactions.Push()
	defer target.reactions.Pop()
	create()
	target.tryUpgrade(n)
}

func (w *Window) react(n *node, f func() error) {
	n.ce.queue = append(n.ce.queue, f)
	r := &w.reactions
	if k := len(r.stack.stack); k > 0 {
		// The element may be in an outer queue too. The first one to run wins.
		if l := r.stack.stack[k-1]; len(l) == 0 || l[len(l)-1] != n {
			r.stack.stack[k-1] = append(l, n)
		}
		return
	}
	if r.backup = append(r.backup, n); len(r.backup) == 1 {
		w.rl.Microtask(func() error {
			list := r.backup
			r.backup = nil
			r.run(list)
			return nil
		})
	}
}
