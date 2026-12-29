package html

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
)

// dump writes the tree, contents of templates and shadow roots included,
// without recursion.
func dump(root *dom.Node) string {
	var b strings.Builder
	type item struct {
		n     *dom.Node
		depth int
		label string
	}
	stack := []item{{n: root}}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n := v.n
		fmt.Fprintf(&b, "%d %s%d %s:%s %q %v\n", v.depth, v.label, n.Type, n.NamespaceURI, n.Data, n.Target, n.Attributes)
		for c := n.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, item{c, v.depth + 1, ""})
		}
		if n.Content != nil {
			stack = append(stack, item{n.Content, v.depth + 1, "content "})
		}
		if n.Shadow != nil {
			stack = append(stack, item{n.Shadow, v.depth + 1, "shadow "})
		}
	}
	return b.String()
}

func parseChunks(data []byte, chunk int) (*dom.Document, error) {
	p := NewParser(Options{Scripting: true, DeclarativeShadowRoots: true})
	for i := 0; i < len(data); i += chunk {
		if err := p.resumeAll(p.Feed(data[i:min(i+chunk, len(data))])); err != nil {
			return nil, err
		}
	}
	return p.doc, p.resumeAll(p.Finish())
}

// count returns the number of nodes and the greatest depth below root.
func count(root *dom.Node, match func(*dom.Node) bool) (found, deepest int) {
	depth := 0
	for n := root.FirstChild; n != nil; {
		if match(n) {
			found++
		}
		deepest = max(deepest, depth+1)
		if n.FirstChild != nil {
			n, depth = n.FirstChild, depth+1
			continue
		}
		for n != root && n.NextSibling == nil {
			n, depth = n.Parent, depth-1
		}
		if n == root {
			break
		}
		n = n.NextSibling
	}
	return found, deepest
}

// Input past the depth limit gives a complete tree, no deeper than the limit.
func TestDeep(t *testing.T) {
	const n = 3000
	r := func(s string) string { return strings.Repeat(s, n) }
	for _, c := range []struct{ name, input, element string }{
		{"div", r("<div>") + "end", "div"},
		{"balanced", r("<div>") + r("</div>") + "<div>end", "div"},
		{"custom", r("<x-y>") + "end", "x-y"},
		{"formatting", r("<b><i>") + "end", "i"},
		{"distinct formatting", strings.Repeat("<b a=1><b a=2><b a=3><b a=4>", n/4) + "end", "b"},
		{"lists", r("<ul><li>") + "end", "li"},
		{"tables", r("<table><tr><td>") + "end", "td"},
		{"rows deep", r("<div>") + "<table>" + r("<tr><td>x") + "<br>end", "td"},
		{"cells below", "<table><td>" + r("<div>") + "</td><td>end", "div"},
		{"templates", r("<template><p>") + "end", "template"},
		{"applets", r("<object><b>") + "end", "object"},
		{"svg", "<svg>" + r("<g>") + "end", "g"},
		{"math", "<math>" + r("<mrow>") + "end", "mrow"},
		{"mixed", r("<svg><foreignObject><table><td><template><select><option>") + "end", "option"},
		{"shadow", r("<div><template shadowrootmode=open>") + "end", "div"},
		{"ruby", r("<ruby><rt><span>") + "end", "span"},
		{"heads", r("<div><template><head></head></template>") + "end", "div"},
	} {
		doc, err := parseChunks([]byte(c.input), 1<<20)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		tree := dump(doc)
		if !strings.Contains(tree, `end "" [`) {
			t.Errorf("%s: the last text is missing", c.name)
		}
		// Contents of templates and shadow roots start new trees.
		if c.name != "templates" && c.name != "mixed" && c.name != "shadow" {
			if _, deepest := count(doc, func(*dom.Node) bool { return false }); deepest > MaxDepth+2 {
				t.Errorf("%s: depth %d", c.name, deepest)
			}
			want := strings.Count(c.input, "<"+c.element+">")
			found, _ := count(doc, func(v *dom.Node) bool { return v.Type == dom.ElementNode && v.Data == c.element })
			if found < want && c.name != "cells below" && c.name != "rows deep" {
				t.Errorf("%s: %d %s elements, want %d", c.name, found, c.element, want)
			}
		}
		bytewise, err := parseChunks([]byte(c.input), 1)
		if err != nil || dump(bytewise) != tree {
			t.Errorf("%s: bytewise differs %v", c.name, err)
		}
	}
}

// Past the limit a new element is a sibling of the current one, and end tags
// still close what they should.
func TestDepthLimitSiblings(t *testing.T) {
	doc, err := parseChunks([]byte(strings.Repeat("<div>", 600)+strings.Repeat("</div>", 600)+"<p>after"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	p := doc.GetElementsByTagName("p").Item(0)
	if p == nil || p.Parent.Data != "body" {
		t.Fatalf("p is in %v", p.Parent.Data)
	}
	last := doc.GetElementsByTagName("div").Item(599)
	depth := 0
	for v := last; v != nil; v = v.Parent {
		depth++
	}
	if depth != MaxDepth+1 { // and the document
		t.Errorf("depth %d", depth-1)
	}
}

// Input built to make the parser go back over its stacks or lists. Eight times
// the input must not take much more than eight times as long.
func TestLinear(t *testing.T) {
	r := strings.Repeat
	repeat := func(prefix, unit string) func(int) string {
		return func(n int) string { return prefix + r(unit, max(1, (n-len(prefix))/len(unit))) }
	}
	numbered := func(format string) func(int) string {
		return func(n int) string {
			var b strings.Builder
			for i := 0; b.Len() < n; i++ {
				fmt.Fprintf(&b, format, i)
			}
			return b.String()
		}
	}
	attrs := func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			fmt.Fprintf(&b, " a%d", i)
		}
		return b.String()
	}
	cases := map[string]func(int) string{
		"body attributes":     numbered("<body a%d>"),
		"html attributes":     numbered("<html a%d>"),
		"one tag":             func(n int) string { return "<p" + attrs(n) + ">" },
		"duplicate attrs":     repeat("<p", " a"),
		"nesting":             repeat("", "<div>"),
		"unmatched p":         repeat(r("<div>", 600), "</p>"),
		"unmatched x":         repeat(r("<span>", 600), "</x>"),
		"dd":                  repeat(r("<dl><dd><div>", 200), "<dd>"),
		"li under spans":      repeat("<li>"+r("<span>", 600), "<li></li>"),
		"table cells":         repeat("", "<table><td>"),
		"templates":           repeat("", "<template>"),
		"objects":             repeat("", "<object>"),
		"end tags deep svg":   repeat("<svg>"+r("<g>", 600), "</x>"),
		"a in divs":           repeat("", "<a><div>"),
		"reopened formatting": repeat(numbered("<b a=%d>")(2000), "</p><p>x"),
		"big formatting":      func(n int) string { return "<b" + attrs(n/2) + "><p>" + r("</p><p>x", n/16) },
		"adoption of big":     func(n int) string { return "<b" + attrs(n/2) + ">" + r("<div></b>", n/18) },
		"document comments":   repeat("", "<!---->"),
		"nested selects":      repeat("", "<select><button><selectedcontent></selectedcontent></button><option><table><td>"),
	}
	small, large := 1<<15, 1<<18
	if raceEnabled {
		// The fixed prefixes have up to 3600 bytes. They must not be most of
		// the small input.
		small, large = 1<<13, 1<<15
	}
	for name, input := range cases {
		measure := func(n int) time.Duration {
			data := []byte(input(n))
			runtime.GC() // of the garbage of the case before
			best := time.Hour
			for i := 0; i < 3 && (i == 0 || best < time.Second); i++ {
				start := cpuTime()
				if _, err := parseChunks(data, 1<<15); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				best = min(best, cpuTime()-start)
			}
			return best
		}
		// A busy machine can slow one measurement, but not every attempt.
		for try := 1; ; try++ {
			a, b := measure(small), measure(large)
			if b <= 24*a+200*time.Millisecond {
				t.Logf("%-20s %v %v", name, a, b)
				break
			}
			if try == 4 || b > 20*time.Second {
				t.Errorf("%s: %v for %d bytes, %v for %d", name, a, small, b, large)
				break
			}
		}
	}
}

// Whole and chunked input give one tree, also past the limits.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"<!doctype html><p>a<b>b</p>c</b>", "<table><tr>x<td><template><p>", "<svg><foreignObject></svg>&amp<a a=1 a=2>",
		"<select><button><selectedcontent></selectedcontent></button><option><select>", "<div><template shadowrootmode=open><p></template>",
		"<template><table><b></div></p></td></table></template></body><body x>", "<frameset><frame></html><!--", "<script><!--<script></script></script>\r\n",
	} {
		f.Add([]byte(s), uint8(1), uint16(0))
		f.Add([]byte(s), uint8(7), uint16(MaxDepth-2))
	}
	f.Fuzz(func(t *testing.T, data []byte, chunk uint8, deep uint16) {
		if len(data) > 4096 {
			return
		}
		units := []string{"<div>", "<b>", "<table><td>", "<template>", "<object><i>", "<svg><g>", "<li><span>"}
		unit := units[int(chunk)%len(units)]
		input := append([]byte(strings.Repeat(unit, int(deep%600))), data...)
		whole, err := parseChunks(input, len(input)+1)
		if err != nil {
			t.Fatal(err)
		}
		parts, err := parseChunks(input, int(chunk%16)+1)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := dump(whole), dump(parts); a != b {
			t.Fatalf("chunked input differs\n%s\n%s", a, b)
		}
		var out strings.Builder
		if err := Serialize(&out, whole, SerializeOptions{Scripting: true, SerializableShadowRoots: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := parseChunks([]byte(out.String()), out.Len()+1); err != nil {
			t.Fatal(err)
		}
	})
}

// Text is in the tree as soon as it is parsed, and a script may change it.
func TestTextBetweenChunks(t *testing.T) {
	p := NewParser(Options{})
	feed := func(s, want string) *dom.Node {
		t.Helper()
		if _, err := p.Feed([]byte(s)); err != nil {
			t.Fatal(err)
		}
		n := p.Document().GetElementsByTagName("p").Item(0).FirstChild
		if n.Data != want {
			t.Errorf("after %q: %q, want %q", s, n.Data, want)
		}
		return n
	}
	feed("<p>a</x>", "a")
	n := feed("b</x>", "ab")
	n.SetTextContent("changed ")
	feed("c</x>", "changed c")
}
