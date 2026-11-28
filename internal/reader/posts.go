package reader

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var postSelector = cascadia.MustCompile(`article, [itemprop~="text"], [itemtype*="Comment"], [data-role="commentContent"]`)
var authorSelector = cascadia.MustCompile(`[itemprop~="author"], .author, .username, .post-author`)
var dateSelector = cascadia.MustCompile(`time, [itemprop~="datePublished"], .date, .postdate`)

// posts prefers repeated substantive containers, not link cards or a single
// article with a few tiny comments. The generic sibling fallback additionally
// requires that the containers hold most of the page's text.
func (p *Parsed) extractPosts() *html.Node {
	var explicit []*html.Node
	walk(p.doc, func(n *html.Node) {
		if postSelector.Match(n) && postContent(n) {
			explicit = append(explicit, n)
		}
	})
	// Prefer outer containers so nested microdata does not duplicate a post.
	var nodes []*html.Node
	for _, n := range explicit {
		covered := false
		for _, parent := range nodes {
			if within(n, parent) {
				covered = true
				break
			}
		}
		if !covered {
			nodes = append(nodes, n)
		}
	}
	if !balancedPosts(nodes, 2) {
		nodes = nil
	}
	if len(nodes) == 0 {
		best := 0
		total := utf8.RuneCountInString(nodeText(find(p.doc, atom.Body)))
		walk(p.doc, func(parent *html.Node) {
			groups := map[string][]*html.Node{}
			for n := parent.FirstChild; n != nil; n = n.NextSibling {
				classes := strings.Fields(attr(n, "class"))
				// Paragraphs, table cells and inline spans are not post containers.
				if len(classes) == 0 || (n.DataAtom != atom.Div && n.DataAtom != atom.Section && n.DataAtom != atom.Article) || !postContent(n) {
					continue
				}
				for _, class := range classes {
					key := n.Data + " " + class
					groups[key] = append(groups[key], n)
				}
			}
			keys := make([]string, 0, len(groups))
			for key := range groups {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				group := groups[key]
				if !balancedPosts(group, 3) {
					continue
				}
				size := 0
				for _, n := range group {
					size += utf8.RuneCountInString(nodeText(n))
				}
				if size*2 > total && size > best {
					best = size
					nodes = group
				}
			}
		})
	}
	if len(nodes) == 0 {
		return nil
	}
	root := element(atom.Div)
	for i, n := range nodes {
		if i > 0 {
			root.AppendChild(element(atom.Hr))
		}
		// Microdata often marks only the body. Look in the nearest enclosing
		// single-post container for author/date siblings, never across posts.
		scope := n
		for depth := 0; depth < 3 && scope.Parent != nil && scope.Parent.DataAtom != atom.Body; depth++ {
			parent := scope.Parent
			shared := false
			for _, other := range nodes {
				if other != n && within(other, parent) {
					shared = true
					break
				}
			}
			if shared {
				break
			}
			scope = parent
		}
		for _, selector := range []cascadia.Selector{authorSelector, dateSelector} {
			meta := cascadia.Query(scope, selector)
			if meta != nil && (!within(meta, n) || nodeText(meta) == "") {
				label := nodeText(meta)
				if label == "" {
					label = firstNonEmpty(attr(meta, "content"), attr(meta, "datetime"))
				}
				if label != "" {
					header := element(atom.P)
					header.AppendChild(&html.Node{Type: html.TextNode, Data: label})
					root.AppendChild(header)
				}
			}
		}
		root.AppendChild(copyNode(n))
	}
	return root
}

func balancedPosts(nodes []*html.Node, minimum int) bool {
	if len(nodes) < minimum {
		return false
	}
	total, largest := 0, 0
	for _, n := range nodes {
		size := utf8.RuneCountInString(nodeText(n))
		total += size
		largest = max(largest, size)
	}
	return total >= minArticleRunes && largest*5 <= total*4
}

func postContent(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for a := n; a != nil; a = a.Parent {
		if a.DataAtom == atom.Nav || a.DataAtom == atom.Aside || a.DataAtom == atom.Footer || a.DataAtom == atom.Header || hasAttr(a, "hidden") || attr(a, "aria-hidden") == "true" {
			return false
		}
	}
	size := utf8.RuneCountInString(nodeText(n))
	if size == 0 || mostlyShortItems(n) {
		return false
	}
	links := 0
	walk(n, func(c *html.Node) {
		if c.DataAtom == atom.A {
			links += utf8.RuneCountInString(nodeText(c))
		}
	})
	return links*2 < size
}

func within(n, ancestor *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == ancestor {
			return true
		}
	}
	return false
}

func element(a atom.Atom) *html.Node {
	return &html.Node{Type: html.ElementNode, DataAtom: a, Data: a.String()}
}

func copyNode(n *html.Node) *html.Node {
	c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: append([]html.Attribute(nil), n.Attr...)}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		c.AppendChild(copyNode(child))
	}
	return c
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}
