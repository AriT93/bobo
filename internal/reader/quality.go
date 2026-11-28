package reader

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Reject clearly unrelated candidates, but don't require a title when the
// document supplies no useful words. An h1 is usually more specific than the
// browser title, which often includes branding.
func (p *Parsed) plausibleArticle(n *html.Node, text string) bool {
	if mostlyShortItems(n) {
		return false
	}
	title := firstNonEmpty(nodeText(find(p.doc, atom.H1)), p.title, docTitle(p.doc))
	site := ""
	walk(p.doc, func(n *html.Node) {
		if n.DataAtom == atom.Meta && attr(n, "property") == "og:site_name" {
			site = attr(n, "content")
		}
	})
	for _, sep := range []string{" | ", " - ", " – ", " — "} {
		if i := strings.Index(title, sep); i >= 0 {
			title = title[:i]
		}
	}
	ignore := words("a an and are as at be by for from how in is it of on or that the this to was were what when where which who why with you your " + site)
	candidate := words(text)
	significant := 0
	for word := range words(title) {
		if ignore[word] || utf8.RuneCountInString(word) < 3 {
			continue
		}
		significant++
		if candidate[word] {
			return true
		}
	}
	return significant == 0
}

func words(s string) map[string]bool {
	out := make(map[string]bool)
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		out[w] = true
	}
	return out
}

func mostlyShortItems(n *html.Node) bool {
	total := utf8.RuneCountInString(nodeText(n))
	short, count := 0, 0
	walk(n, func(n *html.Node) {
		if n.DataAtom != atom.Li {
			return
		}
		// Count only leaf items, so nested lists aren't counted twice.
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if find(c, atom.Li) != nil {
				return
			}
		}
		size := utf8.RuneCountInString(nodeText(n))
		if size > 0 && size <= 160 {
			short += size
			count++
		}
	})
	return count >= 3 && short*2 > total
}

func walk(n *html.Node, visit func(*html.Node)) {
	if n == nil {
		return
	}
	visit(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n == nil || n.DataAtom == atom.Script || n.DataAtom == atom.Style {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
