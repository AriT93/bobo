package html

import (
	"bufio"
	"io"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
)

// SerializeOptions are the scripting flag and the options of getHTML.
type SerializeOptions struct {
	// Scripting writes the text of noscript elements as it is.
	Scripting bool
	// SerializableShadowRoots includes the shadow roots marked serializable,
	// and ShadowRoots those listed, each as a template element.
	SerializableShadowRoots bool
	ShadowRoots             []*dom.ShadowRoot
}

// Serialize writes the children of n as innerHTML and getHTML do, by the
// fragment serialization algorithm of the HTML Standard. Not every tree reads
// back the same: scripts, and the parser itself, can build trees that HTML
// cannot express.
func Serialize(w io.Writer, n *dom.Node, opts SerializeOptions) error {
	s := serializer{out: bufio.NewWriter(w), opts: opts}
	if !void(n) {
		s.inside(n)
	}
	return s.run()
}

// SerializeOuter writes n itself and what is in it, as outerHTML does.
func SerializeOuter(w io.Writer, n *dom.Node, opts SerializeOptions) error {
	s := serializer{out: bufio.NewWriter(w), opts: opts}
	switch n.Type {
	case dom.DocumentNode, dom.DocumentFragmentNode, dom.ShadowRootNode:
		s.inside(n)
	default:
		s.stack = append(s.stack, step{node: n})
	}
	return s.run()
}

// step is a node still to be written, or the text that ends one.
type step struct {
	node *dom.Node
	end  string
}

type serializer struct {
	out   *bufio.Writer
	opts  SerializeOptions
	stack []step // the next step is last
}

// inside queues what n contains: its shadow root if asked for, then its
// children or its template contents.
func (s *serializer) inside(n *dom.Node) {
	children := n
	if n.Content != nil && n.NamespaceURI == dom.HTML {
		children = n.Content
	}
	for c := children.LastChild; c != nil; c = c.PrevSibling {
		s.stack = append(s.stack, step{node: c})
	}
	if r := n.Shadow; r != nil && (s.opts.SerializableShadowRoots && r.Serializable || slices.Contains(s.opts.ShadowRoots, r)) {
		start := `<template shadowrootmode="` + r.ShadowMode + `"`
		if r.DelegatesFocus {
			start += ` shadowrootdelegatesfocus=""`
		}
		if r.Serializable {
			start += ` shadowrootserializable=""`
		}
		if r.Clonable {
			start += ` shadowrootclonable=""`
		}
		s.stack = append(s.stack, step{end: "</template>"})
		for c := r.LastChild; c != nil; c = c.PrevSibling {
			s.stack = append(s.stack, step{node: c})
		}
		s.stack = append(s.stack, step{end: start + ">"})
	}
}

func (s *serializer) run() error {
	for len(s.stack) > 0 {
		v := s.stack[len(s.stack)-1]
		s.stack = s.stack[:len(s.stack)-1]
		if v.node == nil {
			s.write(v.end)
			continue
		}
		n := v.node
		switch n.Type {
		case dom.ElementNode:
			name := tagNameOf(n)
			s.write("<", name)
			for _, a := range n.Attributes {
				s.write(" ", attributeName(a), `="`)
				s.escape(a.Val, true)
				s.write(`"`)
			}
			s.write(">")
			if void(n) {
				continue
			}
			s.stack = append(s.stack, step{end: "</" + name + ">"})
			s.inside(n)
		case dom.TextNode, dom.CDATASectionNode:
			if s.raw(n.Parent) {
				s.write(n.Data)
			} else {
				s.escape(n.Data, false)
			}
		case dom.CommentNode:
			s.write("<!--", n.Data, "-->")
		case dom.ProcessingInstructionNode:
			s.write("<?", n.Target, " ", n.Data, "?>")
		case dom.DoctypeNode:
			s.write("<!DOCTYPE ", n.Data, ">")
		}
	}
	return s.out.Flush()
}

// write relies on bufio to keep the first error for Flush.
func (s *serializer) write(parts ...string) {
	for _, p := range parts {
		s.out.WriteString(p)
	}
}

func (s *serializer) escape(v string, attribute bool) {
	special := "&<>\u00a0"
	if attribute {
		special = "&<>\"\u00a0"
	}
	for {
		i := strings.IndexAny(v, special)
		if i < 0 {
			s.write(v)
			return
		}
		s.write(v[:i])
		size := 1
		switch v[i] {
		case '&':
			s.write("&amp;")
		case '<':
			s.write("&lt;")
		case '>':
			s.write("&gt;")
		case '"':
			s.write("&quot;")
		default:
			s.write("&nbsp;")
			size = len("\u00a0")
		}
		v = v[i+size:]
	}
}

// raw reports whether the text of parent is written without escapes.
func (s *serializer) raw(parent *dom.Node) bool {
	if parent == nil || parent.Type != dom.ElementNode || parent.NamespaceURI != dom.HTML {
		return false
	}
	switch parent.Data {
	case "style", "script", "xmp", "iframe", "noembed", "noframes", "plaintext":
		return true
	case "noscript":
		return s.opts.Scripting
	}
	return false
}

func tagNameOf(n *dom.Node) string {
	switch n.NamespaceURI {
	case dom.HTML, dom.SVG, dom.MathML:
		return n.Data
	}
	if n.Prefix != "" {
		return n.Prefix + ":" + n.Data
	}
	return n.Data
}

func attributeName(a dom.Attribute) string {
	switch a.Namespace {
	case dom.XML:
		return "xml:" + a.Key
	case dom.XMLNS:
		if a.Key == "xmlns" {
			return a.Key
		}
		return "xmlns:" + a.Key
	case dom.XLink:
		return "xlink:" + a.Key
	}
	return a.Name()
}

// void reports whether n is written without contents or an end tag.
func void(n *dom.Node) bool {
	if n.Type != dom.ElementNode || n.NamespaceURI != dom.HTML {
		return false
	}
	switch n.Data {
	case "area", "base", "basefont", "bgsound", "br", "col", "embed", "frame", "hr", "img", "input", "keygen", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}
