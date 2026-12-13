package reader

import (
	"regexp"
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
	if p.declaresArticle() || p.hasHeadedArticle() {
		return true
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

// declaresArticle reports whether the page says it is an article: og:type
// article, an article:published_time meta, or JSON-LD of an article type.
func (p *Parsed) declaresArticle() bool {
	found := false
	walk(p.doc, func(n *html.Node) {
		if found || n.Type != html.ElementNode {
			return
		}
		switch n.DataAtom {
		case atom.Meta:
			prop := attr(n, "property")
			if prop == "" {
				prop = attr(n, "name")
			}
			switch strings.ToLower(prop) {
			case "og:type":
				found = strings.EqualFold(strings.TrimSpace(attr(n, "content")), "article")
			case "article:published_time":
				found = strings.TrimSpace(attr(n, "content")) != ""
			}
		case atom.Script:
			if strings.EqualFold(attr(n, "type"), "application/ld+json") && n.FirstChild != nil {
				found = jsonLDArticle.MatchString(n.FirstChild.Data)
			}
		}
	})
	return found
}

var jsonLDArticle = regexp.MustCompile(`"@type"\s*:\s*(\[[^\]]*)?"(Article|BlogPosting|NewsArticle|TechArticle|ScholarlyArticle|Report)"`)

// hasHeadedArticle reports whether the page has exactly one <article> and
// it carries its own <h1>: a post with a headline, as opposed to a bare
// <article> wrapper on an index or results page. Readability drops a headline
// that repeats the title, so the check looks at the original document.
func (p *Parsed) hasHeadedArticle() bool {
	var article *html.Node
	count := 0
	walk(p.doc, func(c *html.Node) {
		if c.DataAtom == atom.Article {
			count++
			article = c
		}
	})
	return count == 1 && find(article, atom.H1) != nil
}

// narrowToLandmark trims site chrome from an extracted node. When the node
// holds exactly one <main> (or else exactly one <article>) and also a
// <header>, <nav> or <footer> outside it, only that landmark is kept, so
// navigation text does not leak into short pages. A node that is itself the
// landmark, or has several articles (an index), is left alone.
func narrowToLandmark(n *html.Node) *html.Node {
	for _, a := range []atom.Atom{atom.Main, atom.Article} {
		var found []*html.Node
		walk(n, func(c *html.Node) {
			if c != n && c.DataAtom == a {
				found = append(found, c)
			}
		})
		if len(found) != 1 {
			continue
		}
		target := found[0]
		if !hasChromeOutside(n, target) {
			return n
		}
		if utf8.RuneCountInString(nodeText(target)) < minDeclaredArticleRunes {
			return n
		}
		return target
	}
	return n
}

func hasChromeOutside(root, keep *html.Node) bool {
	chrome := false
	var visit func(*html.Node)
	visit = func(c *html.Node) {
		if c == keep || chrome {
			return
		}
		switch c.DataAtom {
		case atom.Header, atom.Nav, atom.Footer:
			chrome = true
			return
		}
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			visit(ch)
		}
	}
	visit(root)
	return chrome
}
