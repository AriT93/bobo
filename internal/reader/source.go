package reader

import (
	"strings"

	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.turetzky.org/bobo/bobo/internal/render"
)

// captureAttr is the attribute the browser adds to anchors while capturing.
// It is not part of the page, so the source view leaves it out.
const captureAttr = "data-bobo-link-label"

// sourceDoc parses the captured HTML again, so the source does not show
// changes that rendering made to p.doc.
func (p *Parsed) sourceDoc() *html.Node {
	doc, err := html.Parse(strings.NewReader(p.raw))
	if err != nil {
		return p.doc
	}
	var strip func(*html.Node)
	strip = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			attrs := n.Attr[:0]
			for _, a := range n.Attr {
				if a.Key != captureAttr {
					attrs = append(attrs, a)
				}
			}
			n.Attr = attrs
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			strip(c)
		}
	}
	strip(doc)
	return doc
}

func outerHTML(n *html.Node) string {
	var sb strings.Builder
	_ = html.Render(&sb, n)
	return sb.String()
}

// Source returns the captured DOM (after scripts, before Readability) as
// HTML, ending in a newline. It is not sanitized.
func (p *Parsed) Source() string {
	return outerHTML(p.sourceDoc()) + "\n"
}

// SourceSelect returns the outerHTML of each element matching sel, in
// document order, one match per line, or "" when nothing matches. A match
// inside another match is already part of the outer one and is skipped.
func (p *Parsed) SourceSelect(sel Selector) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && sel.sel.Match(n) {
			sb.WriteString(outerHTML(n) + "\n")
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(p.sourceDoc())
	return sb.String()
}

// RenderSource renders the captured DOM as plain text lines for the TUI
// source view: sanitized, tabs expanded, and wrapped at width. It has no
// links, so link numbers do not apply.
func (p *Parsed) RenderSource(mode Mode, width int) *Result {
	if width < 1 {
		width = 1
	}
	src := strings.TrimRight(render.Sanitize(p.Source()), "\n")
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\t", "    ")
	var lines []string
	for _, l := range strings.Split(src, "\n") {
		lines = append(lines, wrapRunes(l, width)...)
	}
	return &Result{Doc: &render.Doc{Lines: lines, Plain: lines}, Title: firstNonEmpty(p.title, docTitle(p.doc)),
		Mode: mode, Pagination: p.pagination, parsed: p}
}

// RenderRawSource formats response bytes as source without parsing or
// serializing the markup first.
func RenderRawSource(source string, mode Mode, width int, title string) *Result {
	if width < 1 {
		width = 1
	}
	source = strings.TrimRight(render.Sanitize(source), "\n")
	source = strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\t", "    ")
	var lines []string
	for _, line := range strings.Split(source, "\n") {
		lines = append(lines, wrapRunes(line, width)...)
	}
	return &Result{Doc: &render.Doc{Lines: lines, Plain: lines}, Title: render.Sanitize(title), Mode: mode}
}

// breakAt returns the last index in the second half of cur where ok holds,
// or 0.
func breakAt(cur []rune, ok func(int) bool) int {
	for i := len(cur) - 1; i > len(cur)/2; i-- {
		if ok(i) {
			return i
		}
	}
	return 0
}

// wrapRunes cuts s into pieces of at most width display cells. It breaks
// before a tag, else after a space, when one falls in the second half of the
// piece, so tags and attributes stay whole for search, and mid-word
// otherwise.
func wrapRunes(s string, width int) []string {
	var out []string
	var cur []rune
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > width && w > 0 {
			cut := breakAt(cur, func(i int) bool { return cur[i] == '<' })
			if cut == 0 {
				cut = breakAt(cur, func(i int) bool { return cur[i-1] == ' ' })
			}
			if cut == 0 {
				cut = len(cur)
			}
			out = append(out, string(cur[:cut]))
			cur = append([]rune(nil), cur[cut:]...)
			w = runewidth.StringWidth(string(cur))
		}
		cur = append(cur, r)
		w += rw
	}
	return append(out, string(cur))
}
