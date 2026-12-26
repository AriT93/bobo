package dom

import (
	"reflect"
	"slices"
)

type EventPhase uint8

const (
	None EventPhase = iota
	Capturing
	AtTarget
	Bubbling
)

type Event struct {
	Type                                            string
	Bubbles, Cancelable, Composed                   bool
	Target, CurrentTarget                           *Node
	Phase                                           EventPhase
	canceled, stop, immediate, passive, dispatching bool
	path                                            []eventTarget
}
type eventTarget struct{ node, target *Node }

func (e *Event) StopPropagation()          { e.stop = true }
func (e *Event) StopImmediatePropagation() { e.stop = true; e.immediate = true }
func (e *Event) PreventDefault() {
	if e.Cancelable && !e.passive {
		e.canceled = true
	}
}
func (e *Event) DefaultPrevented() bool { return e.canceled }
func (e *Event) ComposedPath() []*Node {
	var path []*Node
	for _, entry := range e.path {
		visible := true
		for v := entry.node; v != nil; v = v.Root().Host {
			root := v.Root()
			if root.ShadowMode == "closed" && !root.Contains(e.CurrentTarget) {
				visible = false
				for c := e.CurrentTarget; c != nil; c = c.Root().Host {
					if root.Contains(c) {
						visible = true
						break
					}
				}
				if !visible {
					break
				}
			}
		}
		if visible {
			path = append(path, entry.node)
		}
	}
	return path
}

type EventListener interface{ HandleEvent(*Event) }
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
func (n *Node) AddEventListener(event string, callback EventListener, opt ListenerOptions) func() {
	if callback == nil {
		return func() {}
	}
	for _, l := range n.listeners {
		if l.matches(event, callback, opt.Capture) {
			return func() { n.removeListener(l) }
		}
	}
	l := &listener{event: event, callback: callback, options: opt}
	n.listeners = append(n.listeners, l)
	return func() { n.removeListener(l) }
}
func (n *Node) removeListener(l *listener) {
	l.removed = true
	n.listeners = slices.DeleteFunc(n.listeners, func(v *listener) bool { return v == l })
}
func (n *Node) RemoveEventListener(event string, callback EventListener, capture bool) {
	for _, l := range n.listeners {
		if l.matches(event, callback, capture) {
			n.removeListener(l)
			return
		}
	}
}
