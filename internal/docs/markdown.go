package docs

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"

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
	goldmark.WithExtensions(extension.GFM),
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
	// The page shows the title above the body, so a leading level 1
	// heading with the same text would show it twice.
	if h, ok := doc.FirstChild().(*ast.Heading); ok && h.Level == 1 && strings.TrimSpace(nodeText(h, rest)) == meta.Title {
		doc.RemoveChild(doc, h)
	}
	var buf bytes.Buffer
	if err := markdown.Renderer().Render(&buf, rest, doc); err != nil {
		return "", Meta{}, err
	}
	out := taskBoxes(buf.String())
	if meta.Title == "" {
		meta.Title = baseName(base)
	}
	return page(meta, out), meta, nil
}

// splitFrontMatter removes a leading "---" YAML block and returns its
// top-level scalar keys (quotes stripped).
func splitFrontMatter(b []byte) (map[string]string, []byte) {
	fm := map[string]string{}
	s := strings.TrimPrefix(string(b), bom)
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return fm, b
	}
	_, s, _ = strings.Cut(s, "\n")
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		t := strings.TrimRight(line, "\r\n")
		if t == "---" || t == "..." {
			return fm, []byte(strings.Join(lines[i+1:], ""))
		}
		if k, v, ok := strings.Cut(t, ":"); ok && k != "" && k[0] != ' ' && k[0] != '\t' && k[0] != '#' {
			v = strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			fm[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	return map[string]string{}, b // no closing line: not front matter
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

// taskBoxes replaces GFM task list inputs with "[x] " and "[ ] " text, so
// they do not render as form controls.
func taskBoxes(s string) string {
	return taskBox.ReplaceAllStringFunc(s, func(m string) string {
		if strings.Contains(m, "checked") {
			return "[x] "
		}
		return "[ ] "
	})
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
