package wpt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
)

// runEngine parses one test with engine/html, whole and one byte at a time,
// which must give the same tree. It runs the scripts of the scripted_ files.
func runEngine(file string, t datTest) (got string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("parser panic: %v", p)
		}
	}()
	scripted := strings.HasPrefix(file, "scripted_")
	got, err = parseEngine(t, false, scripted)
	if err != nil {
		return "", err
	}
	bytewise, err := parseEngine(t, true, scripted)
	if err == nil && bytewise != got {
		err = fmt.Errorf("fed one byte at a time: got %q, whole %q", bytewise, got)
	}
	return got, err
}

func parseEngine(t datTest, bytewise, scripted bool) (string, error) {
	opts := html.Options{Scripting: t.scripting}
	p := html.NewParser(opts)
	if t.context != "" {
		ns, name := dom.HTML, t.context
		if prefix, local, ok := strings.Cut(t.context, " "); ok {
			name = local
			if prefix == "svg" {
				ns = dom.SVG
			} else {
				ns = dom.MathML
			}
		}
		context, err := dom.NewDocument().CreateElementNS(ns, name)
		if err != nil {
			return "", err
		}
		p, err = html.NewFragmentParser(context, opts)
		if err != nil {
			return "", err
		}
	}
	resume := func(status html.Status, err error) error {
		for status == html.Paused && err == nil {
			if scripted {
				if err := fixtureScript(p); err != nil {
					return err
				}
			}
			status, err = p.Resume()
		}
		return err
	}
	if bytewise {
		for i := range len(t.data) {
			if err := resume(p.Feed([]byte(t.data[i : i+1]))); err != nil {
				return "", err
			}
		}
	} else if err := resume(p.Feed([]byte(t.data))); err != nil {
		return "", err
	}
	if err := resume(p.Finish()); err != nil {
		return "", err
	}
	root := p.Document()
	if t.context != "" {
		root = p.Fragment()
	}
	return dumpEngine(root), nil
}

func dumpEngine(root *dom.Node) string {
	var b strings.Builder
	type item struct {
		node  *dom.Node
		depth int
	}
	var stack []item
	push := func(n *dom.Node, depth int) {
		for c := n.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, item{c, depth})
		}
	}
	push(root, 0)
	names := map[string]string{dom.SVG: "svg ", dom.MathML: "math ", dom.XML: "xml ", dom.XMLNS: "xmlns ", dom.XLink: "xlink "}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n, depth := v.node, v.depth
		line := func(s string) { b.WriteString("| " + strings.Repeat("  ", depth) + s + "\n") }
		switch n.Type {
		case dom.ElementNode:
			line("<" + names[n.NamespaceURI] + n.Data + ">")
			depth++
			var attrs []string
			for _, a := range n.Attributes {
				attrs = append(attrs, names[a.Namespace]+a.Key+"=\""+a.Val+"\"")
			}
			slices.Sort(attrs)
			for _, a := range attrs {
				line(a)
			}
			if n.Content != nil {
				line("content")
				depth++
				n = n.Content
			}
			push(n, depth)
		case dom.TextNode:
			line("\"" + n.Data + "\"")
		case dom.CommentNode:
			line("<!-- " + n.Data + " -->")
		case dom.ProcessingInstructionNode:
			line("<?" + n.Target + " " + n.Data + "?>")
		case dom.DoctypeNode:
			s := "<!DOCTYPE " + n.Data
			public, _ := n.GetAttribute("public")
			system, _ := n.GetAttribute("system")
			if public != "" || system != "" {
				s += " \"" + public + "\" \"" + system + "\""
			}
			line(s + ">")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
