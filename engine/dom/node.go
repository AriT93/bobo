// Package dom implements a mutable DOM. A tree and its live views belong to
// one goroutine. Use the mutation methods to keep links and views consistent.
package dom

import (
	"slices"
	"strings"
	"sync/atomic"
	"weak"

	"golang.org/x/net/html/atom"
)

type Exception string

func (e Exception) Error() string { return string(e) }

const (
	HierarchyRequestError Exception = "HierarchyRequestError"
	NotFoundError         Exception = "NotFoundError"
	InvalidCharacterError Exception = "InvalidCharacterError"
	NamespaceError        Exception = "NamespaceError"
	NotSupportedError     Exception = "NotSupportedError"
	InUseAttributeError   Exception = "InUseAttributeError"
	IndexSizeError        Exception = "IndexSizeError"
	InvalidStateError     Exception = "InvalidStateError"
	InvalidNodeTypeError  Exception = "InvalidNodeTypeError"
	WrongDocumentError    Exception = "WrongDocumentError"
)

type Kind uint8

const (
	ElementNode Kind = 1 + iota
	AttributeNode
	TextNode
	CDATASectionNode
	ProcessingInstructionNode
	CommentNode
	DocumentNode
	DoctypeNode
	DocumentFragmentNode
	ShadowRootNode
)

// NodeType is the DOM's nodeType number. Kind counts differently, and keeps
// shadow roots apart from other fragments.
func (n *Node) NodeType() uint16 {
	return [...]uint16{ElementNode: 1, AttributeNode: 2, TextNode: 3, CDATASectionNode: 4, ProcessingInstructionNode: 7,
		CommentNode: 8, DocumentNode: 9, DoctypeNode: 10, DocumentFragmentNode: 11, ShadowRootNode: 11}[n.Type]
}

// commonAncestor returns the closest inclusive ancestor of both, or nil.
func commonAncestor(a, b *Node) *Node {
	depth := func(n *Node) (d int) {
		for ; n != nil; n = n.Parent {
			d++
		}
		return d
	}
	da, db := depth(a), depth(b)
	for ; da > db; da-- {
		a = a.Parent
	}
	for ; db > da; db-- {
		b = b.Parent
	}
	for a != b {
		a, b = a.Parent, b.Parent
	}
	return a
}

func (n *Node) child(i int) *Node {
	c := n.FirstChild
	for ; c != nil && i > 0; i-- {
		c = c.NextSibling
	}
	return c
}

// addWeak appends to a list of views, dropping dead ones as it grows.
func addWeak[T any](s []weak.Pointer[T], v *T) []weak.Pointer[T] {
	if len(s) == cap(s) {
		s = slices.DeleteFunc(s, func(p weak.Pointer[T]) bool { return p.Value() == nil })
		if len(s) > cap(s)/2 {
			s = slices.Grow(s, len(s)+1)
		}
	}
	return append(s, weak.Make(v))
}

const (
	HTML   = "http://www.w3.org/1999/xhtml"
	SVG    = "http://www.w3.org/2000/svg"
	MathML = "http://www.w3.org/1998/Math/MathML"
	XML    = "http://www.w3.org/XML/1998/namespace"
	XMLNS  = "http://www.w3.org/2000/xmlns/"
	XLink  = "http://www.w3.org/1999/xlink"
)

type Attribute struct{ Namespace, Key, Val, Prefix string }

func (a Attribute) Name() string {
	if a.Prefix != "" {
		return a.Prefix + ":" + a.Key
	}
	return a.Key
}

type Mode uint8

const (
	NoQuirks Mode = iota
	LimitedQuirks
	Quirks
)

// Data is a local name for elements, attributes and doctypes, and the
// character data for text, comments, CDATA and processing instructions.
type Node struct {
	Type                                                       Kind
	Data, NamespaceURI, Prefix, Target                         string
	DataAtom                                                   atom.Atom
	Attributes                                                 []Attribute
	Parent, FirstChild, LastChild, PrevSibling, NextSibling    *Node
	OwnerDocument, OwnerElement, Content, Shadow, Host         *Node
	ShadowMode                                                 string
	Clonable, Serializable, DelegatesFocus, InternalsAvailable bool
	KeepCustomElementRegistryNull                              bool
	Mode                                                       Mode
	Line                                                       int32 // where the parser met the text of a script
	Wrapper                                                    any
	// Nonce is the cryptographic nonce of an element where it is not the
	// attribute. Clones have it too.
	Nonce *string
	slots *slotting // of shadow roots and slots
	Info  *Info     // of a document
	// childVersion changes with the node's children and attributes. On a
	// document, version changes with any node it owns.
	childVersion, version uint64
	// Set on a document once it has had such a thing, so that trees without
	// them are not searched on every change.
	hasRanges, hasIterators, hasObservers bool
	moving                                bool // see MoveBefore
	attrCache                             *attrCache
	treeRoot                              weak.Pointer[Node]
	rootVersion, treeVersion              uint64
	serial                                uint64
	attrNodes                             map[attributeKey]*Node
	value                                 string
	observers                             []registration
	ranges                                []weak.Pointer[Range]
	iterators                             []weak.Pointer[NodeIterator]
	events                                *EventTarget
	hostFlag                              bool
	// ManualSlots is for shadow roots whose slots are filled by Slotted.
	ManualSlots bool
	Slotted     weak.Pointer[Node]
	// FormOwner is the form that the parser found for a control.
	FormOwner weak.Pointer[Node]
	// CustomRegistry is the registry assigned by the DOM and HTML algorithms.
	// Nil uses the document default; NullRegistry is an explicit null registry.
	CustomRegistry any
}

// SetCustomRegistry assigns the registry associated with n and marks its
// document so insertions can skip registry work when the feature is unused.
func (n *Node) SetCustomRegistry(registry any) {
	n.CustomRegistry = registry
	if registry == nil {
		return
	}
	doc := n.Document()
	if doc != nil && doc.Info != nil {
		doc.Info.HasCustomElementRegistry = true
	}
}

// HasCustomState reports whether the element has a custom state name.
func (n *Node) HasCustomState(name string) bool {
	if s, ok := n.Wrapper.(interface{ HasCustomState(string) bool }); ok {
		return s.HasCustomState(name)
	}
	return false
}

type Document = Node
type DocumentType = Node
type Element = Node
type Attr = Node
type Text = Node
type CDATASection = Node
type Comment = Node
type ProcessingInstruction = Node
type DocumentFragment = Node
type ShadowRoot = Node

func NewDocument() *Document { return &Node{Type: DocumentNode, Info: newInfo()} }

// TemplateContentsOwner returns the inert document that owns template
// contents. An inert document is its own owner, so nested templates share it.
func (d *Document) TemplateContentsOwner() *Document {
	if d.Info.TemplateDocument != nil {
		return d.Info.TemplateDocument
	}
	inert := NewDocument()
	inert.Info.TemplateDocument = inert
	inert.Info.URL = d.Info.URL
	inert.Info.Encoding = d.Info.Encoding
	inert.Info.Host = d.Info.Host
	if d.Info.InitInertDocument != nil {
		d.Info.InitInertDocument(inert)
	}
	d.Info.TemplateDocument = inert
	return inert
}

var nextSerial atomic.Uint64

func (n *Node) order() uint64 {
	if n.serial == 0 {
		n.serial = nextSerial.Add(1)
	}
	return n.serial
}
func (n *Node) Document() *Document {
	if n.Type == DocumentNode {
		return n
	}
	return n.OwnerDocument
}
func (n *Node) newNode(k Kind, data string) *Node {
	return &Node{Type: k, Data: data, OwnerDocument: n.Document()}
}
func (n *Node) CreateTextNode(s string) *Text             { return n.newNode(TextNode, s) }
func (n *Node) CreateComment(s string) *Comment           { return n.newNode(CommentNode, s) }
func (n *Node) CreateDocumentFragment() *DocumentFragment { return n.newNode(DocumentFragmentNode, "") }
func (n *Node) CreateDocumentType(name, public, system string) *DocumentType {
	d := n.newNode(DoctypeNode, name)
	d.Attributes = []Attribute{{Key: "public", Val: public}, {Key: "system", Val: system}}
	return d
}
func (n *Node) CreateCDATASection(s string) (*CDATASection, error) {
	if strings.Contains(s, "]]>") {
		return nil, InvalidCharacterError
	}
	return n.newNode(CDATASectionNode, s), nil
}
func (n *Node) CreateProcessingInstruction(target, data string) (*ProcessingInstruction, error) {
	if !xmlName(target) || strings.Contains(data, "?>") {
		return nil, InvalidCharacterError
	}
	pi := n.newNode(ProcessingInstructionNode, data)
	pi.Target = target
	return pi, nil
}
func (n *Node) CreateElement(name string) (*Element, error) {
	if !validElement(name) {
		return nil, InvalidCharacterError
	}
	local, ns := name, HTML
	if n.HTMLDocument() {
		local = lower(name)
	} else if n.Document().Info.ContentType != "application/xhtml+xml" {
		ns = ""
	}
	e := n.newNode(ElementNode, local)
	e.NamespaceURI = ns
	e.DataAtom = atom.Lookup([]byte(local))
	if ns == HTML && local == "template" {
		e.SetContents(n.Document().TemplateContentsOwner().CreateDocumentFragment())
	}
	return e, nil
}
func (n *Node) CreateElementNS(ns, name string) (*Element, error) {
	prefix, local, err := qualified(ns, name, false)
	if err != nil {
		return nil, err
	}
	e := n.newNode(ElementNode, local)
	e.NamespaceURI = ns
	e.Prefix = prefix
	e.DataAtom = atom.Lookup([]byte(local))
	if ns == HTML && local == "template" {
		e.SetContents(n.Document().TemplateContentsOwner().CreateDocumentFragment())
	}
	return e, nil
}

// SetContents makes f the contents of a template element.
func (n *Node) SetContents(f *DocumentFragment) {
	n.Content, f.Host = f, n
}
func (n *Node) AttachShadow(mode string) (*ShadowRoot, error) {
	if n.Type != ElementNode || n.NamespaceURI != HTML || n.Shadow != nil || mode != "open" && mode != "closed" {
		return nil, NotSupportedError
	}
	switch n.Data {
	case "article", "aside", "blockquote", "body", "div", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "header", "main", "nav", "p", "section", "span":
	default:
		if !strings.Contains(n.Data, "-") {
			return nil, NotSupportedError
		}
	}
	root := n.newNode(ShadowRootNode, "")
	root.Host = n
	root.ShadowMode = mode
	n.Shadow = root
	n.invalidate(Change{Kind: ChangedShadow})
	return root, nil
}

// Root returns the root of the node's tree. It is cached along the path, so
// building a deep tree from the top stays linear.
func (n *Node) Root() *Node {
	var root *Node
	top := n
	for ; top.Parent != nil; top = top.Parent {
		if r := top.treeRoot.Value(); r != nil && r.Parent == nil && r.treeVersion == top.rootVersion {
			root = r
			break
		}
	}
	if root == nil {
		root = top
	}
	if n != top {
		cached := weak.Make(root)
		for v := n; v != top; v = v.Parent {
			v.treeRoot = cached
			v.rootVersion = root.treeVersion
		}
	}
	return root
}

// Connected reports whether the node is in a document, also through shadow
// roots.
func (n *Node) Connected() bool {
	for n != nil {
		n = n.Root()
		if n.Type == DocumentNode {
			return true
		}
		if n.Type != ShadowRootNode {
			break
		}
		n = n.Host
	}
	return false
}

// including returns the host-including parent: the parent, or the host of a
// shadow root or of template contents.
func (n *Node) including() *Node {
	if n.Parent != nil {
		return n.Parent
	}
	return n.Host
}

// occupied reports whether the node has anything below it.
func (n *Node) occupied() bool {
	return n.FirstChild != nil || n.Content != nil && n.Content.FirstChild != nil || n.Shadow != nil && n.Shadow.FirstChild != nil
}
func (n *Node) Contains(other *Node) bool {
	for ; other != nil; other = other.Parent {
		if n == other {
			return true
		}
	}
	return false
}
func (n *Node) Next(root *Node) *Node {
	if n.FirstChild != nil {
		return n.FirstChild
	}
	return n.after(root)
}
func (n *Node) after(root *Node) *Node {
	for n != nil && n != root {
		if n.NextSibling != nil {
			return n.NextSibling
		}
		n = n.Parent
	}
	return nil
}
func (n *Node) index() int {
	i := 0
	for c := n.PrevSibling; c != nil; c = c.PrevSibling {
		i++
	}
	return i
}

// Version changes whenever a node of the document changes: its children,
// attributes, character data or shadow root. Caches of the tree compare it.
// Element states, values set by SetValue without an element, and fields written
// directly do not change it.
func (n *Node) Version() uint64 {
	if d := n.Document(); d != nil {
		return d.version
	}
	return 0
}

func (n *Node) invalidate(c Change) {
	n.childVersion++
	if d := n.Document(); d != nil {
		d.version++
		if d.Info != nil {
			c.Node = n
			if w := d.Info.Watchers; len(w) > 0 {
				d.Info.Watchers = slices.DeleteFunc(w, func(f func(Change) bool) bool { return !f(c) })
			}
		}
	}
}

func (n *Node) AppendChild(child *Node) error          { return n.InsertBefore(child, nil) }
func (n *Node) InsertBefore(child, before *Node) error { return n.insert(child, before, false) }

// MoveBefore moves a node within its tree without taking it out in between:
// hooks hear of a move only.
func (n *Node) MoveBefore(child, before *Node) error {
	if child == nil || child.Type != ElementNode && !child.characterData() ||
		child.Root() != n.Root() && child.shadowRoot() != n.shadowRoot() {
		return HierarchyRequestError
	}
	d := n.Document()
	if d != nil {
		d.moving = true
		defer func() { d.moving = false }()
	}
	if err := n.insert(child, before, false); err != nil {
		return err
	}
	if hook := n.hooks().TreeChanged; hook != nil {
		hook(n, child, true)
	}
	return nil
}

// treeChanged is the TreeChanged hook, except during a move: it is one change,
// and the callbacks of the move come first.
func (n *Node) treeChanged(c *Node, added bool) {
	if hook := n.hooks().TreeChanged; hook != nil && !n.Document().moving {
		hook(n, c, added)
	}
}

// shadowRoot is the root past all shadow roots.
func (n *Node) shadowRoot() *Node {
	r := n.Root()
	for r.Type == ShadowRootNode && r.Host != nil {
		r = r.Host.Root()
	}
	return r
}

func (n *Node) ReplaceChild(child, old *Node) error {
	if old == nil {
		return NotFoundError
	}
	return n.insert(child, old, true)
}
func (n *Node) insert(child, ref *Node, replace bool) error {
	if child == nil || n.Type != DocumentNode && n.Type != ElementNode && n.Type != DocumentFragmentNode && n.Type != ShadowRootNode {
		return HierarchyRequestError
	}
	// A node with nothing below it can only be an ancestor of itself and of its
	// empty contents. Checking that first keeps deep trees linear.
	if child == n || n == child.Content || n == child.Shadow {
		return HierarchyRequestError
	}
	if child.occupied() {
		for p := n; p != nil; p = p.including() {
			if p == child {
				return HierarchyRequestError
			}
		}
	}
	if ref != nil && ref.Parent != n {
		return NotFoundError
	}
	var nodes []*Node
	switch child.Type {
	case DocumentFragmentNode, ShadowRootNode:
		for c := child.FirstChild; c != nil; c = c.NextSibling {
			nodes = append(nodes, c)
		}
	case ElementNode, TextNode, CDATASectionNode, CommentNode, ProcessingInstructionNode, DoctypeNode:
		nodes = []*Node{child}
	default:
		return HierarchyRequestError
	}
	if child.Type == DoctypeNode && n.Type != DocumentNode {
		return HierarchyRequestError
	}
	// Comments and processing instructions can go anywhere in a document.
	constrained := replace || slices.ContainsFunc(nodes, func(c *Node) bool {
		return c.Type != CommentNode && c.Type != ProcessingInstructionNode
	})
	if n.Type == DocumentNode && constrained {
		var seenElement, seenType bool
		check := func(c *Node) bool {
			switch c.Type {
			case TextNode, CDATASectionNode:
				return false
			case ElementNode:
				if seenElement {
					return false
				}
				seenElement = true
			case DoctypeNode:
				if seenType || seenElement {
					return false
				}
				seenType = true
			}
			return true
		}
		for c := n.FirstChild; ; c = c.NextSibling {
			if c == ref {
				for _, v := range nodes {
					if !check(v) {
						return HierarchyRequestError
					}
				}
			}
			if c == nil {
				break
			}
			if c != child && !(replace && c == ref) && !check(c) {
				return HierarchyRequestError
			}
		}
	}
	before := ref
	if replace || before == child {
		before = ref.NextSibling
		if before == child {
			before = child.NextSibling
		}
	}
	if child.Type == DocumentFragmentNode || child.Type == ShadowRootNode {
		for _, c := range nodes {
			child.unlink(c)
		}
		if len(nodes) > 0 {
			child.queue(MutationRecord{Type: ChildList, Removed: nodes})
		}
	} else {
		child.Remove()
	}
	var removed []*Node
	// A node that replaces itself has been removed already.
	if replace && ref.Parent == n {
		n.unlink(ref)
		removed = []*Node{ref}
	}
	if len(nodes) == 0 && !replace {
		return nil
	}
	n.slotsBefore(nodes, false)
	prev := n.LastChild
	if before != nil {
		prev = before.PrevSibling
		if len(n.ranges) > 0 {
			n.shift(before.index(), len(nodes))
		}
	}
	for _, c := range nodes {
		c.adopt(n.Document())
		if c.Type == ElementNode && c.CustomRegistry == NullRegistry {
			c.updateInsertedRegistries(n)
		}
		c.treeVersion++
		c.Parent = n
		c.PrevSibling = prev
		c.NextSibling = before
		if prev != nil {
			prev.NextSibling = c
		} else {
			n.FirstChild = c
		}
		if before != nil {
			before.PrevSibling = c
		} else {
			n.LastChild = c
		}
		prev = c
	}
	for _, c := range nodes {
		n.invalidate(Change{Kind: Inserted, Child: c})
	}
	record := MutationRecord{Type: ChildList, Added: nodes, Removed: removed, NextSibling: before}
	if len(nodes) > 0 {
		record.PreviousSibling = nodes[0].PrevSibling
	} else {
		record.PreviousSibling = prev
	}
	n.queue(record)
	n.added(nodes)
	for _, c := range nodes {
		n.treeChanged(c, true)
	}
	return nil
}

func (n *Node) updateInsertedRegistries(parent *Node) {
	if n == nil || parent == nil {
		return
	}
	doc := parent.Document()
	if doc == nil || doc.Info == nil || !doc.Info.HasCustomElementRegistry {
		return
	}
	if n.Type == ElementNode && n.CustomRegistry == NullRegistry {
		if parent.Type == ElementNode && registryScoped(parent.CustomRegistry) && n.FirstChild == nil && n.Shadow == nil && n.Content == nil {
			return
		}
		// Insertion step: look up a null registry from the parent. Descendants
		// resolve the same step only when this root leaves the null boundary.
		registry := registryOfNodeBelowParent(n, parent, doc, false)
		n.SetCustomRegistry(registry)
		if registry == NullRegistry {
			return
		}
		stack := []struct {
			n            *Node
			parent       *Node
			parentIsHost bool
		}{{n: n}}
		for len(stack) > 0 {
			last := len(stack) - 1
			item := stack[last]
			stack = stack[:last]
			v := item.n
			if v != n && v.Type == ElementNode {
				if v.CustomRegistry != NullRegistry {
					continue
				}
				registry := registryOfNodeBelowParent(v, item.parent, doc, false)
				v.SetCustomRegistry(registry)
				if registry == NullRegistry {
					continue
				}
			}
			childParent := v
			if item.parentIsHost {
				childParent = item.parent
			}
			for c := v.FirstChild; c != nil; c = c.NextSibling {
				stack = append(stack, struct {
					n            *Node
					parent       *Node
					parentIsHost bool
				}{n: c, parent: childParent})
			}
			if v.Shadow != nil {
				stack = append(stack, struct {
					n            *Node
					parent       *Node
					parentIsHost bool
				}{n: v.Shadow, parent: v})
			}
			if v.Content != nil {
				stack = append(stack, struct {
					n            *Node
					parent       *Node
					parentIsHost bool
				}{n: v.Content, parent: v, parentIsHost: true})
			}
		}
	}
}

// registryOfNodeBelowParent implements the custom element registry step of
// insert and adopt for a node placed below parent.
func registryOfNodeBelowParent(n, parent, doc *Node, adopting bool) any {
	registry := n.CustomRegistry
	if n.Type == ShadowRootNode {
		if registry == NullRegistry && n.KeepCustomElementRegistryNull || registry != nil && registry != NullRegistry && registryScoped(registry) {
			return registry
		}
		return effectiveGlobalRegistry(nil, doc)
	}
	if n.Type != ElementNode {
		return registry
	}
	if registry != NullRegistry && registryScoped(registry) {
		return registry
	}
	if !adopting && registry != NullRegistry {
		return registry
	}
	if adopting && registry == NullRegistry && !n.KeepCustomElementRegistryNull && parent != nil && !(parent.Type == DocumentFragmentNode && parent.Parent == nil) {
		if parent.Type == ShadowRootNode && parent.KeepCustomElementRegistryNull {
			return NullRegistry
		}
		return effectiveGlobalRegistry(parent.CustomRegistry, doc)
	}
	if adopting && registry != NullRegistry {
		return effectiveGlobalRegistry(registry, doc)
	}
	if parent != nil {
		parentRegistry := parent.CustomRegistry
		if parentRegistry == NullRegistry || parent.Type == ShadowRootNode && parent.KeepCustomElementRegistryNull {
			return NullRegistry
		}
		if !adopting && parent.Type != ShadowRootNode && registryScoped(parentRegistry) {
			return parentRegistry
		}
		return effectiveGlobalRegistry(parentRegistry, doc)
	}
	return effectiveGlobalRegistry(nil, doc)
}

// added runs what follows an insertion.
func (n *Node) added(nodes []*Node) {
	n.slotsAfter(nodes)
	connect(n, nodes, true)
	if n.hooks().Children != nil {
		f := n.hooks().Children
		for _, child := range nodes {
			if n.DataAtom == atom.Script || n.DataAtom == atom.Picture && (child.Is(atom.Source) || child.Is(atom.Img)) {
				f(n, child, true)
			}
		}
	}
}

func (n *Node) Remove() {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}
func (n *Node) RemoveChild(c *Node) error {
	if c == nil || c.Parent != n {
		return NotFoundError
	}
	r := MutationRecord{Type: ChildList, Removed: []*Node{c}, PreviousSibling: c.PrevSibling, NextSibling: c.NextSibling}
	n.unlink(c)
	n.queue(r)
	return nil
}
func (n *Node) unlink(c *Node) {
	var childrenRemoved func()
	if n.DataAtom == atom.Picture && (c.Is(atom.Source) || c.Is(atom.Img)) && n.hooks().Children != nil {
		childrenRemoved = n.hooks().Children(n, c, false)
	}
	n.removing(c)
	n.slotsBefore([]*Node{c}, true)
	prev, next := c.PrevSibling, c.NextSibling
	if prev == nil {
		n.FirstChild = next
	} else {
		prev.NextSibling = next
	}
	if next == nil {
		n.LastChild = prev
	} else {
		next.PrevSibling = prev
	}
	c.treeVersion++
	// Only nodes below c can have cached a root that is no longer theirs.
	if c.FirstChild != nil {
		n.Root().treeVersion++
	}
	c.Parent = nil
	c.treeRoot = weak.Pointer[Node]{}
	c.NextSibling = nil
	c.PrevSibling = nil
	n.invalidate(Change{Kind: Removed, Child: c, Next: next})
	connect(n, []*Node{c}, false)
	n.treeChanged(c, false)
	if childrenRemoved != nil {
		childrenRemoved()
	}
}
func (n *Node) AdoptNode(c *Node) error {
	if c.Type == DocumentNode {
		return NotSupportedError
	}
	if c.Type == ShadowRootNode {
		return HierarchyRequestError
	}
	if c.OwnerElement != nil {
		c.OwnerElement.RemoveAttributeNS(c.NamespaceURI, c.Data)
	}
	c.Remove()
	c.adopt(n.Document())
	return nil
}
func (n *Node) adopt(doc *Document) {
	if n.OwnerDocument == doc {
		return
	}
	from := n.OwnerDocument
	if from != nil && from.Info != nil && from.Info.HasCustomElementRegistry && doc != nil && doc.Info != nil {
		doc.Info.HasCustomElementRegistry = true
	}
	type adoption struct {
		n   *Node
		doc *Document
	}
	stack := []adoption{{n, doc}}
	for len(stack) > 0 {
		item := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		v, owner := item.n, item.doc
		v.OwnerDocument = owner
		if owner != nil && owner.Info != nil && owner.Info.HasCustomElementRegistry {
			v.SetCustomRegistry(registryOfNodeBelowParent(v, v.Parent, owner, true))
		}
		if owner != nil && owner.Info != nil && owner.Info.Hooks.Adopted != nil && v.Type == ElementNode {
			owner.Info.Hooks.Adopted(v, from)
		}
		if owner != nil {
			owner.hasRanges = owner.hasRanges || len(v.ranges) > 0
			owner.hasIterators = owner.hasIterators || len(v.iterators) > 0
			owner.hasObservers = owner.hasObservers || len(v.observers) > 0
		}
		for _, a := range v.attrNodes {
			a.OwnerDocument = owner
		}
		if v.Content != nil {
			contentOwner := owner
			if owner != nil && v.NamespaceURI == HTML && v.DataAtom == atom.Template {
				contentOwner = owner.TemplateContentsOwner()
			}
			stack = append(stack, adoption{v.Content, contentOwner})
		}
		if v.Shadow != nil {
			stack = append(stack, adoption{v.Shadow, owner})
		}
		for c := v.FirstChild; c != nil; c = c.NextSibling {
			stack = append(stack, adoption{c, owner})
		}
	}
}

// CloneNode copies the node, with its children if deep. The clone of a
// document is a new document that owns the copies. A clonable shadow root is
// always copied whole.
func (n *Node) CloneNode(deep bool) (*Node, error) {
	if n.Type == ShadowRootNode {
		return nil, NotSupportedError
	}
	clone := func(v, owner *Node) *Node {
		cloned := &Node{Type: v.Type, Data: v.Data, DataAtom: v.DataAtom, NamespaceURI: v.NamespaceURI, Prefix: v.Prefix, Target: v.Target, Attributes: append([]Attribute(nil), v.Attributes...), value: v.value, Mode: v.Mode, ShadowMode: v.ShadowMode, Clonable: v.Clonable, Serializable: v.Serializable, DelegatesFocus: v.DelegatesFocus, InternalsAvailable: v.InternalsAvailable, KeepCustomElementRegistryNull: v.KeepCustomElementRegistryNull, ManualSlots: v.ManualSlots, Nonce: v.Nonce, hostFlag: v.hostFlag, OwnerDocument: owner}
		cloned.SetCustomRegistry(v.CustomRegistry)
		return cloned
	}
	root := clone(n, n.OwnerDocument)
	if i := n.Info; i != nil {
		root.Info = &Info{URL: i.URL, Base: i.Base, ContentType: i.ContentType, Encoding: i.Encoding, XML: i.XML}
	}
	type job struct {
		src, dst *Node
		deep     bool
	}
	stack := []job{{n, root, deep}}
	for len(stack) > 0 {
		j := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		owner := j.dst.Document()
		if j.src.Content != nil {
			contentOwner := owner
			if owner != nil && j.dst.NamespaceURI == HTML && j.dst.DataAtom == atom.Template {
				contentOwner = owner.TemplateContentsOwner()
			}
			content := clone(j.src.Content, contentOwner)
			j.dst.SetContents(content)
			stack = append(stack, job{j.src.Content, content, j.deep})
		}
		if s := j.src.Shadow; s != nil && s.Clonable {
			shadow := clone(s, owner)
			shadow.Host, j.dst.Shadow = j.dst, shadow
			stack = append(stack, job{s, shadow, true})
		}
		if j.deep {
			for c := j.src.FirstChild; c != nil; c = c.NextSibling {
				v := clone(c, owner)
				j.dst.AppendChild(v)
				stack = append(stack, job{c, v, true})
			}
		}
	}
	return root, nil
}

// ImportNode copies a node of another document into this one.
func (n *Node) ImportNode(v *Node, deep bool) (*Node, error) {
	if v.Type == DocumentNode || v.Type == ShadowRootNode {
		return nil, NotSupportedError
	}
	c, err := v.CloneNode(deep)
	if err != nil {
		return nil, err
	}
	c.adopt(n.Document())
	return c, nil
}

func (n *Node) TextContent() string {
	switch n.Type {
	case DocumentNode, DoctypeNode:
		return ""
	case AttributeNode:
		return n.value
	case ElementNode, DocumentFragmentNode, ShadowRootNode:
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.Next(n) {
			if c.Type == TextNode || c.Type == CDATASectionNode {
				b.WriteString(c.Data)
			}
		}
		return b.String()
	default:
		return n.Data
	}
}

// ReplaceAll puts c, which may be nil or a fragment, in place of all children.
func (n *Node) ReplaceAll(c *Node) error {
	if c != nil {
		// Look for errors before anything changes. Only the children that stay
		// could be in the way, and none do.
		if err := n.insertable(c); err != nil {
			return err
		}
	}
	var removed, added []*Node
	if c != nil {
		if c.Type == DocumentFragmentNode {
			for v := c.FirstChild; v != nil; v = v.NextSibling {
				added = append(added, v)
			}
			for _, v := range added {
				c.unlink(v)
			}
			if len(added) > 0 {
				c.queue(MutationRecord{Type: ChildList, Removed: added})
			}
		} else {
			if c.Parent != n { // else it is one of those that go
				c.Remove()
			}
			added = []*Node{c}
		}
	}
	for n.FirstChild != nil {
		v := n.FirstChild
		removed = append(removed, v)
		n.unlink(v)
	}
	n.slotsBefore(added, false)
	for _, v := range added {
		v.adopt(n.Document())
		if v.Type == ElementNode && v.CustomRegistry == NullRegistry {
			v.updateInsertedRegistries(n)
		}
		v.treeVersion++
		v.Parent, v.PrevSibling = n, n.LastChild
		if n.LastChild == nil {
			n.FirstChild = v
		} else {
			n.LastChild.NextSibling = v
		}
		n.LastChild = v
	}
	if len(removed)+len(added) > 0 {
		for _, c := range added {
			n.invalidate(Change{Kind: Inserted, Child: c})
		}
		n.queue(MutationRecord{Type: ChildList, Added: added, Removed: removed})
	}
	n.added(added)
	return nil
}

// insertable checks whether c could be the only child of n.
func (n *Node) insertable(c *Node) error {
	bad := func(c *Node) bool {
		switch c.Type {
		case ElementNode, CommentNode, ProcessingInstructionNode:
			return false
		case TextNode, CDATASectionNode:
			return n.Type == DocumentNode
		case DoctypeNode:
			return n.Type != DocumentNode
		}
		return true
	}
	if c.occupied() || c == n {
		for p := n; p != nil; p = p.including() {
			if p == c {
				return HierarchyRequestError
			}
		}
	}
	if c.Type != DocumentFragmentNode {
		if bad(c) {
			return HierarchyRequestError
		}
		return nil
	}
	elements := 0
	for v := c.FirstChild; v != nil; v = v.NextSibling {
		if v.Type == ElementNode {
			elements++
		}
		if bad(v) || v.Type == DoctypeNode || n.Type == DocumentNode && elements > 1 {
			return HierarchyRequestError
		}
	}
	return nil
}
func (n *Node) SetTextContent(s string) {
	switch n.Type {
	case DocumentNode, DoctypeNode:
		return
	case AttributeNode:
		n.SetValue(s)
	case ElementNode, DocumentFragmentNode, ShadowRootNode:
		var v *Node
		if s != "" {
			v = n.CreateTextNode(s)
		}
		n.ReplaceAll(v)
	default:
		n.ReplaceData(0, n.Length(), s)
	}
}
func (n *Node) Normalize() {
	for c := n.FirstChild; c != nil; {
		if c.Type != TextNode {
			c = c.Next(n)
			continue
		}
		if c.Data == "" {
			next := c.Next(n)
			c.Remove()
			c = next
			continue
		}
		var b strings.Builder
		for v := c.NextSibling; v != nil && v.Type == TextNode; v = v.NextSibling {
			b.WriteString(v.Data)
		}
		if c.NextSibling != nil && c.NextSibling.Type == TextNode {
			offset := c.Length()
			if b.Len() > 0 {
				c.ReplaceData(offset, 0, b.String())
			}
			for v := c.NextSibling; v != nil && v.Type == TextNode; v = c.NextSibling {
				v.mergeInto(c, offset)
				offset += v.Length()
				v.Remove()
			}
		}
		c = c.Next(n)
	}
}
