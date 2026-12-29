package web

import (
	"errors"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// target is the EventTarget part of an object.
type target struct {
	w        *Window
	t        dom.Target // the node, or own
	own      dom.EventTarget
	handlers map[string]*handler
}

// targeter is implemented by all event targets, through target.
type targeter interface{ events() *target }

func (t *target) events() *target { return t }

// init is for targets that are not nodes.
func (t *target) init(w *Window, self any) {
	t.w, t.t, t.own.Host = w, &t.own, self
}

func (*target) IDLName() string { return "EventTarget" }

// JSRealm is the realm that the object belongs to.
func (t *target) JSRealm() *js.Realm {
	if t.w == nil {
		return nil
	}
	return t.w.rl
}

func (t *target) TraceJS(to idl.Trace) { t.own.TraceJS(to) }

// object is the wrapped object of a target.
func (w *Window) object(t dom.Target) api.EventTarget {
	switch t := t.(type) {
	case *dom.Node:
		return as[api.EventTarget](t)
	case *dom.EventTarget:
		o, _ := t.Host.(api.EventTarget)
		return o
	}
	return nil
}

func domTarget(t api.EventTarget) dom.Target {
	if t == nil {
		return nil
	}
	return t.(targeter).events().t
}

// listener calls a callback. Two for the same callback are equal.
type listener struct {
	w  *Window
	cb api.EventListener
}

func (l listener) HandleEvent(e *dom.Event) {
	l.w.during(e, func() {
		if err := l.cb.HandleEvent(l.w.object(e.CurrentTarget), e.Host.(api.Event)); err != nil {
			l.w.report(err)
		}
	})
}

// during sets window.event while a listener runs.
func (w *Window) during(e *dom.Event, f func()) {
	old := w.event
	w.event = nil
	if !e.InShadow {
		w.event, _ = e.Host.(api.Event)
	}
	f()
	w.event = old
}

func (t *target) AddEventListener(typ string, cb api.EventListener, options any) error {
	o := dom.ListenerOptions{}
	var signal *abortSignal
	switch v := options.(type) {
	case bool:
		o.Capture = v
	case api.AddEventListenerOptions:
		o.Capture, o.Once = v.Capture, v.Once
		o.Passive = v.Passive.Value || !v.Passive.Set && t.passive(typ)
		if v.Signal.Set {
			signal, _ = v.Signal.Value.(*abortSignal)
		}
	default:
		o.Passive = t.passive(typ)
	}
	if signal != nil && signal.aborted || cb == nil {
		return nil
	}
	if remove, added := t.t.Events(true).Listen(typ, listener{t.w, cb}, o); added && signal != nil {
		signal.add(remove)
	}
	return nil
}

// passive tells whether scrolling events do not wait for the listener.
func (t *target) passive(typ string) bool {
	switch typ {
	case "touchstart", "touchmove", "wheel", "mousewheel":
	default:
		return false
	}
	n, ok := t.t.(*dom.Node)
	if !ok {
		return t == &t.w.target
	}
	return n == t.w.doc.n || n.IsRoot() || n.Is(atom.Body) && n == t.w.doc.body()
}

func (t *target) RemoveEventListener(typ string, cb api.EventListener, options any) error {
	capture, _ := options.(bool)
	if v, ok := options.(api.EventListenerOptions); ok {
		capture = v.Capture
	}
	if l := t.t.Events(false); l != nil && cb != nil {
		l.Unlisten(typ, listener{t.w, cb}, capture)
	}
	return nil
}

func (t *target) DispatchEvent(e api.Event) (bool, error) {
	d := e.(eventer).ev()
	if d.Dispatching || !d.Init {
		return false, ex(dom.InvalidStateError)
	}
	d.Trusted, d.Host = false, e
	return t.w.dispatch(&d.Event, t.t, t.t)
}

// dispatch sends an event. Nested dispatches are bounded, since listeners can
// dispatch more and each takes several Go frames.
func (w *Window) dispatch(e *dom.Event, at, as dom.Target) (bool, error) {
	if w.depth >= maxEvents {
		return false, &idl.Error{Kind: idl.RangeError, Message: "too many events inside each other"}
	}
	w.depth++
	defer func() { w.depth-- }()
	if e.Trusted && activationTrigger(e) {
		w.notifyActivation()
	}
	ok, err := e.DispatchAs(at, as)
	if err == nil && w.rt.Interrupted() {
		err = js.ErrInterrupted
	}
	return ok, ex(err)
}

func activationTrigger(e *dom.Event) bool {
	switch e.Type {
	case "keydown":
		key, ok := e.Host.(interface{ Key() string })
		return ok && key.Key() != "Escape"
	case "mousedown", "touchend":
		return true
	case "pointerdown":
		pointer, ok := e.Host.(interface{ PointerType() string })
		return ok && pointer.PointerType() == "mouse"
	case "pointerup":
		pointer, ok := e.Host.(interface{ PointerType() string })
		return ok && pointer.PointerType() != "mouse"
	default:
		return false
	}
}

func (w *Window) notifyActivation() {
	now := w.loop.Now()
	mark := func(target *Window) {
		target.userActivationState.hasBeenActive = true
		target.userActivationState.activatedAt = now
	}
	activationAncestors(w, mark)
	activationSameOriginDescendants(w, frameWindows, mark)
}

func activationAncestors(w *Window, mark func(*Window)) {
	for w != nil {
		mark(w)
		if w.frame == nil {
			return
		}
		w = w.frame.parent
	}
}

func frameWindows(w *Window) []*Window {
	var windows []*Window
	for _, frame := range w.children() {
		if frame.win != nil {
			windows = append(windows, frame.win)
		}
	}
	return windows
}

func activationSameOriginDescendants(w *Window, children func(*Window) []*Window, mark func(*Window)) {
	origin := w.Origin()
	var visit func(*Window)
	visit = func(parent *Window) {
		for _, child := range children(parent) {
			if child.Origin() == origin {
				mark(child)
			}
			visit(child)
		}
	}
	visit(w)
}

// fire makes a trusted event and dispatches it. It returns false if it was
// canceled.
func (w *Window) fire(at dom.Target, name string, bubbles, cancelable bool) bool {
	e := &event{w: w}
	e.init(name, api.EventInit{Bubbles: bubbles, Cancelable: cancelable})
	return w.fireEvent(at, e)
}

func (w *Window) fireEvent(at dom.Target, e interface {
	api.Event
	eventer
}) bool {
	d := &e.ev().Event
	d.Trusted, d.Host = true, e
	ok, _ := w.dispatch(d, at, at)
	return ok
}

// report is "report an exception": the window gets an error event, and if that
// is not canceled the console a message.
func (w *Window) report(err error) {
	if err == nil {
		return
	}
	if errors.Is(err, js.ErrInterrupted) {
		if w.scope != nil {
			return
		}
		if !w.stopped {
			w.stopped = true
			w.host.Console("error", "a script was stopped because it took too long")
		}
		return
	}
	var x *js.Exception
	e := &errorEvent{event: event{w: w}}
	e.init("error", api.EventInit{Cancelable: true})
	e.message, e.value = "Uncaught "+strings.TrimPrefix(err.Error(), "uncaught "), idl.Any(nil)
	if w.scope != nil {
		e.filename = w.page.worker.address
	}
	if errors.As(err, &x) {
		file, line, col := position(x.Stack)
		if w.scope != nil && (file == opaqueWorkerScript || file == "" && x.Source == opaqueWorkerScript) {
			w.reportMuted()
			return
		}
		if file != "" {
			e.filename, e.lineno, e.colno = file, line, col
		}
		if w.scope != nil && x.Value.IsObject() {
			if m, err := w.rl.Get(x.Value, "message"); err == nil && m.Kind() == js.KindString {
				e.message, _ = w.rl.ToString(m)
			}
		}
		if v, err := bind.Any(&bind.Ctx{Realm: w.rl}, x.Value); err == nil {
			e.value = v
		}
	} else if v, verr := w.rl.NewError(err); verr == nil {
		if v, err := bind.Any(&bind.Ctx{Realm: w.rl}, v); err == nil {
			e.value = v
		}
	}
	w.reportEvent(e, Describe(err))
}

func (w *Window) reportEvent(e *errorEvent, text string) {
	if !w.reporting && w.rl != nil {
		w.reporting = true
		_, err := binding.Classes.Wrap(w.rl, e)
		if err == nil {
			err = bind.Adopt(w.rt, e, e.value)
		}
		handled := err == nil && !w.fireEvent(&w.own, e)
		w.reporting = false
		if handled {
			return
		}
	}
	if w.scope != nil {
		w.page.worker.fail(e.message, e.filename, e.lineno, e.colno)
		return
	}
	w.host.Console("error", "Uncaught "+text)
}

// muted reports an error of a script from elsewhere that the page may not see.
func (w *Window) reportMuted() {
	e := &errorEvent{event: event{w: w}}
	e.init("error", api.EventInit{Cancelable: true})
	e.message = "Script error."
	w.reportEvent(e, "Script error.")
}

// rejection reports a promise that was rejected without a handler.
func (w *Window) rejection(rl *js.Realm, r js.Rejection) {
	name := "unhandledrejection"
	if r.Handled {
		name = "rejectionhandled"
	}
	e := &promiseEvent{event: event{w: w}}
	e.init(name, api.EventInit{Cancelable: !r.Handled})
	c := &bind.Ctx{Realm: rl}
	var err error
	if e.promise, err = bind.Any(c, r.Promise); err == nil {
		e.reason, err = bind.Any(c, r.Reason)
	}
	if err == nil {
		_, err = binding.Classes.Wrap(rl, e)
	}
	if err == nil {
		err = bind.Adopt(w.rt, e, e.promise, e.reason)
	}
	if err == nil && !w.fireEvent(&w.own, e) || r.Handled {
		return
	}
	w.host.Console("error", "Uncaught (in promise) "+w.text(r.Reason))
}

// text converts a value for people. It may run a script.
func (w *Window) text(v js.Value) string {
	if v.Kind() == js.KindSymbol {
		return "Symbol()"
	}
	s, err := w.rl.ToString(v)
	if err != nil {
		return "a value"
	}
	if v.IsObject() {
		if stack, err := w.rl.Get(v, "stack"); err == nil && stack.Kind() == js.KindString {
			if t, err := w.rl.ToString(stack); err == nil && t != "" {
				s += "\n" + strings.TrimRight(t, "\n")
			}
		}
	}
	return js.USVString(s)
}

// handler is an event handler: a function, or the text of an attribute that
// has not been compiled yet.
type handler struct {
	t      *target
	name   string
	fn     *js.Ref
	source string
	raw    bool
	remove func()
}

// windowHandlers are those that body and frameset give to the window.
var windowHandlers = map[string]bool{}

func init() {
	for name := range strings.FieldsSeq("blur error focus load resize scroll afterprint beforeprint beforeunload hashchange languagechange message messageerror offline online pagehide pagereveal pageshow pageswap popstate rejectionhandled storage unhandledrejection unload") {
		windowHandlers[name] = true
	}
}

// handlerTarget finds where the handler belongs, or nil.
func (t *target) handlerTarget(name string) *target {
	n, ok := t.t.(*dom.Node)
	if !ok || !n.Is(atom.Body) && !n.Is(atom.Frameset) || !windowHandlers[name] {
		return t
	}
	if n.OwnerDocument != t.w.doc.n {
		return nil
	}
	return &t.w.target
}

func (t *target) EventHandler(c *bind.Ctx, name string) (js.Value, error) {
	if t = t.handlerTarget(name); t == nil {
		return js.Null, nil
	}
	h := t.handlers[name]
	if h == nil {
		return js.Null, nil
	}
	v, ok := h.value()
	if !ok {
		return js.Null, nil
	}
	return v, nil
}

func (t *target) SetEventHandler(c *bind.Ctx, name string, v js.Value) error {
	if t = t.handlerTarget(name); t == nil {
		return nil
	}
	if v == js.Null {
		t.clearHandler(name)
		return nil
	}
	owner := t.t.(any)
	if n, ok := owner.(*dom.Node); ok {
		owner = t.w.obj(n)
	} else {
		owner = t.own.Host
	}
	ref, err := t.w.rt.NewRef(owner, v)
	if err != nil {
		return err
	}
	h := t.makeHandler(name)
	h.fn, h.source, h.raw = ref, "", false
	return nil
}

func (t *target) clearHandler(name string) {
	if h := t.handlers[name]; h != nil {
		h.remove()
		delete(t.handlers, name)
	}
}

func (t *target) makeHandler(name string) *handler {
	h := t.handlers[name]
	if h == nil {
		h = &handler{t: t, name: name}
		if t.handlers == nil {
			t.handlers = map[string]*handler{}
		}
		t.handlers[name] = h
		h.remove, _ = t.t.Events(true).Listen(name, h, dom.ListenerOptions{Passive: t.passive(name)})
	}
	return h
}

// value returns the function, compiling it if needed.
func (h *handler) value() (js.Value, bool) {
	w := h.t.w
	if h.raw {
		h.raw = false
		v, err := w.compileHandler(h)
		if err != nil {
			w.report(err)
			h.t.clearHandler(h.name)
			return js.Null, false
		}
		owner := h.t.own.Host
		if n, ok := h.t.t.(*dom.Node); ok {
			owner = w.obj(n)
			if _, err := binding.Classes.Wrap(w.rl, owner.(idl.Object)); err != nil {
				return js.Null, false
			}
		}
		if h.fn, err = w.rt.NewRef(owner, v); err != nil {
			return js.Null, false
		}
	}
	if h.fn == nil {
		return js.Null, false
	}
	return h.fn.Value()
}

// compileHandler makes a function of an attribute. The element, its form and
// the document are in its scope, as with statements around it would do.
func (w *Window) compileHandler(h *handler) (js.Value, error) {
	args := "event"
	if h.t == &w.target && h.name == "error" {
		args = "event, source, lineno, colno, error"
	}
	source := "(function on" + h.name + "(" + args + ") {\n" + h.source + "\n})"
	file := w.doc.n.Info.URL
	n, ok := h.t.t.(*dom.Node)
	if !ok {
		return w.rl.Eval(file, source)
	}
	// Check the text on its own first, so that it cannot close the function.
	if _, err := w.rl.Eval(file, source); err != nil {
		return js.Value{}, err
	}
	scope := []any{w.obj(n.Document())}
	if f := formOwner(n); f != nil {
		scope = append(scope, w.obj(f))
	}
	scope = append(scope, w.obj(n))
	names, vs := []string{}, []js.Value{}
	with := ""
	for i, o := range scope {
		v, err := binding.Classes.Wrap(w.rl, o.(idl.Object))
		if err != nil {
			return js.Value{}, err
		}
		name := "scope$" + string(rune('0'+i))
		names, vs = append(names, name), append(vs, v)
		with += "with (" + name + ") "
	}
	f, err := w.rl.Eval(file, "(function("+strings.Join(names, ", ")+") { "+with+"return "+source+" })")
	if err != nil {
		return js.Value{}, err
	}
	return w.rl.Call(f, js.Undefined, vs...)
}

// HandleEvent is the event handler processing algorithm.
func (h *handler) HandleEvent(e *dom.Event) {
	w := h.t.w
	w.during(e, func() {
		err := w.rt.Scope(func() error { return h.call(e) })
		if cerr := w.rt.Checkpoint(); err == nil {
			err = cerr
		}
		w.report(err)
	})
}

func (h *handler) call(e *dom.Event) error {
	w := h.t.w
	fn, ok := h.value()
	if !ok || !w.rt.IsCallable(fn) {
		return nil
	}
	wrap := func(o idl.Object) (js.Value, error) { return binding.Classes.Wrap(w.rl, o) }
	this, err := wrap(w.object(e.CurrentTarget))
	if err != nil {
		return err
	}
	v, err := wrap(e.Host.(idl.Object))
	if err != nil {
		return err
	}
	args := []js.Value{v}
	x, isError := e.Host.(*errorEvent)
	isError = isError && h.t == &w.target && e.Type == "error"
	if isError {
		c := &bind.Ctx{Realm: w.rl}
		args = nil
		for _, a := range []idl.Any{x.message, x.filename, float64(x.lineno), float64(x.colno), x.value} {
			v, err := bind.ToAny(binding.Classes)(c, a)
			if err != nil {
				return err
			}
			args = append(args, v)
		}
	}
	r, err := w.rl.Call(fn, this, args...)
	if err != nil {
		return err
	}
	switch {
	case isError:
		if r == js.True {
			e.PreventDefault()
		}
	case e.Type == "beforeunload":
		if !r.IsNullish() {
			e.PreventDefault()
		}
	case r == js.False:
		e.PreventDefault()
	}
	return nil
}

// TraceJS reports nothing: the function belongs to the target.
func (h *handler) TraceJS(dom.Trace) {}

// attributeHandler follows a change of an attribute such as onclick.
func (w *Window) attributeHandler(n *dom.Node, name string, value *string) {
	if !handlerNames[name] || w.silent() && value != nil {
		return
	}
	t := w.obj(n).(targeter).events().handlerTarget(name)
	if t == nil {
		return
	}
	if value == nil {
		t.clearHandler(name)
		return
	}
	if !w.inlineAllowed("script-src-attr", n, *value) {
		return
	}
	h := t.makeHandler(name)
	h.fn, h.source, h.raw = nil, *value, true
}

// handlerNames are the events that have a handler attribute.
var handlerNames = func() map[string]bool {
	m := map[string]bool{}
	for _, class := range []string{"HTMLElement", "HTMLBodyElement", "SVGElement", "Element"} {
		for _, v := range binding.Classes[class].Members {
			if strings.HasPrefix(v.Name, "on") && v.Set != nil {
				m[v.Name[2:]] = true
			}
		}
	}
	return m
}()

// eventTargets is new EventTarget().
type eventTargets struct{ w *Window }

func (s eventTargets) New() (api.EventTarget, error) {
	t := &target{}
	t.init(s.w, t)
	return t, nil
}
