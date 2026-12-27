package dom

// Trace is the binding collector's interface. TraceJS only reads Go state.
type Trace = interface {
	Group(key any)
	Keep(target any)
}

func (n *Node) traceRoot() *Node {
	if n.OwnerElement != nil {
		n = n.OwnerElement
	}
	for {
		if root := n.treeRoot.Value(); root != nil && root.Parent == nil && root.treeVersion == n.rootVersion {
			n = root
		}
		for n.Parent != nil {
			n = n.Parent
		}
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
func (o *MutationObserver) TraceJS(t Trace) {
	for _, r := range o.records {
		t.Keep(r.Target.traceRoot())
		for _, v := range r.Added {
			t.Keep(v.traceRoot())
		}
		for _, v := range r.Removed {
			t.Keep(v.traceRoot())
		}
		if r.PreviousSibling != nil {
			t.Keep(r.PreviousSibling.traceRoot())
		}
		if r.NextSibling != nil {
			t.Keep(r.NextSibling.traceRoot())
		}
	}
	for _, v := range o.nodes {
		t.Keep(v.traceRoot())
	}
	for _, v := range o.transient {
		t.Keep(v.traceRoot())
	}
}
