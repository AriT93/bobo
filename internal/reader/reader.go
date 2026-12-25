// Package reader turns a captured page into a rendered document, either
// as a Readability article or as the plain page with all of its links.
package reader

import (
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/andybalholm/cascadia"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	diffdoc "github.com/AriT93/bobo/internal/diff"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/render"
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

// minDeclaredArticleRunes is the shortest accepted text when the page
// declares itself an article or the extracted node is a single <article>.
const minDeclaredArticleRunes = 40

// Result is a rendered page.
type Result struct {
	*render.Doc
	Pagination
	HeadLinks
	Title  string
	Byline string
	Mode   Mode // the mode actually used, after any fallback
	// DocType is the source document type; docs.HTML for web pages.
	DocType  docs.Kind
	Pages    int // total pages for a PDF
	Chapters int // EPUB chapters
	parsed   *Parsed
	root     *html.Node
	keep     func(*html.Node) bool
}

// Metadata describes the source page, regardless of the rendered view.
type Metadata struct {
	Excerpt, SiteName, Lang, PublishedTime string
}

// Parsed holds a parsed DOM so re-renders (resize, mode toggle) skip
// re-parsing the HTML.
type Parsed struct {
	pagination Pagination
	selection  *Selector
	headLinks  HeadLinks
	doc        *html.Node
	pageURL    *url.URL
	base       *url.URL
	title      string
	article    *readability.Article
	tried      bool
	posts      *html.Node
	info       docs.Info  // non-HTML document, rendered whole
	source     *html.Node // info.Source as a <pre>, parsed on first use
	metadata   *Metadata
	raw        string // the captured HTML, for the source view
}

// Parse parses captured HTML. pageURL is the final URL and resolves
// relative links.
func Parse(rawHTML, pageURL, title string) (*Parsed, error) {
	return ParseWithExtraction(rawHTML, pageURL, title, Extraction{})
}

// Extraction applies site-specific DOM filtering to all rendered formats.
type Extraction struct {
	Select *Selector
	Strip  []Selector
}

// ParseWithExtraction parses a web page and applies site-specific DOM filters.
func ParseWithExtraction(rawHTML, pageURL, title string, extraction Extraction) (*Parsed, error) {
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
	// Collect matches before changing the tree so selectors involving
	// siblings or positions all see the same DOM.
	var remove []*html.Node
	for _, sel := range extraction.Strip {
		remove = append(remove, cascadia.QueryAll(doc, sel.sel)...)
	}
	for _, n := range remove {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
	return &Parsed{raw: rawHTML, doc: doc, pageURL: page, base: base, selection: extraction.Select, title: render.Sanitize(title), pagination: detectPagination(doc, page, base), headLinks: detectHeadLinks(doc, page, base)}, nil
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

// ParsePage parses a loaded page. A non-HTML document (info.Kind is not
// docs.HTML) goes through ParseDocument and ignores extraction; site rules
// apply to web pages only. A web page goes through ParseWithExtraction.
func ParsePage(rawHTML, pageURL, title string, info docs.Info, extraction Extraction) (*Parsed, error) {
	if info.Kind != docs.HTML {
		return ParseDocument(rawHTML, pageURL, title, info)
	}
	return ParseWithExtraction(rawHTML, pageURL, title, extraction)
}

// DocType returns the source document type.
func (p *Parsed) DocType() docs.Kind { return p.info.Kind }

// renderDocument renders a non-HTML document: formatted in reader mode,
// source text in page mode.
func (p *Parsed) renderDocument(mode Mode, opts render.Options) *Result {
	title, byline := firstNonEmpty(p.title, docTitle(p.doc)), render.Sanitize(p.info.Meta.Byline)
	if mode == Page && p.info.Source != "" {
		if p.source == nil {
			doc := &html.Node{Type: html.ElementNode, Data: "pre", DataAtom: atom.Pre}
			doc.AppendChild(&html.Node{Type: html.TextNode, Data: p.info.Source})
			p.source = doc
		}
		return p.result(p.source, opts, title, byline, Page)
	}
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	opts.Document = !opts.Org && docs.HasSource(p.info.Kind)
	return p.result(root, opts, title, byline, Reader)
}

// Source returns the original text of a Markdown, Org or source document, or "".
func (r *Result) Source() string {
	if r.parsed == nil {
		return ""
	}
	return r.parsed.info.Source
}

func (r *Result) Diff() *diffdoc.Patch {
	if r.parsed == nil {
		return nil
	}
	return r.parsed.info.Diff
}

// Lang returns the language alias of a source document, such as "go", or "".
func (r *Result) Lang() string {
	if r.parsed == nil {
		return ""
	}
	return r.parsed.info.Meta.Lang
}

// TitleInBody reports whether a leading heading already displays the title.
func (r *Result) TitleInBody() bool {
	return r.Mode == Reader && r.parsed != nil && r.parsed.info.Meta.TitleInBody
}

func (p *Parsed) extract() *readability.Article {
	if !p.tried {
		p.tried = true
		p.posts = p.extractPosts()
		if p.posts != nil || declaresCollection(p.doc, p.pageURL) {
			return nil
		}
		if art := p.readability(); art.Node != nil {
			art.Node = narrowToLandmark(art.Node)
			min := minArticleRunes
			if p.declaresArticle() || p.hasHeadedArticle() {
				min = minDeclaredArticleRunes
			}
			var sb strings.Builder
			if art.RenderText(&sb) == nil && utf8.RuneCountInString(strings.TrimSpace(sb.String())) >= min && p.plausibleArticle(art.Node, sb.String()) {
				p.article = &art
			}
		}
	}
	return p.article
}

func (p *Parsed) readability() readability.Article {
	parser := readability.NewParser()
	art, _ := parser.ParseDocument(p.doc, p.base)
	if p.metadata == nil {
		m := Metadata{Excerpt: render.Sanitize(art.Excerpt()), SiteName: render.Sanitize(art.SiteName()), Lang: render.Sanitize(art.Language())}
		if t, err := art.PublishedTime(); err == nil {
			m.PublishedTime = t.Format(time.RFC3339Nano)
		}
		p.metadata = &m
	}
	return art
}

func (r *Result) Metadata() Metadata {
	if r.parsed == nil {
		return Metadata{}
	}
	if r.parsed.metadata == nil {
		r.parsed.readability()
	}
	return *r.parsed.metadata
}

// MarkdownLines renders the same subtree and selection with the same link numbers.
func (r *Result) MarkdownLines() []string {
	return r.markdownLines(false)
}

// NotionMarkdownLines renders inline links and omits the separator after fenced blocks.
func (r *Result) NotionMarkdownLines() []string {
	return r.markdownLines(true)
}

func (r *Result) markdownLines(notion bool) []string {
	if r.root == nil {
		return r.Plain
	}
	links := make(map[string]int, len(r.Links))
	for _, l := range r.Links {
		if l.URL != "" {
			links[l.URL] = l.N
		}
	}
	return render.Render(r.root, render.Options{Base: r.parsed.base, Keep: r.keep, MarkdownLinks: links, MarkdownInlineLinks: notion, MarkdownCompactFences: notion}).Plain
}

// Render renders in mode at the given width.
func (p *Parsed) Render(mode Mode, width int, color bool) *Result {
	return p.render(mode, render.Options{Width: width, Base: p.base, Color: color})
}

func (p *Parsed) RenderPalette(mode Mode, width int, color bool, palette string) *Result {
	return p.render(mode, render.Options{Width: width, Base: p.base, Color: color, DiffPalette: palette})
}

// RenderView renders the interactive view with optional images and room for wide tables.
func (p *Parsed) RenderView(mode Mode, width, tableWidth int, img render.ImageFunc, profile colorprofile.Profile) *Result {
	return p.render(mode, render.Options{Width: width, TableWidth: tableWidth, Base: p.base, Color: true, Image: img, Profile: profile})
}

func (p *Parsed) RenderViewDiff(mode Mode, width, tableWidth int, img render.ImageFunc, profile colorprofile.Profile, palette string, expanded map[int]bool, split, hideWhitespace bool) *Result {
	return p.render(mode, render.Options{Width: width, TableWidth: tableWidth, Base: p.base, Color: true, Image: img, Profile: profile, DiffPalette: palette, DiffExpanded: expanded, DiffSplit: split, HideWhitespace: hideWhitespace})
}

// RenderOrg renders the selected view without terminal wrapping or styling.
func (p *Parsed) RenderOrg(mode Mode) *Result {
	return p.render(mode, render.Options{Width: int(^uint(0) >> 1), Base: p.base, Org: true})
}

func (p *Parsed) render(mode Mode, opts render.Options) *Result {
	if p.info.Kind != docs.HTML {
		return p.renderDocument(mode, opts)
	}
	if p.selection != nil {
		return p.renderSelect(*p.selection, opts)
	}
	if mode == Reader {
		art := p.extract()
		if p.posts != nil {
			return p.result(p.posts, opts, firstNonEmpty(p.title, docTitle(p.doc)), "", Reader)
		}
		if art != nil {
			title := firstNonEmpty(render.Sanitize(art.Title()), p.title)
			return p.result(art.Node, opts, title, strings.TrimSpace(render.Sanitize(art.Byline())), Reader)
		}
	}
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	return p.result(root, opts, firstNonEmpty(p.title, docTitle(p.doc)), "", Page)
}

func (p *Parsed) result(root *html.Node, opts render.Options, title, byline string, mode Mode) *Result {
	opts.PDF = p.info.Kind == docs.PDF
	opts.EPUB = p.info.Kind == docs.EPUB
	doc := render.Render(root, opts)
	if p.info.Kind == docs.Diff {
		for k, v := range doc.Anchors {
			if strings.HasPrefix(k, "diff-file-") {
				doc.FileLines = append(doc.FileLines, v)
			}
			if strings.HasPrefix(k, "diff-hunk-") {
				doc.HunkLines = append(doc.HunkLines, v)
			}
		}
		slices.Sort(doc.FileLines)
		slices.Sort(doc.HunkLines)
	}
	return &Result{Doc: doc, Title: title, Byline: byline, Mode: mode, Pagination: p.pagination, HeadLinks: p.headLinks, parsed: p, root: root, keep: opts.Keep, DocType: p.info.Kind, Pages: p.info.Meta.Pages, Chapters: p.info.Meta.Chapters}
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

// Matches reports whether the selector matches an element in the document.
func (p *Parsed) Matches(sel Selector) bool {
	return cascadia.Query(p.doc, sel.sel) != nil
}

// RenderSelect renders only the elements matching sel, in page mode. Link
// numbers equal those of Render(Page, ...) on the same page; links outside
// the selection are absent, so numbers can have gaps.
func (p *Parsed) RenderSelect(sel Selector, width int, color bool) *Result {
	return p.renderSelect(sel, render.Options{Width: width, Base: p.base, Color: color})
}

func (p *Parsed) renderSelect(sel Selector, opts render.Options) *Result {
	root := find(p.doc, atom.Body)
	if root == nil {
		root = p.doc
	}
	opts.Keep = sel.sel.Match
	return p.result(root, opts, firstNonEmpty(p.title, docTitle(p.doc)), "", Page)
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
