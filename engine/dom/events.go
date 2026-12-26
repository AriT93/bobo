package dom

import "slices"

func (n *Node) DispatchEvent(e *Event) (bool, error) {
	if e == nil || e.dispatching {
		return false, InvalidStateError
	}
	e.dispatching = true
	defer func() {
		e.path = nil
		e.CurrentTarget = nil
		e.Phase = None
		e.stop = false
		e.immediate = false
		e.passive = false
		e.dispatching = false
		if e.Target != nil && e.Target.Root().Type == ShadowRootNode {
			e.Target = nil
		}
	}()
	target := n
	for v := n; v != nil; v = v.Parent {
		e.path = append(e.path, eventTarget{v, target})
		if v.Type == ShadowRootNode {
			if !e.Composed {
				break
			}
			target = v.Host
			v = target
			if v == nil {
				break
			}
			e.path = append(e.path, eventTarget{v, target})
		}
	}
	for i := len(e.path) - 1; i >= 0; i-- {
		e.invoke(e.path[i], true)
	}
	for _, v := range e.path {
		if e.Bubbles || v.node == v.target {
			e.invoke(v, false)
		}
	}
	return !e.canceled, nil
}
func (e *Event) invoke(entry eventTarget, capture bool) {
	e.Target = entry.target
	if e.stop {
		return
	}
	n := entry.node
	e.CurrentTarget = n
	e.Phase = Bubbling
	if capture {
		e.Phase = Capturing
	}
	if n == e.Target {
		e.Phase = AtTarget
	}
	for _, l := range slices.Clone(n.listeners) {
		if l.removed || l.event != e.Type || l.options.Capture != capture {
			continue
		}
		if l.options.Once {
			n.removeListener(l)
		}
		e.passive = l.options.Passive
		l.callback.HandleEvent(e)
		e.passive = false
		if e.immediate {
			break
		}
	}
}
