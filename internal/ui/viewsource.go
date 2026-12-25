package ui

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/net/html"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/render"
)

func servedSourceText(p *browser.Page) string {
	if p.Doc.Kind == docs.PDF || p.Doc.Kind == docs.EPUB {
		return fmt.Sprintf("[binary %s response, %d bytes shown at most]\n", strings.ToUpper(p.Doc.Kind.String()), len(p.ServedSource))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP %d\n", p.HTTPStatus)
	keys := make([]string, 0, len(p.ResponseHeaders))
	for k := range p.ResponseHeaders {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys[:min(len(keys), 4)] {
		fmt.Fprintf(&b, "%s: %s\n", k, p.ResponseHeaders[k])
	}
	if len(keys) > 4 {
		fmt.Fprintf(&b, "… %d more response headers\n", len(keys)-4)
	}
	b.WriteString("\n")
	b.WriteString(p.ServedSource)
	if p.ServedTruncated {
		b.WriteString("\n[source cut at 2 MB]\n")
	}
	return b.String()
}

func servedSourceLinks(source, base string) []render.Link {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return nil
	}
	b, err := url.Parse(base)
	if err != nil {
		return nil
	}
	var links []render.Link
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key != "href" && a.Key != "src" && a.Key != "action" {
					continue
				}
				u, e := url.Parse(strings.TrimSpace(a.Val))
				if e != nil {
					continue
				}
				u = b.ResolveReference(u)
				if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file" {
					continue
				}
				label := strings.TrimSpace(a.Val)
				if label == "" {
					label = n.Data
				}
				links = append(links, render.Link{N: len(links) + 1, URL: u.String(), Text: label, Line: -1})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return links
}
