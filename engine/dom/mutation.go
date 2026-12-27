package dom

import (
	"slices"
	"weak"
)

type MutationType string

const (
	ChildList     MutationType = "childList"
	Attributes    MutationType = "attributes"
	CharacterData MutationType = "characterData"
)

type MutationRecord struct {
	Type                                 MutationType
	Target, PreviousSibling, NextSibling *Node
	Added, Removed                       []*Node
	Name, Namespace                      string
	OldValue                             *string
}
type ObserveOptions struct {
	ChildList, Attributes, CharacterData, Subtree bool
	AttributeOldValue, CharacterDataOldValue      bool
	AttributeFilter                               []string
}
type registration struct {
	observer *MutationObserver
	options  ObserveOptions
	source   *Node
}

// MutationObserver collects records until the host takes or delivers them.
type MutationObserver struct {
	Callback func([]MutationRecord)
	// Pending is called when there is something for Deliver to do. It must not
	// change the tree.
	Pending   func()
	nodes     []weak.Pointer[Node]
	records   []MutationRecord
	transient []*Node
	pending   bool
}

func (o *MutationObserver) wake() {
	if !o.pending && o.Pending != nil {
		o.pending = true
		o.Pending()
	}
}

func (o *MutationObserver) Observe(n *Node, opt ObserveOptions) error {
	if opt.AttributeOldValue || opt.AttributeFilter != nil {
		opt.Attributes = true
	}
	if opt.CharacterDataOldValue {
		opt.CharacterData = true
	}
	if !opt.ChildList && !opt.Attributes && !opt.CharacterData {
		return InvalidStateError
	}
	opt.AttributeFilter = slices.Clone(opt.AttributeFilter)
	for i, r := range n.observers {
		if r.observer == o && r.source == nil {
			o.clearTransient(n)
			n.observers[i].options = opt
			return nil
		}
	}
	if d := n.Document(); d != nil {
		d.hasObservers = true
	}
	o.nodes = addWeak(o.nodes, n)
	n.observers = append(n.observers, registration{observer: o, options: opt})
	return nil
}
func (o *MutationObserver) clearTransient(source *Node) {
	o.transient = slices.DeleteFunc(o.transient, func(n *Node) bool {
		n.observers = slices.DeleteFunc(n.observers, func(r registration) bool {
			return r.observer == o && r.source != nil && (source == nil || source == r.source)
		})
		return !slices.ContainsFunc(n.observers, func(r registration) bool { return r.observer == o && r.source != nil })
	})
}
func (o *MutationObserver) Disconnect() {
	o.clearTransient(nil)
	for _, p := range o.nodes {
		if n := p.Value(); n != nil {
			n.observers = slices.DeleteFunc(n.observers, func(r registration) bool { return r.observer == o })
		}
	}
	o.nodes = nil
	o.records = nil
}
func (o *MutationObserver) TakeRecords() []MutationRecord { r := o.records; o.records = nil; return r }
func (o *MutationObserver) Deliver() {
	o.pending = false
	r := o.TakeRecords()
	o.clearTransient(nil)
	if len(r) > 0 && o.Callback != nil {
		o.Callback(r)
	}
}
func (n *Node) queue(record MutationRecord) {
	if d := n.Document(); d != nil && !d.hasObservers {
		return
	}
	record.Target = n
	var interested map[*MutationObserver]bool // and whether it wants old values
	var order []*MutationObserver
	for v := n; v != nil; v = v.Parent {
		for _, r := range v.observers {
			opt := r.options
			if n != v && !opt.Subtree {
				continue
			}
			var old bool
			switch record.Type {
			case ChildList:
				if !opt.ChildList {
					continue
				}
			case Attributes:
				if !opt.Attributes || opt.AttributeFilter != nil && (record.Namespace != "" || !slices.Contains(opt.AttributeFilter, record.Name)) {
					continue
				}
				old = opt.AttributeOldValue
			case CharacterData:
				if !opt.CharacterData {
					continue
				}
				old = opt.CharacterDataOldValue
			}
			if interested == nil {
				interested = make(map[*MutationObserver]bool)
			}
			wanted, ok := interested[r.observer]
			if !ok {
				order = append(order, r.observer)
			}
			interested[r.observer] = old || wanted
		}
	}
	for _, o := range order {
		rec := record
		if !interested[o] {
			rec.OldValue = nil
		}
		rec.Added = slices.Clone(record.Added)
		rec.Removed = slices.Clone(record.Removed)
		o.records = append(o.records, rec)
		o.wake()
	}
}
func (n *Node) observeRemoval(c *Node) {
	for v := n; v != nil; v = v.Parent {
		for _, r := range v.observers {
			if !r.options.Subtree {
				continue
			}
			if r.source == nil {
				r.source = v
			}
			// One registration for each source is enough, however often c moves.
			if slices.ContainsFunc(c.observers, func(o registration) bool { return o.observer == r.observer && o.source == r.source }) {
				continue
			}
			c.observers = append(c.observers, r)
			r.observer.transient = append(r.observer.transient, c)
			r.observer.wake()
		}
	}
}
