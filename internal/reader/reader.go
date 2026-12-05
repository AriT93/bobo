// Package reader turns a captured page into a rendered document, either
// as a Readability article or as the plain page with all of its links.
package reader

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/render"
)

// Mode selects how a page is presented.
type Mode int

const (
	// Reader extracts the main article; it falls back to Page when no
	// usable article is found.
	Reader Mode = iota
	// Page renders the whole body, keeping navigation and link lists.
	Page
)

func (m Mode) String() string {
	if m == Page {
		return "page"
	}
	return "reader"
}

// minArticleRunes is the shortest article text accepted before falling
// back to the page view (search results and indexes extract badly).
const minArticleRunes = 250

// Result is a rendered page.
type Result struct {
	*render.Doc
	Pagination
	Title  string
	Byline string
	Mode   Mode // the mode actually used, after any fallback
	// DocType is the source document type; docs.HTML for web pages.
	DocType docs.Kind
}

// Parsed holds a parsed DOM so re-renders (resize, mode toggle) skip
// re-parsing the HTML.
type Parsed struct {
	pagination Pagination
	doc        *html.Node
	base       *url.URL
	title      string
	article    *readability.Article
	tried      bool
	posts      *html.Node
	info       docs.Info  // non-HTML document, rendered whole
	source     *html.Node // info.Source as a <pre>, parsed on first use
}

// Parse parses captured HTML. pageURL is the final URL and resolves
// relative links.
func Parse(rawHTML, pageURL, title string) (*Parsed, error) {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return nil, err
	}
	page, _ := url.Parse(pageURL)
	base := page
	if b := baseHref(doc); b != "" && base != nil {
		if u, err := base.Parse(b); err == nil {
			base = u
		}
	}
	return &Parsed{doc: doc, base: base, title: render.Sanitize(title), pagination: detectPagination(doc, page, base)}, nil
}

// ParseDocument parses the HTML converted from a Markdown, Org or other
// non-HTML document. Reader mode shows the whole document without
// Readability; page mode shows the original source text when there is
// one. An HTML info is the same as Parse.
func ParseDocument(rawHTML, pageURL, title string, info docs.Info) (*Parsed, error) {
	p, err := Parse(rawHTML, pageURL, title)
	if err != nil || info.Kind == docs.HTML {
		return p, err
	}
	p.info = info
	p.pagination = Pagination{}
	return p, nil
}

// DocType returns the source document type.
func (p *Parsed) DocType() docs.Kind { return p.info.Kind }

// renderDocument renders a non-HTML document: formatted in reader mode,
// source text in page mode.
func (p *Parsed) renderDocument(mode Mode, opts render.Options) *Result {
	res := &Result{Title: firstNonEmpty(p.title, docTitle(p.doc)), Byline: render.Sanitize(p.info.Meta.Byline), Mode: Reader, DocType: p.info.Kind}
	if mode == Page && p.info.Source != "" {
		if p.source == nil {
			doc := &html.Node{Type: html.ElementNode, Data: "pre", DataAtom: atom.Pre}
			doc.AppendChild(&html.Node{Type: html.TextNode, Data: p.info.Source})
			p.source = doc
		}
		res.Doc, res.Mode = render.Render(p.source, opts), Page
		return res
	}
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	res.Doc = render.Render(root, opts)
	return res
}

func (p *Parsed) extract() *readability.Article {
	if !p.tried {
		p.tried = true
		p.posts = p.extractPosts()
		if p.posts != nil {
			return nil
		}
		parser := readability.NewParser()
		if art, err := parser.ParseDocument(p.doc, p.base); err == nil && art.Node != nil {
			var sb strings.Builder
			if art.RenderText(&sb) == nil && utf8.RuneCountInString(strings.TrimSpace(sb.String())) >= minArticleRunes && p.plausibleArticle(art.Node, sb.String()) {
				p.article = &art
			}
		}
	}
	return p.article
}

// Render renders in mode at the given width.
func (p *Parsed) Render(mode Mode, width int, color bool) *Result {
	return p.render(mode, render.Options{Width: width, Base: p.base, Color: color})
}

// RenderImages is Render with inline images drawn by img.
func (p *Parsed) RenderImages(mode Mode, width int, img render.ImageFunc) *Result {
	return p.render(mode, render.Options{Width: width, Base: p.base, Color: true, Image: img})
}

// RenderOrg renders the selected view without terminal wrapping or styling.
func (p *Parsed) RenderOrg(mode Mode) *Result {
	return p.render(mode, render.Options{Width: int(^uint(0) >> 1), Base: p.base, Org: true})
}

func (p *Parsed) render(mode Mode, opts render.Options) *Result {
	if p.info.Kind != docs.HTML {
		return p.renderDocument(mode, opts)
	}
	if mode == Reader {
		art := p.extract()
		if p.posts != nil {
			return &Result{Pagination: p.pagination, Doc: render.Render(p.posts, opts), Title: firstNonEmpty(p.title, docTitle(p.doc)), Mode: Reader}
		}
		if art != nil {
			title := firstNonEmpty(render.Sanitize(art.Title()), p.title)
			return &Result{
				Doc:        render.Render(art.Node, opts),
				Pagination: p.pagination,
				Title:      title,
				Byline:     strings.TrimSpace(render.Sanitize(art.Byline())),
				Mode:       Reader,
			}
		}
	}
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	return &Result{Pagination: p.pagination, Doc: render.Render(root, opts), Title: firstNonEmpty(p.title, docTitle(p.doc)), Mode: Page}
}

// Selector is a compiled CSS selector for RenderSelect.
type Selector struct{ sel cascadia.Matcher }

// CompileSelector parses a CSS selector group such as "main h2, main h2 + p".
func CompileSelector(css string) (Selector, error) {
	sel, err := cascadia.ParseGroup(css)
	if err != nil {
		return Selector{}, err
	}
	return Selector{sel: sel}, nil
}

// RenderSelect renders only the elements matching sel, in page mode. Link
// numbers equal those of Render(Page, ...) on the same page; links outside
// the selection are absent, so numbers can have gaps.
func (p *Parsed) RenderSelect(sel Selector, width int, color bool) *Result {
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	opts := render.Options{Width: width, Base: p.base, Color: color,
		Keep: func(n *html.Node) bool { return sel.sel.Match(n) }}
	return &Result{Pagination: p.pagination, Doc: render.Render(root, opts), Title: firstNonEmpty(p.title, docTitle(p.doc)), Mode: Page, DocType: p.info.Kind}
}

func find(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := find(c, a); f != nil {
			return f
		}
	}
	return nil
}

func baseHref(doc *html.Node) string {
	if b := find(doc, atom.Base); b != nil {
		for _, a := range b.Attr {
			if a.Key == "href" {
				return a.Val
			}
		}
	}
	return ""
}

func docTitle(doc *html.Node) string {
	if t := find(doc, atom.Title); t != nil && t.FirstChild != nil {
		return strings.TrimSpace(render.Sanitize(t.FirstChild.Data))
	}
	return ""
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
