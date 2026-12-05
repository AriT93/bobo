package docs

import (
	"bytes"
	"errors"
	"html"
	"io"
	"log"
	"net/url"
	"path/filepath"
	"regexp"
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
	meta.TitleInBody = meta.Title != ""
	if meta.Title == "" {
		meta.Title = baseName(base)
	}
	w := &orgHTML{HTMLWriter: org.NewHTMLWriter(), base: base}
	w.HTMLWriter.ExtendingWriter = w
	w.HighlightCodeBlock = func(source, lang string, inline bool, _ map[string]string) string {
		code := `<code class="language-` + html.EscapeString(lang) + `">` + html.EscapeString(source) + "</code>"
		if inline {
			return code
		}
		return "<pre>" + code + "</pre>"
	}
	out, err := doc.Write(w)
	if err != nil {
		return "", Meta{}, err
	}
	if meta.TitleInBody {
		out = "<h1>" + html.EscapeString(meta.Title) + "</h1>\n" + out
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

// orgHTML keeps local Org links and hides metadata and raw export markup.
type orgHTML struct {
	*org.HTMLWriter
	base    *url.URL
	literal bool
}

func (w *orgHTML) Before(d *org.Document) {
	w.HTMLWriter.Before(d)
	w.HTMLWriter.Builder.Reset() // convertOrg adds the escaped title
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
		w.text(desc, l.URL)
		w.WriteString(` <span class="bobo-unresolved">[unresolved id]</span>`)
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

// WriteListItem adds a terminal checkbox glyph.
func (w *orgHTML) WriteListItem(li org.ListItem) {
	if mark := orgCheckboxes[strings.ToUpper(li.Status)]; mark != "" {
		box := org.Text{Content: mark + " "}
		if p, ok := firstParagraph(li.Children); ok {
			li.Children = append([]org.Node{org.Paragraph{Children: append([]org.Node{box}, p.Children...)}}, li.Children[1:]...)
		} else {
			li.Children = append([]org.Node{org.Paragraph{Children: []org.Node{box}}}, li.Children...)
		}
		li.Status = ""
	}
	w.HTMLWriter.WriteListItem(li)
}

var orgCheckboxes = map[string]string{"X": "☑", " ": "☐", "-": "◩"}

func firstParagraph(nodes []org.Node) (org.Paragraph, bool) {
	if len(nodes) == 0 {
		return org.Paragraph{}, false
	}
	p, ok := nodes[0].(org.Paragraph)
	return p, ok
}

func (w *orgHTML) WriteKeyword(org.Keyword) {}

func (w *orgHTML) WriteDrawer(d org.Drawer) {
	if !strings.EqualFold(d.Name, "LOGBOOK") {
		w.HTMLWriter.WriteDrawer(d)
	}
}

// go-org recognizes angle-bracket timestamps. Square-bracket timestamps
// arrive as plain text, so mark them here and leave literal examples alone.
var inactiveTimestamp = regexp.MustCompile(`\[\d{4}-\d{2}-\d{2}(?: [A-Za-z]+)?(?: \d{2}:\d{2}(?:-\d{2}:\d{2})?)?(?: [+.\-]+\d+[hdwmy])?\]`)

func (w *orgHTML) WriteText(t org.Text) {
	if w.literal {
		w.HTMLWriter.WriteText(t)
		return
	}
	matches := inactiveTimestamp.FindAllStringIndex(t.Content, -1)
	last := 0
	for _, m := range matches {
		w.HTMLWriter.WriteText(org.Text{Content: t.Content[last:m[0]]})
		w.WriteString(`<span class="timestamp">` + t.Content[m[0]:m[1]] + "</span>")
		last = m[1]
	}
	w.HTMLWriter.WriteText(org.Text{Content: t.Content[last:]})
}

func (w *orgHTML) WriteEmphasis(e org.Emphasis) {
	if e.Kind == "=" || e.Kind == "~" {
		prev := w.literal
		w.literal = true
		defer func() { w.literal = prev }()
	}
	if e.Kind != "_" {
		w.HTMLWriter.WriteEmphasis(e)
		return
	}
	w.WriteString("<u>")
	org.WriteNodes(w, e.Content...)
	w.WriteString("</u>")
}

var orgLanguage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+.#-]*$`)

// WriteBlock shows #+begin_export html blocks as text.
func (w *orgHTML) WriteBlock(b org.Block) {
	if b.Name == "VERSE" {
		w.WriteString(`<pre class="bobo-verse">` + html.EscapeString(strings.TrimRight(org.String(b.Children...), "\r\n")) + "</pre>\n")
		return
	}
	if b.Name == "EXPORT" {
		if len(b.Parameters) >= 1 && strings.EqualFold(b.Parameters[0], "html") {
			w.WriteString("<pre>" + html.EscapeString(org.String(b.Children...)) + "</pre>\n")
		}
		return
	}
	// go-org uses the language in the enclosing HTML class.
	if b.Name == "SRC" && len(b.Parameters) > 0 && !orgLanguage.MatchString(b.Parameters[0]) {
		b.Parameters = append([]string{"text"}, b.Parameters[1:]...)
	}
	if b.Name == "SRC" || b.Name == "EXAMPLE" {
		prev := w.literal
		w.literal = true
		defer func() { w.literal = prev }()
	}
	w.HTMLWriter.WriteBlock(b)
}

// WriteInlineBlock drops raw HTML from inline export blocks.
func (w *orgHTML) WriteInlineBlock(b org.InlineBlock) {
	if b.Name == "export" {
		w.WriteString("<code>" + html.EscapeString(org.String(b.Children...)) + "</code>")
		return
	}
	if b.Name == "src" && (len(b.Parameters) == 0 || !orgLanguage.MatchString(b.Parameters[0])) {
		b.Parameters = []string{"text"}
	}
	if b.Name == "src" {
		prev := w.literal
		w.literal = true
		defer func() { w.literal = prev }()
	}
	w.HTMLWriter.WriteInlineBlock(b)
}
