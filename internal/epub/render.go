package epub

import (
	"encoding/base64"
	"fmt"
	"html"
	"mime"
	"net/url"
	"path"
	"strings"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/images"
	nethtml "golang.org/x/net/html"
)

func (b *book) note(err error) { b.notes = append(b.notes, err.Error()) }

func (b *book) render(opf string, pkg packageFile, meta docs.Meta) (string, docs.Meta, error) {
	manifest := map[string]string{}
	for _, i := range pkg.Items {
		name, _ := resolve(opf, i.Href)
		manifest[i.ID] = name
	}
	var names []string
	for index, ref := range pkg.Spine.Refs {
		name := manifest[ref.ID]
		if b.files[name] == nil {
			b.note(fmt.Errorf("skipped missing or unsafe spine item %q", ref.ID))
			continue
		}
		if b.chapters[name] != "" {
			continue
		}
		b.chapters[name] = fmt.Sprintf("chapter-%d", index+1)
		names = append(names, name)
	}
	links := b.toc(opf, pkg)
	for _, l := range links {
		chapter := l.chapter
		if b.labels[chapter] == "" {
			b.labels[chapter] = l.label
		}
	}
	var body strings.Builder
	var fallback []link
	for _, name := range names {
		doc, err := b.document(name)
		if err != nil {
			b.note(err)
			continue
		}
		id := b.chapters[name]
		label := b.labels[id]
		var root *nethtml.Node
		for n := range doc.Descendants() {
			if n.Type == nethtml.ElementNode && n.Data == "body" {
				root = n
				break
			}
		}
		if root == nil {
			continue
		}
		var heading *nethtml.Node
		for n := range root.Descendants() {
			if n.Type == nethtml.ElementNode && isHeading(n.Data) && !hidden(n) && text(n) != "" {
				heading = n
				if label == "" {
					label = text(n)
				}
				break
			}
		}
		if label == "" {
			label = fileLabel(name, len(fallback)+1)
		}
		fallback = append(fallback, link{target: id, label: label})
		fmt.Fprintf(&body, "<section id=%q>", id)
		if heading == nil {
			fmt.Fprintf(&body, `<h2 data-chapter="true">%s</h2>`, html.EscapeString(label))
		}
		b.content(&body, root, name, id, heading)
		body.WriteString("</section>")
		if body.Len() > maxTotal {
			return "", meta, fmt.Errorf("EPUB output exceeds size limit")
		}
		meta.Chapters++
	}
	if err := b.ctx.Err(); err != nil {
		return "", meta, err
	}
	var out strings.Builder
	fmt.Fprintf(&out, `<!doctype html><html lang="%s"><head><title>%s</title></head><body><h1>%s</h1>`, html.EscapeString(meta.Language), html.EscapeString(meta.Title), html.EscapeString(meta.Title))
	if meta.Byline != "" {
		fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(meta.Byline))
	}
	if len(links) == 0 {
		links = fallback
	}
	out.WriteString("<nav><ol>")
	for _, l := range links {
		fmt.Fprintf(&out, `<li><a href="#%s">%s</a></li>`, html.EscapeString(l.target), html.EscapeString(l.label))
	}
	out.WriteString("</ol></nav>")
	for _, note := range b.notes {
		fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(note))
	}
	out.WriteString(body.String())
	out.WriteString("</body></html>")
	return out.String(), meta, nil
}

func isHeading(tag string) bool {
	return len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6'
}

func (b *book) content(out *strings.Builder, n *nethtml.Node, name, id string, heading *nethtml.Node) {
	if out.Len() > maxTotal {
		return
	}
	if n.Type == nethtml.TextNode {
		out.WriteString(html.EscapeString(n.Data))
		return
	}
	if n.Type != nethtml.ElementNode {
		return
	}
	tag := n.Data
	switch tag {
	case "script", "style", "form", "iframe", "object", "embed", "template", "audio", "video", "source", "link", "base", "meta":
		return
	case "image", "img":
		b.image(out, n, name)
		return
	case "svg", "body", "picture":
		tag = "div"
	case "a", "p", "div", "span", "section", "article", "aside", "header", "footer", "nav", "main", "blockquote", "pre", "code", "em", "strong", "b", "i", "u", "s", "del", "ins", "sub", "sup", "small", "mark", "br", "hr", "ol", "ul", "li", "dl", "dt", "dd", "table", "tbody", "thead", "tfoot", "tr", "td", "th", "caption", "figure", "figcaption", "cite", "q", "abbr", "h1", "h2", "h3", "h4", "h5", "h6":
	default:
		tag = "span"
	}
	out.WriteString("<" + tag)
	if n == heading {
		out.WriteString(` data-chapter="true"`)
	}
	if anchor := attr(n, "id"); anchor != "" {
		fmt.Fprintf(out, ` id="%s-%s"`, id, html.EscapeString(anchor))
	}
	if tag == "a" {
		href := attr(n, "href")
		if target := b.target(name, href); target != "" {
			href = "#" + target
		} else if u, err := url.Parse(href); err != nil || !strings.EqualFold(u.Scheme, "https") && !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "mailto") {
			href = ""
		}
		if href != "" {
			fmt.Fprintf(out, ` href="%s"`, html.EscapeString(href))
		}
	}
	out.WriteString(">")
	for child := range n.ChildNodes() {
		b.content(out, child, name, id, heading)
	}
	if tag != "br" && tag != "hr" {
		out.WriteString("</" + tag + ">")
	}
}

func (b *book) image(out *strings.Builder, n *nethtml.Node, base string) {
	src := attr(n, "src")
	if n.Data == "image" {
		src = attr(n, "href")
	}
	name, _ := resolve(base, src)
	alt := html.EscapeString(attr(n, "alt"))
	f := b.files[name]
	if f == nil {
		if name != "" {
			b.note(fmt.Errorf("missing EPUB image %q", name))
		}
		out.WriteString(alt)
		return
	}
	if f.UncompressedSize64 > images.MaxBytes {
		out.WriteString(alt + " (image too large)")
		return
	}
	data, err := b.read(name)
	if err != nil {
		b.note(err)
		out.WriteString(alt)
		return
	}
	media := mime.TypeByExtension(path.Ext(name))
	if !strings.HasPrefix(media, "image/") {
		media = "image/png"
	}
	fmt.Fprintf(out, `<img alt="%s" src="data:%s;base64,%s">`, alt, html.EscapeString(media), base64.StdEncoding.EncodeToString(data))
}

func hidden(n *nethtml.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		switch p.Data {
		case "form", "template", "object", "iframe", "audio", "video":
			return true
		}
	}
	return false
}

// fileLabel names a chapter that has no TOC label and no heading after its
// file name: "cover.xhtml" becomes "Cover", "ch_02.html" becomes "Ch 02".
func fileLabel(name string, n int) string {
	base := path.Base(name)
	base = strings.TrimSuffix(base, path.Ext(base))
	base = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r == '.' {
			return ' '
		}
		return r
	}, base))
	if base == "" {
		return fmt.Sprintf("Chapter %d", n)
	}
	return strings.ToUpper(base[:1]) + base[1:]
}
