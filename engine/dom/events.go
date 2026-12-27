package dom

import (
	"reflect"
	"slices"
)

// Target is a node or an EventTarget of its own, such as a window.
type Target interface {
	// Events returns the listeners, and makes the list if asked to.
	Events(create bool) *EventTarget
}

// EventTarget holds the listeners of a target.
type EventTarget struct {
	Host      any // the object of the binding, if this is not a node's
	listeners []*listener
}

// Events implements Target.
func (t *EventTarget) Events(bool) *EventTarget { return t }

// Events implements Target.
func (n *Node) Events(create bool) *EventTarget {
	if n.events == nil && create {
		n.events = &EventTarget{}
	}
	return n.events
}

// EventPhase is Event.eventPhase.
type EventPhase uint8

// The phases.
const (
	None EventPhase = iota
	Capturing
	AtTarget
	Bubbling
)

// Event is the state of an event. The host adds what the interfaces have more.
type Event struct {
	Type                                  string
	Bubbles, Cancelable, Composed         bool
	Trusted, Click                        bool // Click: a MouseEvent of the type click
	Target, CurrentTarget, Related        Target
	Phase                                 EventPhase
	Host                                  any  // the object of the binding
	InShadow                              bool // the listener that runs is in a shadow tree
	Stop, Canceled                        bool
	immediate, passive, Dispatching, Init bool
	path                                  []pathEntry
}

type pathEntry struct {
	at, target, related Target
	closed              bool // a slot in a closed tree
}

// StopImmediatePropagation, PreventDefault and the like are the methods of the
// interface.
func (e *Event) StopImmediatePropagation() { e.Stop, e.immediate = true, true }

func (e *Event) PreventDefault() {
	if e.Cancelable && !e.passive {
		e.Canceled = true
	}
}

// Reset is what initEvent does to the flags.
func (e *Event) Reset() {
	e.Stop, e.immediate, e.Canceled, e.Trusted, e.Target, e.Init = false, false, false, false, nil, true
}

// Activation is what a click on an element does.
type Activation interface {
	Before(*Event)   // legacy-pre-activation
	Activate(*Event) // unless canceled
	Canceled(*Event)
}

func node(t Target) *Node { n, _ := t.(*Node); return n }

func closedRoot(n *Node) bool {
	r := n.Root()
	return r.Type == ShadowRootNode && r.ShadowMode == "closed"
}

// Retarget returns what stands for a in the tree of b: the host of the shadow
// tree of a, unless b is in it too.
func Retarget(a, b *Node) *Node {
	if a == nil {
		return nil
	}
	return node(retarget(a, b))
}

// retarget implements the algorithm of that name.
func retarget(a Target, b Target) Target {
	for {
		n := node(a)
		if n == nil {
			return a
		}
		root := n.Root()
		if root.Type != ShadowRootNode {
			return a
		}
		if o := node(b); o != nil && root.includes(o) {
			return a
		}
		a = root.Host
	}
}

// includes tells whether n is a shadow-including inclusive ancestor of o.
func (n *Node) includes(o *Node) bool {
	for o != nil {
		if n == o {
			return true
		}
		if o.Parent != nil {
			o = o.Parent
		} else if o.Type == ShadowRootNode {
			o = o.Host
		} else {
			return false
		}
	}
	return false
}

// eventParent is the get-the-parent algorithm.
func (e *Event) eventParent(t Target, first *Node) Target {
	n := node(t)
	if n == nil {
		return nil
	}
	if s := n.assignedSlot(); s != nil {
		return s
	}
	switch {
	case n.Parent != nil:
		return n.Parent
	case n.Type == ShadowRootNode:
		if e.Composed || first == nil || first.Root() != n {
			return n.Host
		}
	case n.Type == DocumentNode && n.Info != nil && e.Type != "load":
		return n.Info.View
	}
	return nil
}

// Dispatch sends the event to a target and what is above it. It returns false
// if a listener canceled it.
func (e *Event) Dispatch(target Target) (bool, error) { return e.DispatchAs(target, target) }

// DispatchAs is Dispatch with another object as event.target, for load at the
// window.
func (e *Event) DispatchAs(target, override Target) (bool, error) {
	if e.Dispatching {
		return false, InvalidStateError
	}
	e.Dispatching = true
	var active Activation
	activation := func(t Target) {
		if n := node(t); e.Click && active == nil && n != nil && n.Type == ElementNode {
			if f := n.hooks().Activation; f != nil {
				active = f(n)
			}
		}
	}
	origin, start := target, node(target)
	related := retarget(e.Related, target)
	clear := false
	if e.Related == nil || target != related || target == e.Related {
		e.path = append(e.path[:0], pathEntry{target, override, related, false})
		activation(target)
		slottable := start != nil && start.assignedSlot() != nil
		closed := false
		for parent := e.eventParent(target, start); parent != nil; closed = false {
			p := node(parent)
			if slottable {
				slottable = false
				closed = closedRoot(p)
			}
			slottable = p != nil && p.assignedSlot() != nil
			related = retarget(e.Related, parent)
			tn := node(target)
			switch {
			case p == nil || tn != nil && tn.Root().includes(p):
				if e.Bubbles {
					activation(parent)
				}
				e.path = append(e.path, pathEntry{parent, nil, related, closed})
			case related != nil && parent == related:
				parent = nil
			default:
				target = parent
				activation(parent)
				e.path = append(e.path, pathEntry{parent, target, related, closed})
			}
			if parent != nil {
				parent = e.eventParent(parent, start)
			}
		}
		for i := len(e.path) - 1; i >= 0; i-- {
			if v := e.path[i]; v.target != nil {
				in := func(t Target) bool { n := node(t); return n != nil && n.Root().Type == ShadowRootNode }
				clear = in(v.target) || in(v.related)
				break
			}
		}
		if active != nil {
			active.Before(e)
		}
		for i := len(e.path) - 1; i >= 0; i-- {
			e.Phase = Capturing
			if e.path[i].target != nil {
				e.Phase = AtTarget
			}
			e.invoke(i, true)
		}
		for i, v := range e.path {
			if e.Phase = AtTarget; v.target == nil {
				if !e.Bubbles {
					continue
				}
				e.Phase = Bubbling
			}
			e.invoke(i, false)
		}
	} else {
		e.Target = origin
	}
	e.Phase, e.CurrentTarget, e.path = None, nil, nil
	e.Dispatching, e.Stop, e.immediate = false, false, false
	if clear {
		e.Target, e.Related = nil, nil
	}
	if active != nil {
		if e.Canceled {
			active.Canceled(e)
		} else {
			active.Activate(e)
		}
	}
	return !e.Canceled, nil
}

var legacyTypes = map[string]string{
	"animationend": "webkitAnimationEnd", "animationiteration": "webkitAnimationIteration",
	"animationstart": "webkitAnimationStart", "transitionend": "webkitTransitionEnd",
}

func (e *Event) invoke(i int, capture bool) {
	entry := e.path[i]
	for j := i; j >= 0; j-- {
		if t := e.path[j].target; t != nil {
			e.Target = t
			break
		}
	}
	e.Related = entry.related
	if e.Stop {
		return
	}
	e.CurrentTarget = entry.at
	t := entry.at.Events(false)
	if t == nil || len(t.listeners) == 0 {
		return
	}
	n := node(entry.at)
	e.InShadow = n != nil && n.Root().Type == ShadowRootNode
	list := slices.Clone(t.listeners)
	if found := e.run(t, list, capture); !found && e.Trusted {
		if name := legacyTypes[e.Type]; name != "" {
			old := e.Type
			e.Type = name
			e.run(t, list, capture)
			e.Type = old
		}
	}
}

func (e *Event) run(t *EventTarget, list []*listener, capture bool) (found bool) {
	for _, l := range list {
		if l.removed || l.event != e.Type {
			continue
		}
		found = true
		if l.options.Capture != capture {
			continue
		}
		if l.options.Once {
			t.remove(l)
		}
		e.passive = l.options.Passive
		l.callback.HandleEvent(e)
		e.passive = false
		if e.immediate {
			break
		}
	}
	return found
}

// ComposedPath returns the targets the event visits, without those in closed
// shadow trees that the current target is outside of.
func (e *Event) ComposedPath() []Target {
	at := -1
	for i, v := range e.path {
		if v.at == e.CurrentTarget {
			at = i
		}
	}
	if at < 0 {
		return nil
	}
	closedAt := func(v pathEntry) bool {
		n := node(v.at)
		return n != nil && n.Type == ShadowRootNode && n.ShadowMode == "closed"
	}
	hidden := 0
	for i := len(e.path) - 1; i >= at; i-- {
		if closedAt(e.path[i]) {
			hidden++
		}
		if i == at {
			break
		}
		if e.path[i].closed {
			hidden--
		}
	}
	out := []Target{e.path[at].at}
	level, limit := hidden, hidden
	for i := at - 1; i >= 0; i-- {
		if closedAt(e.path[i]) {
			level++
		}
		if level <= limit {
			out = append(out, e.path[i].at)
		}
		if e.path[i].closed {
			if level--; level < limit {
				limit = level
			}
		}
	}
	slices.Reverse(out)
	level, limit = hidden, hidden
	for i := at + 1; i < len(e.path); i++ {
		if e.path[i].closed {
			level++
		}
		if level <= limit {
			out = append(out, e.path[i].at)
		}
		if closedAt(e.path[i]) {
			if level--; level < limit {
				limit = level
			}
		}
	}
	return out
}

// EventListener is a callback. Two that are equal count as one.
type EventListener interface{ HandleEvent(*Event) }

// ListenerOptions are those of addEventListener.
type ListenerOptions struct{ Capture, Once, Passive bool }
type listener struct {
	event    string
	callback EventListener
	options  ListenerOptions
	removed  bool
}

func (l *listener) matches(event string, callback EventListener, capture bool) bool {
	return l.event == event && l.options.Capture == capture && reflect.ValueOf(callback).Comparable() && l.callback == callback
}

// Listen adds a listener and returns a function that removes it. If there was
// an equal one, added is false.
func (t *EventTarget) Listen(event string, callback EventListener, opt ListenerOptions) (remove func(), added bool) {
	for _, l := range t.listeners {
		if l.matches(event, callback, opt.Capture) {
			return func() { t.remove(l) }, false
		}
	}
	l := &listener{event: event, callback: callback, options: opt}
	t.listeners = append(t.listeners, l)
	return func() { t.remove(l) }, true
}

func (t *EventTarget) remove(l *listener) {
	l.removed = true
	t.listeners = slices.DeleteFunc(t.listeners, func(v *listener) bool { return v == l })
}

// Unlisten removes a listener.
func (t *EventTarget) Unlisten(event string, callback EventListener, capture bool) {
	for _, l := range t.listeners {
		if l.matches(event, callback, capture) {
			t.remove(l)
			return
		}
	}
}

// Clear removes all listeners.
func (t *EventTarget) Clear() {
	for _, l := range t.listeners {
		l.removed = true
	}
	t.listeners = nil
}

// Has tells whether something listens for the event.
func (t *EventTarget) Has(event string) bool {
	return slices.ContainsFunc(t.listeners, func(l *listener) bool { return l.event == event })
}

func (t *EventTarget) trace(to Trace) {
	for _, l := range t.listeners {
		to.Keep(l.callback)
		if tracer, ok := l.callback.(interface{ TraceJS(Trace) }); ok {
			tracer.TraceJS(to)
		}
	}
}

// TraceJS reports what the listeners need.
func (t *EventTarget) TraceJS(to Trace) { t.trace(to) }
