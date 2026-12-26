package httpengine

import (
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/url"
)

// elements calls f for each element under n in document order, without
// entering templates. f returns false to skip an element's children.
func elements(n *html.Node, f func(*html.Node) bool) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && f(c) && c.DataAtom != atom.Template {
			elements(c, f)
		}
	}
}

func lookup(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func attr(n *html.Node, key string) string {
	v, _ := lookup(n, key)
	return v
}

func has(n *html.Node, key string) bool {
	_, ok := lookup(n, key)
	return ok
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func removeAttr(n *html.Node, key string) {
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Namespace == "" && a.Key == key })
}

func find(root *html.Node, a atom.Atom) *html.Node {
	var found *html.Node
	elements(root, func(n *html.Node) bool {
		if found == nil && n.DataAtom == a && n.Namespace == "" {
			found = n
		}
		return found == nil
	})
	return found
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func title(root *html.Node) string {
	if t := find(root, atom.Title); t != nil {
		return strings.Join(strings.Fields(textContent(t)), " ")
	}
	return ""
}

// prepare drops bobo's own attributes, which a page must not set, and
// replaces each noscript element with its content, since no script runs.
func prepare(root *html.Node) {
	var noscripts []*html.Node
	elements(root, func(n *html.Node) bool {
		removeAttr(n, "data-bobo-id")
		removeAttr(n, "data-bobo-link-label")
		if n.DataAtom == atom.Noscript {
			noscripts = append(noscripts, n)
		}
		return true
	})
	// Outermost first, so each node moves once however deep the nesting.
	for _, n := range noscripts {
		for c := n.FirstChild; c != nil; c = n.FirstChild {
			n.RemoveChild(c)
			n.Parent.InsertBefore(c, n)
		}
		n.Parent.RemoveChild(n)
	}
}

// needsScript guesses whether scripts would have built the content: there
// is little text, and either an application root is empty or a noscript
// notice asks for JavaScript. Call it before prepare.
func needsScript(root *html.Node) bool {
	const little = 500
	scripts, emptyRoot, notice := false, false, false
	var text int
	// walk reports whether n holds text, so no subtree is read twice.
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		appRoot := false
		switch {
		case n.Type == html.TextNode:
			s := strings.Join(strings.Fields(n.Data), " ")
			text += utf8.RuneCountInString(s)
			return s != ""
		case n.Type == html.ElementNode:
			switch n.DataAtom {
			case atom.Script:
				scripts = true
				return false
			case atom.Noscript:
				notice = notice || strings.Contains(strings.ToLower(textContent(n)), "javascript")
				return false
			case atom.Style, atom.Template, atom.Title:
				return false
			}
			id := attr(n, "id")
			appRoot = id == "root" || id == "app" || id == "__next" || n.Data == "app-root" || has(n, "data-reactroot")
		}
		holds := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			holds = walk(c) || holds
		}
		emptyRoot = emptyRoot || appRoot && !holds
		return holds
	}
	walk(root)
	return scripts && text < little && (text == 0 || emptyRoot || notice)
}

// baseURL resolves the first base href against the document URL.
func baseURL(root *html.Node, doc *url.URL) *url.URL {
	var href string
	var found bool
	elements(root, func(n *html.Node) bool {
		if !found && n.DataAtom == atom.Base {
			href, found = lookup(n, "href")
		}
		return !found
	})
	if found {
		if u, err := url.Parse(href, doc); err == nil {
			switch u.Protocol() {
			case "http:", "https:", "file:":
				return u
			}
		}
	}
	return doc
}

// referrerPolicy is the last known policy of the header, or the meta
// referrer of the page.
func referrerPolicy(header []string, root *html.Node) fetch.ReferrerPolicy {
	values := slices.Clone(header)
	elements(root, func(n *html.Node) bool {
		if n.DataAtom == atom.Meta && strings.EqualFold(attr(n, "name"), "referrer") {
			values = append(values, attr(n, "content"))
		}
		return true
	})
	var policy fetch.ReferrerPolicy
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			switch p := strings.ToLower(strings.TrimSpace(part)); p {
			case "no-referrer", "no-referrer-when-downgrade", "origin", "origin-when-cross-origin", "same-origin", "strict-origin", "strict-origin-when-cross-origin", "unsafe-url":
				policy = fetch.ReferrerPolicy(p)
			}
		}
	}
	return policy
}

// refreshTarget is where the Refresh header or a meta refresh sends the
// page soon, or nil. Only http and https targets count.
func (d *document) refreshTarget() *url.URL {
	if d.root == nil {
		return nil
	}
	content := d.refresh
	if content == "" {
		elements(d.root, func(n *html.Node) bool {
			if content == "" && n.DataAtom == atom.Meta && strings.EqualFold(attr(n, "http-equiv"), "refresh") {
				content = attr(n, "content")
			}
			return content == ""
		})
	}
	target, ok := parseRefresh(content)
	if !ok {
		return nil
	}
	u, err := url.Parse(target, d.base)
	if err != nil || !isHTTP(u) || d.url != nil && u.Serialize(true) == d.url.Serialize(true) {
		return nil
	}
	u.SetUsername("")
	u.SetPassword("")
	return u
}

// parseRefresh reads "5; url=/next". ok is false without a target or when
// the delay is longer than maxRefreshDelay.
func parseRefresh(content string) (string, bool) {
	s := strings.TrimSpace(content)
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.') {
		i++
	}
	if i == 0 {
		return "", false
	}
	whole, _, _ := strings.Cut(s[:i], ".")
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > 1 || len(whole) == 1 && int(whole[0]-'0') > int(maxRefreshDelay.Seconds()) {
		return "", false
	}
	s = strings.TrimLeft(s[i:], " \t\r\n")
	if s != "" && (s[0] == ';' || s[0] == ',') {
		s = strings.TrimLeft(s[1:], " \t\r\n")
	}
	if len(s) >= 3 && strings.EqualFold(s[:3], "url") {
		if rest := strings.TrimLeft(s[3:], " \t\r\n"); strings.HasPrefix(rest, "=") {
			s = strings.TrimLeft(rest[1:], " \t\r\n")
		}
	}
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		s, _, _ = strings.Cut(s[1:], s[:1])
	}
	return s, s != ""
}
