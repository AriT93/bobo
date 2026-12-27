package html

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/dom"
)

func inner(t *testing.T, n *dom.Node, opts SerializeOptions) string {
	t.Helper()
	var b strings.Builder
	if err := Serialize(&b, n, opts); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestSerialize(t *testing.T) {
	doc := dom.NewDocument()
	div, _ := doc.CreateElement("div")
	child := func(n *dom.Node) *dom.Node {
		if err := div.AppendChild(n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	element := func(ns, name string) *dom.Node {
		e, err := doc.CreateElementNS(ns, name)
		if err != nil {
			t.Fatal(err)
		}
		return child(e)
	}
	text := "a<b>&\u00a0\"c"
	child(doc.CreateTextNode(text))
	child(doc.CreateComment("x"))
	pi, _ := doc.CreateProcessingInstruction("p", "d")
	child(pi)
	br := element(dom.HTML, "br")
	br.SetAttribute("title", text)
	br.AppendChild(doc.CreateTextNode("never shown"))
	for _, name := range []string{"style", "noscript"} {
		element(dom.HTML, name).AppendChild(doc.CreateTextNode("<&>"))
	}
	svg := element(dom.SVG, "svg")
	svg.SetAttributeNS(dom.XLink, "xlink:href", "u")
	svg.SetAttributeNS(dom.XMLNS, "xmlns", "v")
	svg.SetAttributeNS(dom.XMLNS, "xmlns:a", "w")
	svg.SetAttributeNS(dom.XML, "xml:lang", "en")
	svg.SetAttributeNS("urn:x", "p:q", "r")
	element("urn:x", "p:e")
	element(dom.HTML, "template").Content.AppendChild(doc.CreateTextNode("t<"))

	want := `a&lt;b&gt;&amp;&nbsp;"c<!--x--><?p d?><br title="a&lt;b&gt;&amp;&nbsp;&quot;c">` +
		`<style><&></style><noscript><&></noscript>` +
		`<svg xlink:href="u" xmlns="v" xmlns:a="w" xml:lang="en" p:q="r"></svg><p:e></p:e><template>t&lt;</template>`
	if got := inner(t, div, SerializeOptions{Scripting: true}); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := inner(t, div, SerializeOptions{}); !strings.Contains(got, "<noscript>&lt;&amp;&gt;</noscript>") {
		t.Error("noscript without scripting:", got)
	}
	if got := inner(t, br, SerializeOptions{}); got != "" {
		t.Errorf("inside a void element: %q", got)
	}
	var b strings.Builder
	SerializeOuter(&b, div.FirstChild, SerializeOptions{})
	if b.String() != `a&lt;b&gt;&amp;&nbsp;"c` {
		t.Errorf("outer text %q", b.String())
	}
	b.Reset()
	SerializeOuter(&b, br, SerializeOptions{})
	if !strings.HasPrefix(b.String(), "<br title=") || strings.Contains(b.String(), "</br>") {
		t.Errorf("outer br %q", b.String())
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestSerializeShadowRoots(t *testing.T) {
	doc := dom.NewDocument()
	host, _ := doc.CreateElement("div")
	host.AppendChild(doc.CreateTextNode("light"))
	root, _ := host.AttachShadow("closed")
	root.AppendChild(doc.CreateTextNode("dark"))
	check := func(opts SerializeOptions, want string) {
		t.Helper()
		if got := inner(t, host, opts); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	check(SerializeOptions{}, "light")
	check(SerializeOptions{SerializableShadowRoots: true}, "light")
	listed := SerializeOptions{ShadowRoots: []*dom.ShadowRoot{root}}
	check(listed, `<template shadowrootmode="closed">dark</template>light`)
	root.Serializable, root.Clonable, root.DelegatesFocus = true, true, true
	check(SerializeOptions{SerializableShadowRoots: true},
		`<template shadowrootmode="closed" shadowrootdelegatesfocus="" shadowrootserializable="" shadowrootclonable="">dark</template>light`)
	if err := Serialize(failing{}, host, listed); !errors.Is(err, io.ErrShortWrite) {
		t.Error("write error lost:", err)
	}
}

// Trees that HTML can express read back the same.
func TestRoundTrip(t *testing.T) {
	opts := Options{Scripting: true, DeclarativeShadowRoots: true}
	for _, input := range []string{
		"<!DOCTYPE html><title>a&amp;b</title><p class=x>one<br>two</p><!-- c --><?pi data?>",
		"<table><caption>c</caption><colgroup><col></colgroup><tbody><tr><td>1</td></tr></tbody></table>",
		"<ul><li>a<li>b</ul><dl><dt>t<dd>d</dl><h1>h</h1><select><optgroup><option>o</select>",
		"<svg viewBox='0 0 1 1'><foreignObject><p xml:lang=en>x</p></foreignObject><a xlink:href=u></a></svg><math><mi>x</mi></math>",
		"<script>if (a<b && c) {}</script><style>a>b{}</style><textarea>&lt;/textarea></textarea><iframe><x></iframe>",
		"<template><tr><td>x</td></tr></template><a href='?a=1&amp;b=\"2\"'>&nbsp;</a>",
		"<div><template shadowrootmode=open shadowrootserializable><slot></slot></template><span>light</span></div>",
		"<frameset><frame></frameset>",
	} {
		first, err := Parse(strings.NewReader(input), opts)
		if err != nil {
			t.Fatal(err)
		}
		written := inner(t, first, SerializeOptions{Scripting: true, SerializableShadowRoots: true})
		second, err := Parse(strings.NewReader(written), opts)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := dump(first), dump(second); a != b {
			t.Errorf("%q wrote %q\nfirst  %s\nsecond %s", input, written, a, b)
		}
	}
}

func TestSerializeDeep(t *testing.T) {
	doc := dom.NewDocument()
	top, _ := doc.CreateElement("div")
	v := top
	for range 100_000 {
		e, _ := doc.CreateElement("b")
		v.AppendChild(e)
		v = e
	}
	if got := inner(t, top, SerializeOptions{}); len(got) != 100_000*len("<b></b>") {
		t.Error("length", len(got))
	}
}
