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
var githubCommentSelector = cascadia.MustCompile(`.timeline-comment.js-comment`)
var commentBodySelector = cascadia.MustCompile(`.comment-body`)
var commentHeaderSelector = cascadia.MustCompile(`.timeline-comment-header-text`)
var commentAuthorSelector = cascadia.MustCompile(`.timeline-comment-header-text [data-hovercard-type="user"]`)
var commentDateSelector = cascadia.MustCompile(`.timeline-comment-header-text relative-time, .timeline-comment-header-text .js-timestamp`)

// posts prefers repeated substantive containers, not link cards or a single
// article with a few tiny comments.
func (p *Parsed) extractPosts() *html.Node {
	if comments := repeatedCommentContainers(p.doc); len(comments) >= 3 {
		return renderCommentPosts(comments)
	}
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

// repeatedCommentContainers finds comments below the main content even when
// their wrappers are nested under different parents. GitHub uses a separate
// class set for nested discussion replies, so its containers are collected as
// one ordered set before the generic same-class rule is applied.
func repeatedCommentContainers(doc *html.Node) []*html.Node {
	main := find(doc, atom.Main)
	if main == nil {
		main = find(doc, atom.Body)
	}
	if main == nil {
		main = doc
	}
	var github []*html.Node
	walk(main, func(n *html.Node) {
		if githubCommentSelector.Match(n) && cascadia.Query(n, commentBodySelector) != nil {
			github = append(github, n)
		}
	})
	if len(github) >= 3 {
		return github
	}

	type candidate struct {
		n   *html.Node
		key string
	}
	var candidates []candidate
	counts := map[string]int{}
	walk(main, func(n *html.Node) {
		if n.Type != html.ElementNode || (n.DataAtom != atom.Div && n.DataAtom != atom.Section && n.DataAtom != atom.Article) {
			return
		}
		classes := strings.Fields(attr(n, "class"))
		if len(classes) == 0 {
			return
		}
		body := cascadia.Query(n, commentBodySelector)
		if body == nil || utf8.RuneCountInString(nodeText(body)) < 20 || nodeDepth(body)-nodeDepth(n) > 5 {
			return
		}
		sort.Strings(classes)
		key := strings.Join(classes, " ")
		candidates = append(candidates, candidate{n: n, key: key})
		counts[key]++
	})
	var comments []*html.Node
	for _, c := range candidates {
		if counts[c.key] >= 3 {
			comments = append(comments, c.n)
		}
	}
	return comments
}

func renderCommentPosts(comments []*html.Node) *html.Node {
	root := element(atom.Div)
	for i, n := range comments {
		if i > 0 {
			root.AppendChild(element(atom.Hr))
		}
		nested := hasClassName(n, "nested-discussion-timeline-comment")
		post := element(atom.Div)
		if nested {
			post = element(atom.Blockquote)
		}
		header := commentHeaderText(n)
		var nestedBody *html.Node
		if nested {
			nestedBody = element(atom.P)
			if header != "" {
				bold := element(atom.Strong)
				bold.AppendChild(&html.Node{Type: html.TextNode, Data: header})
				nestedBody.AppendChild(bold)
				nestedBody.AppendChild(element(atom.Br))
			}
			post.AppendChild(nestedBody)
		} else if header != "" {
			line := element(atom.H4)
			line.AppendChild(&html.Node{Type: html.TextNode, Data: header})
			post.AppendChild(line)
		}
		if body := cascadia.Query(n, commentBodySelector); body != nil {
			if nested {
				appendCommentBodyInline(nestedBody, body)
			} else {
				for child := body.FirstChild; child != nil; child = child.NextSibling {
					post.AppendChild(copyNode(child))
				}
			}
		} else {
			post.AppendChild(copyNode(n))
		}
		root.AppendChild(post)
	}
	return root
}

func commentHeaderText(n *html.Node) string {
	author, date := "", ""
	if header := cascadia.Query(n, commentHeaderSelector); header != nil {
		author = strings.TrimSpace(nodeText(cascadia.Query(header, commentAuthorSelector)))
		date = strings.TrimSpace(nodeText(cascadia.Query(header, commentDateSelector)))
	}
	if author == "" {
		author = strings.TrimSpace(nodeText(cascadia.Query(n, authorSelector)))
	}
	if date == "" {
		date = strings.TrimSpace(nodeText(cascadia.Query(n, dateSelector)))
	}
	return strings.Trim(strings.Join([]string{author, date}, " · "), " ·")
}

func appendCommentBodyInline(dst, body *html.Node) {
	haveText := false
	var walkInline func(*html.Node)
	walkInline = func(n *html.Node) {
		if n.Type == html.TextNode {
			dst.AppendChild(&html.Node{Type: html.TextNode, Data: n.Data})
			haveText = haveText || strings.TrimSpace(n.Data) != ""
			return
		}
		if n.Type != html.ElementNode || !commentBlockElement(n.DataAtom) {
			dst.AppendChild(copyNode(n))
			haveText = haveText || strings.TrimSpace(nodeText(n)) != ""
			return
		}
		if haveText && strings.TrimSpace(nodeText(n)) != "" {
			dst.AppendChild(element(atom.Br))
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walkInline(child)
		}
	}
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		walkInline(child)
	}
}

func commentBlockElement(a atom.Atom) bool {
	switch a {
	case atom.Div, atom.P, atom.Blockquote, atom.Ul, atom.Ol, atom.Li, atom.Pre, atom.Table, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return true
	default:
		return false
	}
}

func hasClassName(n *html.Node, name string) bool {
	for _, class := range strings.Fields(attr(n, "class")) {
		if class == name {
			return true
		}
	}
	return false
}

func nodeDepth(n *html.Node) int {
	depth := 0
	for ; n != nil; n = n.Parent {
		depth++
	}
	return depth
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
