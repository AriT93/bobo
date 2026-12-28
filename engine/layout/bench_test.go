package layout

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// page builds a page of articles with headings, paragraphs, lists and tables,
// of about size bytes.
func page(size int) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><style>
body{font:14px/1.4 sans-serif;margin:0} nav{display:flex;gap:8px;flex-wrap:wrap} article{max-width:700px;margin:0 auto;padding:10px;border-bottom:1px solid}
article > h2{margin:.5em 0} .side{float:right;width:200px;margin:0 0 8px 8px} table{border-collapse:collapse;width:100%} td,th{border:1px solid;padding:2px 6px}
ul li a:hover{color:red} .meta span+span::before{content:" - "} .row{display:flex}.row>*{flex:1} .post.wide{padding:20px}</style><body>
<nav><a href=#>Home</a><a href=#>News</a><a href=#>About</a></nav>`)
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, `<article id=a%d class="post"><h2>Article number %d about layout</h2><div class=meta><span>Author</span><span>2026-01-02</span></div>
<div class=side><p>A side note with <em>emphasis</em> and a <a href=#x>link</a>.</p></div>
<p>The quick brown fox jumps over the lazy dog. Pack my box with five dozen liquor jugs, and then <strong>read the <code>code</code></strong> again. How vexingly quick daft zebras jump!</p>
<ul><li>First item with a <a href=#1>link</a><li>Second item<ul><li>Nested item one<li>Nested item two</ul><li>Third item</ul>
<table><thead><tr><th>Name<th>Count<th>Notes<tbody><tr><td>alpha<td>12<td>some longer text in a cell<tr><td>beta<td>3<td>short</table>
<div class=row><div>one column of text here</div><div>another column of text there</div></div></article>`, i, i)
	}
	return b.String()
}

func BenchmarkLayout(b *testing.B) {
	for _, size := range []int{100 << 10, 1 << 20} {
		doc := parse(b, page(size))
		body := byTag(doc, "body")
		name := fmt.Sprintf("%dKB", size>>10)
		b.Run(name+"/first", func(b *testing.B) {
			b.ReportAllocs()
			var v *View
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			for b.Loop() {
				v = NewView(doc, Options{})
				if _, err := v.BoundingClientRect(body); err != nil {
					b.Fatal(err)
				}
			}
			runtime.GC()
			runtime.ReadMemStats(&after)
			b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), "MB-kept")
			runtime.KeepAlive(v)
		})
		v := NewView(doc, Options{})
		if _, err := v.BoundingClientRect(body); err != nil {
			b.Fatal(err)
		}
		b.Run(name+"/again", func(b *testing.B) {
			for b.Loop() {
				v.BoundingClientRect(body)
			}
		})
		// Each changes one thing and reads the size of an element.
		el := byID(doc, "a0")
		text := byTag(doc, "code").FirstChild
		for _, change := range []struct {
			name string
			f    func(i int)
		}{
			{"attribute", func(i int) { el.SetAttribute("data-n", fmt.Sprint(i)) }},
			{"class", func(i int) { el.SetAttribute("class", []string{"post", "post wide"}[i%2]) }},
			{"text", func(i int) { text.Data = fmt.Sprint(i); text.Changed() }},
			{"insert", func(i int) {
				if i%2 == 0 {
					el.InsertBefore(doc.CreateTextNode("new text"), el.FirstChild)
				} else {
					el.RemoveChild(el.FirstChild)
				}
			}},
			{"state", func(int) { el.Changed() }}, // matches every element again
			{"bodyFont", func(i int) { body.SetAttribute("style", []string{"", "font-size:15px"}[i%2]) }},
		} {
			b.Run(name+"/"+change.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					change.f(i)
					v.BoundingClientRect(el)
				}
			})
		}
		b.Run(name+"/hit", func(b *testing.B) {
			v.ElementFromPoint(100, 100)
			for b.Loop() {
				v.ElementFromPoint(100, 100)
			}
		})
		b.Run(name+"/innerText", func(b *testing.B) {
			for b.Loop() {
				v.InnerText(body)
			}
		})
	}
}

func BenchmarkGridCards(b *testing.B) {
	doc := parse(b, `<!doctype html><style>main{display:grid;grid-template-columns:repeat(auto-fill,minmax(130px,1fr));gap:8px}article{padding:6px}</style><main>`+strings.Repeat(`<article><strong>Card</strong><p>Details</p></article>`, 1000)+`</main>`)
	main := byTag(doc, "main")
	b.ReportAllocs()
	for b.Loop() {
		v := NewView(doc, Options{})
		if _, err := v.BoundingClientRect(main); err != nil {
			b.Fatal(err)
		}
	}
}
