package docs

import (
	"bytes"
	"errors"
	"html"
	"io"
	"log"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/niklasfasching/go-org/org"
)

// convertOrg renders an Org document. #+title is the page title, #+author
// the byline, and #+filetags are listed in Meta.Tags. Property drawers are
// hidden. #+INCLUDE and #+SETUPFILE never read files. Raw HTML export
// blocks are shown as text.
func convertOrg(body []byte, base *url.URL) (string, Meta, error) {
	conf := org.New()
	conf.Log = log.New(io.Discard, "", 0)
	conf.ReadFile = func(string) ([]byte, error) { return nil, errors.New("file access disabled") }
	// No table of contents: the reader shows the document itself.
	conf.DefaultSettings["OPTIONS"] = strings.Replace(conf.DefaultSettings["OPTIONS"], "toc:t", "toc:nil", 1)
	docPath := ""
	if base != nil && base.Scheme == "file" {
		docPath = base.Path
	}
	doc := conf.Parse(bytes.NewReader(body), docPath)
	if doc.Error != nil {
		return "", Meta{}, doc.Error
	}
	meta := Meta{
		Title:  strings.TrimSpace(orgText(doc.Get("TITLE"))),
		Byline: strings.TrimSpace(orgText(doc.Get("AUTHOR"))),
		Tags:   splitTags(doc.Get("FILETAGS")),
	}
	if meta.Title == "" {
		meta.Title = baseName(base)
	}
	w := &orgHTML{HTMLWriter: org.NewHTMLWriter(), base: base}
	w.HTMLWriter.ExtendingWriter = w
	out, err := doc.Write(w)
	if err != nil {
		return "", Meta{}, err
	}
	if len(meta.Tags) > 0 {
		out = "<p><em>Tags: " + html.EscapeString(strings.Join(meta.Tags, ", ")) + "</em></p>\n" + out
	}
	return page(meta, out), meta, nil
}

// orgText strips link brackets and emphasis markers from a keyword value.
func orgText(s string) string {
	r := strings.NewReplacer("[[", "", "]]", "", "][", " ")
	return r.Replace(s)
}

// splitTags parses ":a:b:" or "a b" into tags.
func splitTags(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ':' || r == ' ' || r == '\t' })
}

// orgHTML adjusts go-org's HTML for bobo: no title heading (the reader
// prints the title), links that keep .org targets, id: links resolved in
// the document's directory tree, checkbox text, and no raw HTML.
type orgHTML struct {
	*org.HTMLWriter
	base *url.URL
}

func (w *orgHTML) Before(d *org.Document) {
	w.HTMLWriter.Before(d)
	w.HTMLWriter.Builder.Reset() // drop the <h1 class="title">
}

func (w *orgHTML) WriteRegularLink(l org.RegularLink) {
	desc := ""
	if l.Description != nil {
		desc = w.WriteNodesAsString(l.Description...)
	}
	target := strings.TrimPrefix(l.URL, l.Protocol+":")
	switch l.Protocol {
	case "id":
		if p := w.resolveID(target); p != "" {
			w.link((&url.URL{Scheme: "file", Path: p}).String(), desc, l.URL)
			return
		}
		w.text(desc, target)
		return
	case "roam":
		w.text(desc, target)
		return
	case "file", "":
		if l.Kind() == "image" || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "*") {
			break
		}
		// "file:x.org::*Heading" searches inside the file; open the file.
		if i := strings.Index(target, "::"); i >= 0 {
			target = target[:i]
		}
		if strings.HasPrefix(target, "~/") && w.base != nil && w.base.Scheme == "file" {
			if home, err := homeDir(); err == nil {
				target = filepath.Join(home, target[2:])
			}
		}
		href := (&url.URL{Path: filepath.ToSlash(target)}).String()
		if strings.Contains(target, ":") && !strings.HasPrefix(target, "/") {
			href = "./" + href // keep "a:b.org" from reading as a scheme
		}
		w.link(href, desc, target)
		return
	}
	w.HTMLWriter.WriteRegularLink(l)
}

func (w *orgHTML) link(href, desc, fallback string) {
	if desc == "" {
		desc = html.EscapeString(fallback)
	}
	w.WriteString(`<a href="` + html.EscapeString(href) + `">` + desc + `</a>`)
}

func (w *orgHTML) text(desc, fallback string) {
	if desc == "" {
		desc = html.EscapeString(fallback)
	}
	w.WriteString(desc)
}

func (w *orgHTML) resolveID(id string) string {
	if w.base == nil || w.base.Scheme != "file" || w.base.Path == "" {
		return ""
	}
	return ids.lookup(filepath.Dir(filepath.FromSlash(w.base.Path)), id)
}

// WriteListItem shows a checkbox state as "[X] ", "[ ] " or "[-] " text.
func (w *orgHTML) WriteListItem(li org.ListItem) {
	if li.Status != "" {
		box := org.Text{Content: "[" + li.Status + "] "}
		if p, ok := firstParagraph(li.Children); ok {
			li.Children = append([]org.Node{org.Paragraph{Children: append([]org.Node{box}, p.Children...)}}, li.Children[1:]...)
		} else {
			li.Children = append([]org.Node{org.Paragraph{Children: []org.Node{box}}}, li.Children...)
		}
		li.Status = ""
	}
	w.HTMLWriter.WriteListItem(li)
}

func firstParagraph(nodes []org.Node) (org.Paragraph, bool) {
	if len(nodes) == 0 {
		return org.Paragraph{}, false
	}
	p, ok := nodes[0].(org.Paragraph)
	return p, ok
}

// WriteKeyword shows #+HTML: lines as text instead of raw HTML.
func (w *orgHTML) WriteKeyword(k org.Keyword) {
	if k.Key == "HTML" {
		w.WriteString("<pre>" + html.EscapeString(k.Value) + "</pre>\n")
		return
	}
	w.HTMLWriter.WriteKeyword(k)
}

// WriteBlock shows #+begin_export html blocks as text.
func (w *orgHTML) WriteBlock(b org.Block) {
	if b.Name == "EXPORT" {
		if len(b.Parameters) >= 1 && strings.EqualFold(b.Parameters[0], "html") {
			w.WriteString("<pre>" + html.EscapeString(org.String(b.Children...)) + "</pre>\n")
		}
		return
	}
	w.HTMLWriter.WriteBlock(b)
}

// WriteInlineBlock drops raw HTML from inline export blocks.
func (w *orgHTML) WriteInlineBlock(b org.InlineBlock) {
	if b.Name == "export" {
		w.WriteString("<code>" + html.EscapeString(org.String(b.Children...)) + "</code>")
		return
	}
	w.HTMLWriter.WriteInlineBlock(b)
}
