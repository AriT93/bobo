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
	root, target := n.Root(), n
	for v := n; v != nil; {
		e.path = append(e.path, eventTarget{v, target})
		next := v.assignedSlot()
		if next == nil {
			next = v.Parent
		}
		if v.Type == ShadowRootNode {
			// An event that is not composed stops at the root of its target's tree.
			if !e.Composed && v == root {
				break
			}
			next = v.Host
			// Outside a shadow tree, its host stands for what was in it.
			if target.Root() == v {
				target = next
			}
		}
		v = next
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
