package dom

import (
	"slices"

	"golang.org/x/net/html/atom"
)

// Info is what a document has besides its tree.
type Info struct {
	URL, ContentType, Encoding string
	Base                       string // of a copy, where the URL is not
	XML                        bool   // not an HTML document
	// TemplateDocument is the one inert document that owns this document's
	// template contents. It is also set to itself on an inert template document.
	TemplateDocument *Document
	// InitInertDocument installs host hooks on a lazily-created template document.
	InitInertDocument func(*Document)
	// Host is the binding of the document. New nodes find it here.
	Host any
	// View gets the events of the document after it, except load.
	View  Target
	Hooks Hooks
	// HasCustomElementRegistry avoids registry work in documents that do not use
	// explicit custom element registries.
	HasCustomElementRegistry bool

	// Watchers hear of every change that counts for Version, at once and before
	// any hook. They must not change the tree. One that returns false is dropped.
	Watchers []func(Change) bool

	// ids and names index the elements in the tree by id and by name attribute,
	// without order.
	ids, names map[string][]*Node
	// signals are the slots to tell about, changed the shadow roots whose
	// slots are yet to be compared.
	signals, changed []*Node
}

// Hooks connect a host to the changes of a document. Nil functions are not
// called.
type Hooks struct {
	// RegistryDefault returns the document's window registry for an inserted
	// node whose registry is explicitly null. It is only called for those nodes.
	RegistryDefault func() (any, bool)
	// TreeChanged runs after a child was inserted or removed, including in a
	// disconnected subtree. MoveBefore calls it once, after Moved.
	TreeChanged func(parent, child *Node, added bool)
	// Moved gets the watched elements that MoveBefore moved, instead of the next
	// ones.
	Moved func([]*Node)
	// Watch picks the elements that the next two get.
	Watch func(*Node) bool
	// Connected gets watched elements after an insertion, in tree order and
	// with those in shadow trees. It may change the tree.
	Connected func([]*Node)
	// Disconnected gets watched elements after a removal. It must not change
	// the tree.
	Disconnected func([]*Node)
	// Attribute is called after an attribute changed. A nil value means that it
	// was not there or is gone. It must not change the tree.
	Attribute func(n *Node, namespace, name string, old, value *string)
	// Children is called for script child insertion and picture child insertion or
	// removal. Picture removal callbacks run before unlinking; a returned function
	// runs immediately after unlinking.
	Children func(parent, child *Node, added bool) func()
	// Created is called for an element with attributes that the parser or an
	// adoption brought into the document.
	Created func(*Node)
	// ParserElement brackets creation of an element from a document parser token.
	ParserElement func(*Node, func())
	// Adopted is called for every element that came from another document.
	Adopted func(n *Node, from *Document)
	// Activation returns what a click on n does, or nil.
	Activation func(n *Node) Activation
	// SlotsChanged is called when TakeSlotChanges has something to return for
	// the first time. It must not change the tree.
	SlotsChanged func()
}

// RegistrySentinel distinguishes an explicit null custom element registry from
// a node that uses its document's default registry.
type RegistrySentinel uint8

// NullRegistry marks a node whose custom element registry is explicitly null.
const NullRegistry RegistrySentinel = 1

func registryScoped(registry any) bool {
	if scoped, ok := registry.(interface{ IsScopedRegistry() bool }); ok {
		return scoped.IsScopedRegistry()
	}
	return false
}

func effectiveGlobalRegistry(registry any, doc *Document) any {
	if registry == nil {
		if doc == nil {
			return nil
		}
		registry = doc.CustomRegistry
	}
	if registry == NullRegistry || registryScoped(registry) {
		return NullRegistry
	}
	return registry
}

// ChangeKind is what a Change is about.
type ChangeKind uint8

const (
	// ChangedState is a call of Changed: something about the node that is not in
	// the tree, such as the value of a control.
	ChangedState     ChangeKind = iota
	ChangedText                 // the data of a character data node
	ChangedAttribute            // Name, Namespace and Old
	ChangedShadow               // the element got a shadow tree
	Inserted                    // Child is now in Node
	Removed                     // Child was in Node, before Next
)

// Change is one change of a tree.
type Change struct {
	Kind            ChangeKind
	Node            *Node
	Child, Next     *Node
	Namespace, Name string
	Old             *string // nil if the attribute was not there
}

func newInfo() *Info { return &Info{URL: "about:blank", ContentType: "text/html", Encoding: "UTF-8"} }

func (n *Node) hooks() *Hooks {
	if d := n.Document(); d != nil && d.Info != nil {
		return &d.Info.Hooks
	}
	return &Hooks{}
}

// HTMLDocument tells whether names in the node's document compare without case.
func (n *Node) HTMLDocument() bool {
	d := n.Document()
	return d == nil || d.Info == nil || !d.Info.XML
}

func index(m *map[string][]*Node, key string, n *Node, add bool) {
	switch {
	case key == "":
	case add:
		if *m == nil {
			*m = map[string][]*Node{}
		}
		(*m)[key] = append((*m)[key], n)
	default:
		list := (*m)[key]
		if i := slices.Index(list, n); i >= 0 {
			list[i] = list[len(list)-1]
			list[len(list)-1] = nil
			list = list[:len(list)-1]
		}
		if len(list) == 0 {
			delete(*m, key)
		} else {
			(*m)[key] = list
		}
	}
}

func (n *Node) register(add bool) {
	if len(n.Attributes) == 0 {
		return
	}
	info := n.Document().Info
	if id, ok := n.GetAttributeNS("", "id"); ok {
		index(&info.ids, id, n, add)
	}
	if name, ok := n.GetAttributeNS("", "name"); ok && n.NamespaceURI == HTML {
		index(&info.names, name, n, add)
	}
}

// connect tells about the subtrees that were put in or taken out of a tree. The
// parent is where they are or were.
func connect(parent *Node, roots []*Node, add bool) {
	d := parent.Document()
	if d == nil || d.Info == nil || len(roots) == 0 {
		return
	}
	root := parent.Root()
	if root.Type != DocumentNode && (root.Type != ShadowRootNode || !root.Connected()) {
		return
	}
	h := &d.Info.Hooks
	var watched []*Node
	inDocument := root.Type == DocumentNode
	for _, r := range roots {
		walkShadows(r, func(n *Node, top bool) {
			if n.Type != ElementNode {
				return
			}
			if inDocument && top {
				n.register(add)
			}
			if (add || !d.moving) && h.Watch != nil && h.Watch(n) {
				watched = append(watched, n)
			}
		})
	}
	switch {
	case len(watched) == 0:
	case d.moving:
		d.moving = false // scripts can run now
		if h.Moved != nil {
			h.Moved(watched)
		}
	case add && h.Connected != nil:
		h.Connected(watched)
	case !add && h.Disconnected != nil:
		h.Disconnected(watched)
	}
}

// walkShadows visits the inclusive descendants of n in shadow-including tree
// order. top tells whether a node is in the tree of n.
func walkShadows(n *Node, f func(n *Node, top bool)) {
	type frame struct{ node, root *Node }
	stack := []frame{{n, n}}
	for len(stack) > 0 {
		i := len(stack) - 1
		v, root := stack[i].node, stack[i].root
		f(v, i == 0)
		if stack[i].node = v.Next(root); stack[i].node == nil {
			stack = stack[:i]
		}
		if v.Shadow != nil {
			stack = append(stack, frame{v.Shadow, v.Shadow})
		}
	}
}

// WalkShadows visits the inclusive descendants of n, also in shadow trees.
func WalkShadows(n *Node, f func(*Node)) { walkShadows(n, func(n *Node, _ bool) { f(n) }) }

// WalkAll visits n, its descendants, shadow trees, and template contents.
func WalkAll(n *Node, f func(*Node)) {
	if n == nil {
		return
	}
	stack := []*Node{n}
	for len(stack) > 0 {
		last := len(stack) - 1
		v := stack[last]
		stack[last] = nil
		stack = stack[:last]
		f(v)
		for child := v.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
		if v.Shadow != nil {
			stack = append(stack, v.Shadow)
		}
		if v.Content != nil {
			stack = append(stack, v.Content)
		}
	}
}

// first returns the first of the nodes in tree order.
func first(list []*Node) *Node {
	var best *Node
	for _, n := range list {
		if best == nil || n.CompareDocumentPosition(best)&Following != 0 {
			best = n
		}
	}
	return best
}

// ByID lists the elements of the document tree with an id, in no order, and
// ByName those HTML elements with a name attribute.
func (i *Info) ByID(id string) []*Node     { return i.ids[id] }
func (i *Info) ByName(name string) []*Node { return i.names[name] }

// GetElementById returns the first element in the tree of n with the id.
func (n *Node) GetElementById(id string) *Element {
	if id == "" {
		return nil
	}
	if n.Type == DocumentNode && n.Info != nil {
		return first(n.Info.ids[id])
	}
	for c := n.FirstChild; c != nil; c = c.Next(n) {
		if c.Type == ElementNode {
			if v, ok := c.GetAttributeNS("", "id"); ok && v == id {
				return c
			}
		}
	}
	return nil
}

// Is tells whether n is an HTML element with that name.
func (n *Node) Is(name atom.Atom) bool {
	return n != nil && n.DataAtom == name && n.Type == ElementNode && n.NamespaceURI == HTML
}

// SetHostFlag and HostFlag keep a flag of the host that a clone copies.
func (n *Node) SetHostFlag(on bool) { n.hostFlag = on }
func (n *Node) HostFlag() bool      { return n.hostFlag }

// Create calls the hook of the document for a new element.
func (n *Node) Create() {
	if len(n.Attributes) > 0 {
		if f := n.hooks().Created; f != nil {
			f(n)
		}
	}
}
