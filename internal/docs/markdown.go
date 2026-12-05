package docs

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

func init() {
	Register(Markdown, convertMarkdown)
	Register(Org, convertOrg)
}

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(escapeRawHTML{}, 100))),
)

// convertMarkdown renders GitHub-flavored Markdown. A YAML front matter
// block is removed; its title and author become the page title and byline.
// Raw HTML is shown as text.
func convertMarkdown(body []byte, base *url.URL) (string, Meta, error) {
	fm, rest := splitFrontMatter(body)
	meta := Meta{Title: fm["title"], Byline: fm["author"]}
	doc := markdown.Parser().Parse(text.NewReader(rest))
	if meta.Title == "" {
		meta.Title = firstHeading(doc, rest)
	}
	if h, ok := doc.FirstChild().(*ast.Heading); ok && h.Level == 1 {
		meta.TitleInBody = strings.TrimSpace(nodeText(h, rest)) == meta.Title
	}
	var buf bytes.Buffer
	if err := markdown.Renderer().Render(&buf, rest, doc); err != nil {
		return "", Meta{}, err
	}
	out := githubAlerts(taskBoxes(buf.String()))
	if meta.Title == "" {
		meta.Title = baseName(base)
	}
	return page(meta, out), meta, nil
}

// splitFrontMatter removes a leading YAML or TOML block. Only title and
// author are used as metadata.
func splitFrontMatter(b []byte) (map[string]string, []byte) {
	fm := map[string]string{}
	first, rest, ok := strings.Cut(strings.TrimPrefix(string(b), bom), "\n")
	fence := strings.TrimSuffix(first, "\r")
	if !ok || (fence != "---" && fence != "+++") {
		return fm, b
	}
	lines := strings.SplitAfter(rest, "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, "\r\n")
		if line != fence && (fence != "---" || line != "...") {
			continue
		}
		if fence == "+++" {
			var header struct{ Title, Author string }
			if _, err := toml.Decode(strings.Join(lines[:i], ""), &header); err != nil {
				return fm, b
			}
			fm["title"], fm["author"] = header.Title, header.Author
		} else {
			for _, field := range lines[:i] {
				k, v, ok := strings.Cut(field, ":")
				if !ok || k == "" || strings.HasPrefix(k, "#") || k != strings.TrimLeft(k, " \t") {
					continue
				}
				v = strings.TrimSpace(v)
				if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
					v = v[1 : len(v)-1]
				}
				fm[strings.ToLower(strings.TrimSpace(k))] = v
			}
		}
		return fm, []byte(strings.Join(lines[i+1:], ""))
	}
	return fm, b
}

func firstHeading(doc ast.Node, src []byte) string {
	var title string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level == 1 {
			title = strings.TrimSpace(nodeText(h, src))
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return title
}

func nodeText(n ast.Node, src []byte) string {
	var sb strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch t := c.(type) {
			case *ast.Text:
				sb.Write(t.Segment.Value(src))
				if t.SoftLineBreak() {
					sb.WriteByte(' ')
				}
			case *ast.String:
				sb.Write(t.Value)
			}
		}
		return ast.WalkContinue, nil
	})
	return sb.String()
}

const bom = "\uFEFF"

var taskBox = regexp.MustCompile(`<input (checked="" )?disabled="" type="checkbox">\s?`)

// taskBoxes replaces disabled GFM checkboxes with terminal glyphs.
func taskBoxes(s string) string {
	return taskBox.ReplaceAllStringFunc(s, func(m string) string {
		if strings.Contains(m, "checked") {
			return "☑ "
		}
		return "☐ "
	})
}

var alertOpen = regexp.MustCompile(`<blockquote>\n<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]*\r?\n|[ \t]*<br>\n|[ \t]*(</p>))`)

func githubAlerts(s string) string {
	return alertOpen.ReplaceAllString(s, "<blockquote data-bobo-alert=\"$1\">\n<p>$2")
}

// escapeRawHTML renders raw HTML blocks and inline tags as escaped text.
type escapeRawHTML struct{}

func (escapeRawHTML) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(ast.KindHTMLBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		b := n.(*ast.HTMLBlock)
		if entering {
			_, _ = w.WriteString("<pre>")
			for i := 0; i < b.Lines().Len(); i++ {
				seg := b.Lines().At(i)
				_, _ = w.WriteString(html.EscapeString(string(seg.Value(src))))
			}
			if b.HasClosure() {
				closure := b.ClosureLine
				_, _ = w.WriteString(html.EscapeString(string(closure.Value(src))))
			}
			_, _ = w.WriteString("</pre>\n")
		}
		return ast.WalkContinue, nil
	})
	r.Register(ast.KindRawHTML, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			segs := n.(*ast.RawHTML).Segments
			for i := 0; i < segs.Len(); i++ {
				seg := segs.At(i)
				_, _ = w.WriteString(html.EscapeString(string(seg.Value(src))))
			}
		}
		return ast.WalkSkipChildren, nil
	})
}

// page wraps a converted body in a document with a title.
func page(meta Meta, body string) string {
	return "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>" + html.EscapeString(meta.Title) +
		"</title></head><body><article>\n" + body + "</article></body></html>"
}

func baseName(base *url.URL) string {
	if base == nil {
		return ""
	}
	name := path.Base(base.Path)
	if name == "/" || name == "." {
		return ""
	}
	return name
}
