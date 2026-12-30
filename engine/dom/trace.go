package dom

// Trace is the binding collector's interface. TraceJS only reads Go state.
type Trace = interface {
	Group(key any)
	Keep(target any)
}

// traceRoot is the group of the node: the root of its tree, through shadow
// roots and template contents. Root only fills a cache.
func (n *Node) traceRoot() *Node {
	if n.OwnerElement != nil {
		n = n.OwnerElement
	}
	for {
		n = n.Root()
		if n.Host == nil {
			return n
		}
		n = n.Host
	}
}
func (n *Node) TraceJS(t Trace) {
	t.Group(n.traceRoot())
	if n.OwnerDocument != nil {
		t.Keep(n.OwnerDocument)
	}
	if n.CustomRegistry != nil && n.CustomRegistry != NullRegistry && n.CustomRegistry != KeepNullRegistry {
		t.Keep(n.CustomRegistry)
	}

	if n.Content != nil {
		t.Keep(n.Content.traceRoot())
	}
	if n.events != nil {
		n.events.trace(t)
	}
	for _, r := range n.observers {
		t.Keep(r.observer)
	}
}
func (l *NodeList) TraceJS(t Trace) {
	if l.root != nil {
		t.Keep(l.root.traceRoot())
	}
	for _, n := range l.static {
		t.Keep(n.traceRoot())
	}
}
func (r *Range) TraceJS(t Trace) {
	t.Keep(r.start.Container.traceRoot())
	t.Keep(r.end.Container.traceRoot())
}
func (it *NodeIterator) TraceJS(t Trace) {
	t.Keep(it.root.traceRoot())
	t.Keep(it.ReferenceNode.traceRoot())
}
func (w *TreeWalker) TraceJS(t Trace) { t.Keep(w.root.traceRoot()); t.Keep(w.CurrentNode.traceRoot()) }

// TraceTarget reports a target, which may be nil.
func TraceTarget(t Trace, v Target) {
	switch v := v.(type) {
	case *Node:
		t.Keep(v.traceRoot())
	case *EventTarget:
		if v != nil && v.Host != nil {
			t.Keep(v.Host)
		}
	}
}
func (e *Event) TraceJS(t Trace) {
	TraceTarget(t, e.Target)
	TraceTarget(t, e.Related)
	TraceTarget(t, e.CurrentTarget)
	for _, v := range e.path {
		TraceTarget(t, v.at)
		TraceTarget(t, v.target)
	}
}

// TraceJS keeps what the pending records name. An observer does not keep the
// nodes it watches: they keep it.
func (o *MutationObserver) TraceJS(t Trace) {
	for i := range o.records {
		o.records[i].TraceJS(t)
	}
}

// TraceJS keeps the trees of the nodes in the record.
func (r *MutationRecord) TraceJS(t Trace) {
	for _, list := range [][]*Node{{r.Target, r.PreviousSibling, r.NextSibling}, r.Added, r.Removed} {
		for _, v := range list {
			if v != nil {
				t.Keep(v.traceRoot())
			}
		}
	}
}

// TraceTo reports that something keeps the tree of n.
func (n *Node) TraceTo(t Trace) { t.Keep(n.traceRoot()) }
