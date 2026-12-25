package epub

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

type link struct{ chapter, target, label string }

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var s strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			s.WriteString(child.Data)
		}
	}
	return strings.Join(strings.Fields(s.String()), " ")
}

func (b *book) document(name string) (*html.Node, error) {
	data, err := b.read(name)
	if err != nil {
		return nil, err
	}
	return html.Parse(bytes.NewReader(data))
}

func (b *book) target(base, href string) string {
	return b.tocLink(base, href, "").target
}

func (b *book) tocLink(base, href, label string) link {
	name, fragment := resolve(base, href)
	chapter := b.chapters[name]
	id := chapter
	if id != "" && fragment != "" {
		id += "-" + fragment
	}
	return link{chapter: chapter, target: id, label: label}
}

func (b *book) nav(name string) []link {
	doc, err := b.document(name)
	if err != nil {
		b.note(err)
		return nil
	}
	var links []link
	for n := range doc.Descendants() {
		if n.Data != "nav" || n.Type != html.ElementNode {
			continue
		}
		kind := attr(n, "epub:type")
		if !slices.Contains(strings.Fields(kind), "toc") && attr(n, "role") != "doc-toc" {
			continue
		}
		for a := range n.Descendants() {
			if a.Type == html.ElementNode && a.Data == "a" {
				links = append(links, b.tocLink(name, attr(a, "href"), text(a)))
			}
		}
		break
	}
	return links
}

type point struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []point `xml:"navPoint"`
}

func (b *book) ncx(name string) []link {
	var ncx struct {
		Points []point `xml:"navMap>navPoint"`
	}
	if err := b.decode(name, &ncx); err != nil {
		b.note(err)
		return nil
	}
	var links []link
	var walk func([]point)
	walk = func(points []point) {
		for _, p := range points {
			links = append(links, b.tocLink(name, p.Content.Src, strings.TrimSpace(p.Label)))
			walk(p.Children)
		}
	}
	walk(ncx.Points)
	return links
}

func (b *book) toc(opf string, pkg packageFile) []link {
	var ncx string
	for _, i := range pkg.Items {
		name, _ := resolve(opf, i.Href)
		if i.ID == pkg.Spine.TOC || ncx == "" && i.Type == "application/x-dtbncx+xml" {
			ncx = name
		}
		if slices.Contains(strings.Fields(i.Properties), "nav") {
			if links := usable(b.nav(name)); len(links) > 0 {
				return links
			}
		}
	}
	if ncx != "" {
		return usable(b.ncx(ncx))
	}
	return nil
}

func usable(links []link) []link {
	return slices.DeleteFunc(links, func(l link) bool { return l.target == "" || l.label == "" })
}
