package render

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// pdfLayoutBlock preserves column offsets by adding link markers at the end
// of each line. The converter emits only text and single-line anchors in pre.
func (b *builder) pdfLayoutBlock(n *html.Node) {
	b.push("  ", "  ")
	defer b.pop()
	var line strings.Builder
	var links []int
	emit := func() {
		plain := strings.ReplaceAll(strings.TrimRight(line.String(), " \t\r"), "\t", "    ")
		styled := b.style(plain, kCode)
		for _, number := range links {
			marker := RefMarker(number)
			plain += " " + marker
			styled += " " + b.style(marker, kRef)
		}
		b.emitRaw(plain, styled, links)
		line.Reset()
		links = links[:0]
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		value := textContent(child)
		if child.DataAtom == atom.A {
			href := b.resolve(attr(child, "href"))
			if href != "" {
				if b.opts.Org {
					value = orgLink(href, value)
				} else {
					links = append(links, b.linkNumber(href, value))
				}
			}
		}
		for part := range strings.SplitAfterSeq(value, "\n") {
			part, ends := strings.CutSuffix(part, "\n")
			line.WriteString(part)
			if ends {
				emit()
			}
		}
	}
	if line.Len() > 0 {
		emit()
	}
}
