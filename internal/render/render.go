// Package render turns an HTML node tree into wrapped terminal lines with
// numbered link markers.
package render

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Link is a numbered hyperlink in a rendered document.
type Link struct {
	Selector string // Nonempty for a page control, not a navigation URL.
	N        int
	URL      string
	Text     string
	Line     int // first line the link appears on, -1 if never emitted
}

// Doc is a rendered page.
type Doc struct {
	Lines        []string // styled lines (ANSI when Options.Color)
	Plain        []string // the same lines without styling, for search
	Links        []Link   // Links[i].N == i+1
	PageHeadings []int    // PDF page heading line indexes
	// Images lists every <img> with a usable source, in document order.
	Images []ImageRef
}

// ImageRef is an image found while rendering.
type ImageRef struct {
	URL string
	Alt string
}

// ImageFunc returns the display lines for an image at most maxCols wide,
// or ok=false to fall back to the alt text.
type ImageFunc func(url string, maxCols int) (lines []string, ok bool)

// Options controls rendering.
type Options struct {
	Width int      // total line width including indentation
	Base  *url.URL // resolves relative links; may be nil
	Color bool
	Org   bool // emit Org headings, lists, blocks, and inline links
	PDF   bool // preserve PDF page headings and links in layout blocks
	// Image, when set, draws images inline (e.g. Kitty placeholders).
	Image ImageFunc
	// Keep, when set, limits output to the subtrees of elements it
	// accepts. The whole tree is still walked, so link numbers equal
	// those of an unfiltered render. Doc.Links then holds only links
	// that appear in kept output, so Links[i].N == i+1 no longer holds.
	Keep func(*html.Node) bool
}

type kind int

const (
	kPlain kind = 1 << iota
	kBold
	kItalic
	kCode
	kLink
	kRef
	kHeading
)

type word struct {
	text  string
	k     kind
	link  int  // link number this word belongs to, 0 for none
	space bool // a space precedes this word
}

type frame struct {
	first, rest string
	used        bool
}

type builder struct {
	opts      Options
	doc       *Doc
	words     []word
	emitted   int // words added and image lines emitted so far
	space     bool
	bold      int
	italic    int
	code      int
	heading   int
	linkN     int
	frames    []frame
	linkByURL map[string]int
	pre       int
	cell      int // cells already emitted in the current table row
	kept      int // depth of Options.Keep matches currently open
}

// Styles used for rendering; exported so the UI can match markers.
var (
	styleHeading = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#e5786d"))
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleItalic  = lipgloss.NewStyle().Italic(true)
	styleCode    = lipgloss.NewStyle().Foreground(lipgloss.Color("#95e454"))
	styleLink    = lipgloss.NewStyle().Foreground(lipgloss.Color("#8ac6f2")).Underline(true)
	styleRef     = lipgloss.NewStyle().Foreground(lipgloss.Color("#857b6f"))
	styleQuote   = lipgloss.NewStyle().Foreground(lipgloss.Color("#857b6f"))
)

// RefMarker is the plain text marker appended after link n.
func RefMarker(n int) string { return "[" + strconv.Itoa(n) + "]" }

// StyledRef is RefMarker(n) as it appears in a colored Doc's Lines.
func StyledRef(n int) string { return styleRef.Render(RefMarker(n)) }

// Render renders the subtree rooted at n.
func Render(n *html.Node, opts Options) *Doc {
	if opts.Width < 20 {
		opts.Width = 20
	}
	b := &builder{opts: opts, doc: &Doc{}, linkByURL: map[string]int{}}
	b.walk(n)
	b.flush()
	if opts.Keep != nil {
		links := b.doc.Links[:0:0]
		for _, l := range b.doc.Links {
			if l.Line >= 0 {
				links = append(links, l)
			}
		}
		b.doc.Links = links
	}
	// Trim trailing blank lines.
	for len(b.doc.Plain) > 0 && strings.TrimSpace(b.doc.Plain[len(b.doc.Plain)-1]) == "" {
		b.doc.Plain = b.doc.Plain[:len(b.doc.Plain)-1]
		b.doc.Lines = b.doc.Lines[:len(b.doc.Lines)-1]
	}
	return b.doc
}

var skip = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true,
	atom.Head: true, atom.Svg: true, atom.Canvas: true, atom.Iframe: true,
	atom.Object: true, atom.Video: true,
	atom.Audio: true, atom.Math: true,
}

// paragraph-level blocks get a blank line around them.
var paraBlocks = map[atom.Atom]bool{
	atom.P: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true,
	atom.H5: true, atom.H6: true, atom.Ul: true, atom.Ol: true, atom.Dl: true,
	atom.Pre: true, atom.Blockquote: true, atom.Table: true, atom.Figure: true,
	atom.Hr: true, atom.Details: true,
}

// line-level blocks start on a new line but add no blank line.
var lineBlocks = map[atom.Atom]bool{
	atom.Div: true, atom.Section: true, atom.Article: true, atom.Header: true,
	atom.Footer: true, atom.Main: true, atom.Nav: true, atom.Aside: true,
	atom.Li: true, atom.Tr: true, atom.Dt: true, atom.Dd: true,
	atom.Figcaption: true, atom.Address: true, atom.Summary: true,
	atom.Form: true, atom.Fieldset: true, atom.Caption: true, atom.Tbody: true,
	atom.Thead: true, atom.Tfoot: true,
}

// muted reports whether output is currently outside every Keep match.
func (b *builder) muted() bool { return b.opts.Keep != nil && b.kept == 0 }

func (b *builder) walk(n *html.Node) {
	if b.opts.Keep != nil && n.Type == html.ElementNode && b.opts.Keep(n) {
		b.flush()
		b.kept++
		defer func() {
			b.flush()
			b.kept--
		}()
	}
	b.walkNode(n)
}

func (b *builder) walkNode(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		if b.pre > 0 {
			return // handled by the <pre> case
		}
		b.text(Sanitize(n.Data))
		return
	case html.DocumentNode:
		b.children(n)
		return
	case html.ElementNode:
	default:
		return
	}
	if skip[n.DataAtom] || Hidden(n) {
		return
	}

	switch n.DataAtom {
	case atom.Br:
		b.flush()
		return
	case atom.Hr:
		b.blank()
		b.emit(strings.Repeat("─", min(b.avail(), 40)), styleQuote)
		b.blank()
		return
	case atom.Img:
		alt := strings.TrimSpace(attr(n, "alt"))
		src := b.imageSource(n)
		if src != "" {
			if !b.muted() {
				b.doc.Images = append(b.doc.Images, ImageRef{URL: src, Alt: alt})
			}
			if b.opts.Image != nil && b.pre == 0 {
				if lines, ok := b.opts.Image(src, b.avail()); ok {
					b.imageBlock(lines, alt)
					return
				}
			}
		}
		if alt != "" {
			b.add("[img: "+alt+"]", kItalic, true)
		}
		return
	case atom.Input, atom.Textarea, atom.Select, atom.Button:
		typ := strings.ToLower(attr(n, "type"))
		if typ == "hidden" {
			return
		}
		label := firstNonEmpty(attr(n, "aria-label"), attr(n, "placeholder"), attr(n, "name"), n.Data)
		if n.DataAtom == atom.Button {
			label = firstNonEmpty(textContent(n), "button")
		}
		if typ == "submit" || typ == "button" || typ == "reset" {
			label = firstNonEmpty(attr(n, "value"), typ)
		}
		if typ == "password" {
			label = "password"
		}
		if typ == "checkbox" || typ == "radio" {
			label = typ + " " + label
		}
		prev := b.linkN
		if id := attr(n, "data-bobo-id"); id != "" && attr(n, "disabled") == "" && !hasAttr(n, "disabled") {
			num := len(b.doc.Links) + 1
			b.doc.Links = append(b.doc.Links, Link{N: num, Text: Sanitize(label), Selector: "[data-bobo-id=\"" + id + "\"]", Line: -1})
			b.linkN = num
		} else {
			b.linkN = 0
		}
		b.add("["+Sanitize(label)+"]", kItalic, true)
		if b.linkN != 0 {
			b.add(RefMarker(b.linkN), kRef, false)
		}
		b.linkN = prev
		return
	case atom.Table:
		if b.table(n) {
			return
		}
	case atom.Pre:
		b.blank()
		b.pre++
		if b.opts.Org {
			b.emit("#+begin_example", styleCode)
		}
		if b.opts.PDF {
			b.pdfLayoutBlock(n)
		} else {
			b.preBlock(textContent(n))
		}
		if b.opts.Org {
			b.emit("#+end_example", styleCode)
		}
		b.pre--
		b.blank()
		return
	}

	para, line := paraBlocks[n.DataAtom], lineBlocks[n.DataAtom]
	switch {
	case para:
		b.blank()
	case line:
		b.flush()
	}

	pushed := 0
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		if b.opts.PDF && n.DataAtom == atom.H2 && !b.muted() {
			b.doc.PageHeadings = append(b.doc.PageHeadings, len(b.doc.Plain))
		}
		level := int(n.Data[1] - '0')
		b.heading++
		marker := "#"
		if b.opts.Org {
			marker = "*"
		}
		b.add(strings.Repeat(marker, level), kHeading, true)
		b.space = true
		defer func() { b.heading-- }()
	case atom.B, atom.Strong, atom.Th, atom.Dt, atom.Summary:
		b.bold++
		defer func() { b.bold-- }()
	case atom.I, atom.Em, atom.Cite, atom.Figcaption:
		b.italic++
		defer func() { b.italic-- }()
	case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
		b.code++
		defer func() { b.code-- }()
	case atom.Blockquote:
		b.push("│ ", "│ ")
		pushed++
	case atom.Dd:
		b.push("    ", "    ")
		pushed++
	case atom.Li:
		bullet := "• "
		if b.opts.Org {
			bullet = "- "
		}
		if p := n.Parent; p != nil && p.DataAtom == atom.Ol {
			bullet = strconv.Itoa(listIndex(n)) + ". "
		}
		b.push(bullet, strings.Repeat(" ", runewidth.StringWidth(bullet)))
		pushed++
	case atom.Ul, atom.Ol:
		if nestedList(n) {
			b.push("  ", "  ")
			pushed++
		}
	case atom.Tr:
		b.cell = 0
	case atom.Td:
		if b.cell > 0 {
			b.add("│", kPlain, true)
		}
		b.cell++
	case atom.A:
		if isPermalink(n) {
			return
		}
		if href := b.resolve(attr(n, "href")); href != "" {
			if b.opts.Org {
				b.add(orgLink(href, textContent(n)), kPlain, b.space)
				return
			}
			prev := b.linkN
			b.linkN = b.linkNumber(href, textContent(n))
			before := b.emitted
			b.children(n)
			// Anchors with no visible output (icon links, whitespace) get no marker.
			if b.linkN != 0 && b.emitted > before {
				b.add(RefMarker(b.linkN), kRef, false)
			}
			b.linkN = prev
			return
		}
	}

	if n.DataAtom == atom.Th {
		if b.cell > 0 {
			b.add("│", kPlain, true)
		}
		b.cell++
	}

	b.children(n)

	switch {
	case para:
		b.blank()
	case line:
		b.flush()
	}
	for range pushed {
		b.pop()
	}
}

func (b *builder) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.walk(c)
	}
}

// text adds whitespace-collapsed words.
func (b *builder) text(s string) {
	if s == "" {
		return
	}
	if isSpace(rune(s[0])) {
		b.space = true
	}
	fields := strings.Fields(s)
	for i, f := range fields {
		b.add(f, 0, i > 0 || b.space)
	}
	if len(fields) > 0 {
		b.space = isSpace(rune(s[len(s)-1]))
	}
}

func (b *builder) add(text string, k kind, space bool) {
	if k == 0 {
		switch {
		case b.heading > 0:
			k = kHeading
		case b.linkN != 0:
			k = kLink
		case b.code > 0:
			k = kCode
		case b.bold > 0:
			k = kBold
		case b.italic > 0:
			k = kItalic
		default:
			k = kPlain
		}
	}
	if len(b.words) == 0 {
		space = false
	}
	link := b.linkN
	b.words = append(b.words, word{text: text, k: k, link: link, space: space})
	b.emitted++
	b.space = false
}

func (b *builder) push(first, rest string) {
	b.flush()
	b.frames = append(b.frames, frame{first: first, rest: rest})
}

func (b *builder) pop() {
	b.flush()
	b.frames = b.frames[:len(b.frames)-1]
}

// prefix returns the indentation for the next line and marks first-line
// prefixes as used.
func (b *builder) prefix(consume bool) string {
	var sb strings.Builder
	for i := range b.frames {
		f := &b.frames[i]
		if f.used {
			sb.WriteString(f.rest)
		} else {
			sb.WriteString(f.first)
			if consume {
				f.used = true
			}
		}
	}
	return sb.String()
}

func (b *builder) avail() int {
	w := b.opts.Width - runewidth.StringWidth(b.prefix(false))
	if w < 10 {
		w = 10
	}
	return w
}

// flush wraps pending words into lines.
func (b *builder) flush() {
	if len(b.words) == 0 {
		return
	}
	words := b.words
	b.words = nil
	b.space = false

	var plain, styled strings.Builder
	width := 0
	var lineLinks []int
	avail := b.avail()
	emitLine := func() {
		b.emitRaw(plain.String(), styled.String(), lineLinks)
		plain.Reset()
		styled.Reset()
		width = 0
		lineLinks = nil
		avail = b.avail()
	}
	place := func(w word, sep int) {
		if sep == 1 {
			plain.WriteByte(' ')
			styled.WriteByte(' ')
		}
		plain.WriteString(w.text)
		styled.WriteString(b.style(w.text, w.k))
		width += sep + runewidth.StringWidth(w.text)
		if w.link != 0 {
			lineLinks = append(lineLinks, w.link)
		}
	}
	// Words not preceded by a space (e.g. a link marker or trailing
	// punctuation after markup) wrap together with the previous word.
	for _, g := range groupWords(words) {
		gw := 0
		for _, w := range g {
			gw += runewidth.StringWidth(w.text)
		}
		sep := 0
		if g[0].space && width > 0 {
			sep = 1
		}
		if width > 0 && width+sep+gw > avail {
			emitLine()
			sep = 0
		}
		if gw <= avail-width-sep {
			for i, w := range g {
				if i == 0 {
					place(w, sep)
				} else {
					place(w, 0)
				}
			}
			continue
		}
		// The group is wider than a line: place words one by one and
		// hard-split any single word that does not fit.
		for i, w := range g {
			s := 0
			if i == 0 {
				s = sep
			}
			ww := runewidth.StringWidth(w.text)
			if width > 0 && width+s+ww > avail {
				emitLine()
				s = 0
			}
			for ww > avail-width && width == 0 {
				head := runewidth.Truncate(w.text, avail, "")
				if head == "" {
					break
				}
				place(word{text: head, k: w.k, link: w.link}, 0)
				emitLine()
				w.text = strings.TrimPrefix(w.text, head)
				ww = runewidth.StringWidth(w.text)
			}
			if w.text != "" {
				place(w, s)
			}
		}
	}
	if width > 0 {
		emitLine()
	}
}

func (b *builder) style(s string, k kind) string {
	if !b.opts.Color {
		return s
	}
	switch k {
	case kHeading:
		return styleHeading.Render(s)
	case kBold:
		return styleBold.Render(s)
	case kItalic:
		return styleItalic.Render(s)
	case kCode:
		return styleCode.Render(s)
	case kLink:
		return styleLink.Render(s)
	case kRef:
		return styleRef.Render(s)
	}
	return s
}

// emitRaw appends one line with the current prefix.
func (b *builder) emitRaw(plain, styled string, links []int) {
	if b.muted() {
		return
	}
	p := b.prefix(true)
	sp := p
	if b.opts.Color && strings.Contains(p, "│") {
		sp = styleQuote.Render(p)
	}
	line := len(b.doc.Plain)
	b.doc.Plain = append(b.doc.Plain, p+plain)
	b.doc.Lines = append(b.doc.Lines, sp+styled)
	for _, n := range links {
		if l := &b.doc.Links[n-1]; l.Line < 0 {
			l.Line = line
		}
	}
}

func (b *builder) emit(s string, st lipgloss.Style) {
	b.flush()
	styled := s
	if b.opts.Color {
		styled = st.Render(s)
	}
	b.emitRaw(s, styled, nil)
}

// blank ensures the output ends with exactly one blank line.
func (b *builder) blank() {
	b.flush()
	if b.muted() {
		return
	}
	if n := len(b.doc.Plain); n == 0 || strings.TrimSpace(b.doc.Plain[n-1]) == "" {
		return
	}
	p := strings.TrimRight(b.prefix(false), " ")
	if b.opts.Color && p != "" {
		b.doc.Lines = append(b.doc.Lines, styleQuote.Render(p))
	} else {
		b.doc.Lines = append(b.doc.Lines, p)
	}
	b.doc.Plain = append(b.doc.Plain, p)
}

func (b *builder) preBlock(s string) {
	s = strings.TrimRight(strings.TrimLeft(s, "\n"), "\n \t")
	b.push("  ", "  ")
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.ReplaceAll(strings.TrimRight(ln, " \t\r"), "\t", "    ")
		b.emit(ln, styleCode)
	}
	b.pop()
}

func (b *builder) linkNumber(href, text string) int {
	if n, ok := b.linkByURL[href]; ok {
		return n
	}
	n := len(b.doc.Links) + 1
	b.doc.Links = append(b.doc.Links, Link{N: n, URL: href, Text: strings.Join(strings.Fields(text), " "), Line: -1})
	b.linkByURL[href] = n
	return n
}

func (b *builder) resolve(href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	lower := strings.ToLower(href)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if b.opts.Base != nil {
		u = b.opts.Base.ResolveReference(u)
	}
	return u.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return Sanitize(a.Val)
		}
	}
	return ""
}

// Hidden reports whether markup or inline styles hide the node.
func Hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if a.Val == "true" {
				return true
			}
		case "style":
			s := strings.ReplaceAll(strings.ToLower(a.Val), " ", "")
			if strings.Contains(s, "display:none") || strings.Contains(s, "visibility:hidden") {
				return true
			}
		}
	}
	return false
}

func textContent(n *html.Node) string {
	var sb strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(Sanitize(n.Data))
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Br {
			sb.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return sb.String()
}

func listIndex(li *html.Node) int {
	start := 1
	if s, err := strconv.Atoi(attr(li.Parent, "start")); err == nil {
		start = s
	}
	i := 0
	for c := li.Parent.FirstChild; c != nil && c != li; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Li {
			i++
		}
	}
	return start + i
}

func nestedList(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Li {
			return true
		}
	}
	return false
}

func isSpace(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' }

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// groupWords splits words into runs that must stay on one line.
func groupWords(words []word) [][]word {
	var groups [][]word
	for _, w := range words {
		if len(groups) == 0 || w.space {
			groups = append(groups, []word{w})
		} else {
			groups[len(groups)-1] = append(groups[len(groups)-1], w)
		}
	}
	return groups
}

// isPermalink reports whether n is a fragment-only anchor whose text is a
// lone symbol such as a pilcrow or hash, as added next to headings.
func isPermalink(n *html.Node) bool {
	if !strings.HasPrefix(strings.TrimSpace(attr(n, "href")), "#") {
		return false
	}
	t := []rune(strings.TrimSpace(textContent(n)))
	if len(t) == 0 {
		return true
	}
	return len(t) == 1 && !unicode.IsLetter(t[0]) && !unicode.IsDigit(t[0])
}

// imageSource picks the best source URL for an <img>: src, then lazy-load
// attributes, then the first srcset candidate. Tiny data: placeholders
// used by lazy loaders are skipped in favor of the real source.
func (b *builder) imageSource(n *html.Node) string {
	cands := []string{attr(n, "src"), attr(n, "data-src"), attr(n, "data-original")}
	if ss := firstNonEmpty(attr(n, "srcset"), attr(n, "data-srcset")); ss != "" {
		if f := strings.Fields(strings.Split(ss, ",")[0]); len(f) > 0 {
			cands = append(cands, f[0])
		}
	}
	for _, c := range cands {
		c = strings.TrimSpace(c)
		if c == "" || (strings.HasPrefix(c, "data:") && len(c) < 200) {
			continue
		}
		if strings.HasPrefix(c, "data:image/") {
			return c
		}
		u, err := url.Parse(c)
		if err != nil {
			continue
		}
		if b.opts.Base != nil {
			u = b.opts.Base.ResolveReference(u)
		}
		if u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "file" {
			return u.String()
		}
	}
	return ""
}

// imageBlock emits pre-rendered image lines as their own block. The plain
// text carries the alt text on the first line so search still finds it.
func (b *builder) imageBlock(lines []string, alt string) {
	b.flush()
	if b.muted() {
		return
	}
	b.emitted += len(lines)
	for i, l := range lines {
		plain := ""
		if i == 0 && alt != "" {
			plain = "[img: " + alt + "]"
		}
		p := b.prefix(true)
		b.doc.Plain = append(b.doc.Plain, p+plain)
		b.doc.Lines = append(b.doc.Lines, p+l)
	}
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}
