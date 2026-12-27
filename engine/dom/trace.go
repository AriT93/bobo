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

	if n.Content != nil {
		t.Keep(n.Content.traceRoot())
	}
	for _, l := range n.listeners {
		t.Keep(l.callback)
		if tracer, ok := l.callback.(interface{ TraceJS(Trace) }); ok {
			tracer.TraceJS(t)
		}
	}
	for _, r := range n.observers {
		t.Keep(r.observer)
	}
}
func (l *NodeList) TraceJS(t Trace) { t.Keep(l.root.traceRoot()) }
func (r *Range) TraceJS(t Trace) {
	t.Keep(r.start.Container.traceRoot())
	t.Keep(r.end.Container.traceRoot())
}
func (it *NodeIterator) TraceJS(t Trace) {
	t.Keep(it.root.traceRoot())
	t.Keep(it.ReferenceNode.traceRoot())
}
func (w *TreeWalker) TraceJS(t Trace) { t.Keep(w.root.traceRoot()); t.Keep(w.CurrentNode.traceRoot()) }
func (e *Event) TraceJS(t Trace) {
	if e.Target != nil {
		t.Keep(e.Target.traceRoot())
	}
	for _, v := range e.path {
		t.Keep(v.node.traceRoot())
		t.Keep(v.target.traceRoot())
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
