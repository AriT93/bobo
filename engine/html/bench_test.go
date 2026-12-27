package html

import (
	"fmt"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

// page is about 1 MB of ordinary markup.
func page() string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html lang=en><head><meta charset=utf-8><title>Bench</title><style>p { margin: 0 }</style></head><body>")
	for i := 0; b.Len() < 1<<20; i++ {
		fmt.Fprintf(&b, `<div class="item n%d" id=i%d><h2>Section %d &amp; more</h2><p>Some <b>bold</b> and <a href="/x?a=1&amp;b=2">linked</a> text that goes on for a while.<ul><li>one<li>two</ul><table><tr><td>%d<td>cell</table><!-- note --></div>`+"\n", i, i, i, i)
	}
	return b.String()
}

func BenchmarkParse(b *testing.B) {
	input := page()
	for _, c := range []struct {
		name  string
		parse func() error
	}{
		{"engine", func() error { _, err := Parse(strings.NewReader(input), Options{Scripting: true}); return err }},
		{"x-net-html", func() error { _, err := xhtml.Parse(strings.NewReader(input)); return err }},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(input)))
			b.ReportAllocs()
			for b.Loop() {
				if err := c.parse(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
