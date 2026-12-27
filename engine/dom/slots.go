package dom

import (
	"slices"

	"golang.org/x/net/html/atom"
)

// slotting is what a shadow root and a slot know for the assignment of nodes to
// slots. The index keeps the insertion of many nodes linear.
type slotting struct {
	// Of a shadow root: the first slot of each name, in tree order, and what it
	// was before the changes that are not told yet.
	first, before map[string]*Node
	// signaled is set on a slot that is told about already.
	signaled bool
}

func (n *Node) slotState() *slotting {
	if n.slots == nil {
		n.slots = &slotting{}
	}
	return n.slots
}

func (n *Node) isSlot() bool {
	return n.Type == ElementNode && n.NamespaceURI == HTML && n.DataAtom == atom.Slot
}

// slottable tells whether a child of a host can show in a slot.
func (n *Node) slottable() bool {
	return n.Type == ElementNode || n.Type == TextNode || n.Type == CDATASectionNode
}

func (n *Node) slotName(attribute string) string {
	v, _ := n.GetAttributeNS("", attribute)
	return v
}

// slotIndex is the first slot of each name below a shadow root.
func (n *Node) slotIndex() map[string]*Node {
	s := n.slotState()
	if s.first == nil {
		s.first = map[string]*Node{}
		for c := n.FirstChild; c != nil; c = c.Next(n) {
			if c.isSlot() {
				if name := c.slotName("name"); s.first[name] == nil {
					s.first[name] = c
				}
			}
		}
	}
	return s.first
}

// assignedSlot returns the slot that shows an element or text child of a
// shadow host.
func (n *Node) assignedSlot() *Node {
	if !n.slottable() || n.Parent == nil || n.Parent.Shadow == nil {
		return nil
	}
	root := n.Parent.Shadow
	if root.ManualSlots {
		if s := n.Slotted.Value(); s != nil && s.Root() == root {
			return s
		}
		return nil
	}
	return root.slotIndex()[n.slotName("slot")]
}

// assigns tells whether a slot shows children of the host.
func (n *Node) assigns() bool {
	root := n.Root()
	if root.Type != ShadowRootNode || root.Host == nil {
		return false
	}
	for c := root.Host.FirstChild; c != nil; c = c.NextSibling {
		if c.assignedSlot() == n {
			return true
		}
	}
	return false
}

// The hooks of slot changes. The host is told once, and takes the slots later.

func (n *Node) slotInfo() *Info {
	if d := n.Document(); d != nil && d.Info != nil && d.Info.Hooks.SlotsChanged != nil {
		return d.Info
	}
	return nil
}

func (i *Info) pendingSlots() bool { return len(i.signals)+len(i.changed) > 0 }

func signal(slot *Node) {
	if slot == nil || slot.slots != nil && slot.slots.signaled {
		return
	}
	if i := slot.slotInfo(); i != nil {
		slot.slotState().signaled = true
		first := !i.pendingSlots()
		i.signals = append(i.signals, slot)
		if first {
			i.Hooks.SlotsChanged()
		}
	}
}

// slotsChanging is called before the slots below a shadow root change. What
// they showed is compared with what they show when the host takes the slots.
func (n *Node) slotsChanging() {
	s := n.slotState()
	if i := n.slotInfo(); i != nil && s.before == nil && !n.ManualSlots {
		s.before = n.slotIndex()
		first := !i.pendingSlots()
		i.changed = append(i.changed, n)
		if first {
			i.Hooks.SlotsChanged()
		}
	}
	s.first = nil
}

func hasSlot(n *Node) bool {
	for c := n; c != nil; c = c.Next(n) {
		if c.isSlot() {
			return true
		}
	}
	return false
}

// slotsBefore is called before nodes go into n or one is taken out of it.
func (n *Node) slotsBefore(nodes []*Node, removal bool) {
	if removal && n.Shadow != nil {
		for _, c := range nodes {
			signal(c.assignedSlot())
		}
	}
	root := n.Root()
	if root.Type != ShadowRootNode {
		return
	}
	// The fallback of a slot that shows nothing else is what it shows.
	if n.isSlot() && n.slotInfo() != nil && !(n.slots != nil && n.slots.signaled) && !n.assigns() {
		signal(n)
	}
	for _, c := range nodes {
		if !hasSlot(c) {
			continue
		}
		if removal && root.ManualSlots {
			for s := c; s != nil; s = s.Next(c) {
				if s.isSlot() && s.assigns() {
					signal(s)
				}
			}
		}
		root.slotsChanging()
		return
	}
}

// slotsAfter is called after nodes went into n.
func (n *Node) slotsAfter(nodes []*Node) {
	if root := n.Root(); root.Type == ShadowRootNode && slices.ContainsFunc(nodes, hasSlot) {
		if root.slots != nil {
			root.slots.first = nil
		}
		if root.ManualSlots && n.slotInfo() != nil {
			for _, c := range nodes {
				for s := c; s != nil; s = s.Next(c) {
					if s.isSlot() && s.assigns() {
						signal(s)
					}
				}
			}
		}
	}
	if n.Shadow != nil {
		for _, c := range nodes {
			signal(c.assignedSlot())
		}
	}
}

// slotAttribute is called before the attribute of a name changes to value, or
// goes when value is nil. It returns what to call after that.
func (n *Node) slotAttribute(name string, value *string) func() {
	old, has := n.GetAttributeNS("", name)
	if value != nil && old == *value && has || value == nil && !has {
		return nil
	}
	switch {
	case name == "slot" && n.Parent != nil && n.Parent.Shadow != nil:
		signal(n.assignedSlot())
		return func() { signal(n.assignedSlot()) }
	case name == "name" && n.isSlot():
		if root := n.Root(); root.Type == ShadowRootNode {
			root.slotsChanging()
			return func() {
				if root.slots != nil {
					root.slots.first = nil
				}
			}
		}
	}
	return nil
}

// TakeSlotChanges returns the slots of a document that show other nodes than
// before, for their slotchange events.
func (n *Node) TakeSlotChanges() []*Node {
	d := n.Document()
	if d == nil || d.Info == nil {
		return nil
	}
	i := d.Info
	for _, root := range i.changed {
		s := root.slots
		if s == nil || s.before == nil {
			continue
		}
		before, now := s.before, root.slotIndex()
		s.before = nil
		var changed []string
		for name := range before {
			if now[name] != before[name] {
				changed = append(changed, name)
			}
		}
		for name := range now {
			if before[name] == nil {
				changed = append(changed, name)
			}
		}
		if len(changed) == 0 {
			continue
		}
		used := map[string]bool{} // by the children of the host
		for c := root.Host.FirstChild; c != nil; c = c.NextSibling {
			if c.slottable() {
				used[c.slotName("slot")] = true
			}
		}
		slices.Sort(changed)
		for _, name := range changed {
			if used[name] {
				signal(now[name])
				signal(before[name])
			}
		}
	}
	out := i.signals
	i.signals, i.changed = nil, nil
	for _, s := range out {
		s.slots.signaled = false
	}
	return out
}
