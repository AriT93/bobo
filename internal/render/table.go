package render

import (
	"strings"

	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// minCol is the narrowest a column may be shrunk to when a table is too
// wide for the text width. A table that cannot fit at this width falls
// back to the per-row form.
const minCol = 4

// table renders n as aligned columns. It returns false, without emitting
// anything, when the table is nested, has no cells, or cannot fit the text
// width even at minCol per column in a dump. The caller then uses the
// per-row fallback. In the interactive view, overwide rows can be clipped
// by the viewport while keeping their columns aligned.
func (b *builder) table(n *html.Node) bool {
	rows := tableRows(n)
	if len(rows) == 0 {
		return false
	}
	cellNodes := make([][]*html.Node, len(rows))
	ncols := 0
	hdr := false
	for ri, tr := range rows {
		for c := tr.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || (c.DataAtom != atom.Td && c.DataAtom != atom.Th) || Hidden(c) {
				continue
			}
			if containsTable(c) {
				return false
			}
			if b.opts.MarkdownLinks != nil && (spansCells(c, "colspan") || spansCells(c, "rowspan")) {
				return false
			}
			cellNodes[ri] = append(cellNodes[ri], c)
			if ri == 0 && c.DataAtom == atom.Th {
				hdr = true
			}
		}
		ncols = max(ncols, len(cellNodes[ri]))
	}
	if ncols == 0 || (b.opts.Document && ncols*5+1 > b.avail()) {
		return false
	}

	// Cells are built in document order, the same order the fallback walk
	// uses, so link numbers match whichever form is emitted.
	cells := make([][][]word, len(rows))
	for ri := range rows {
		for _, c := range cellNodes[ri] {
			cells[ri] = append(cells[ri], b.cellSegs(c))
		}
	}

	if b.opts.MarkdownLinks != nil {
		b.markdownTable(cells, ncols, hdr)
		return true
	}
	if b.opts.Document {
		b.documentTable(cellNodes, cells, ncols, hdr)
		return true
	}
	if b.opts.Org {
		b.orgTable(cells, hdr)
		return true
	}

	widths := make([]int, ncols)
	for _, row := range cells {
		for ci, segs := range row {
			widths[ci] = max(widths[ci], segsWidth(segs))
		}
	}
	for i := range widths {
		widths[i] = max(widths[i], 1)
	}
	avail := b.avail()
	total := sumWidths(widths) + 3*(ncols-1)
	if b.opts.TableWidth > 0 {
		// Let the table extend right. Keep enough room for usable cells
		// even when the viewport has to clip the end of each row.
		avail = max(avail, b.opts.TableWidth-runewidth.StringWidth(b.prefix(false)), min(total, ncols*minCol+3*(ncols-1)))
	} else if total > avail && ncols*minCol+3*(ncols-1) > avail {
		return false
	}
	if total > avail {
		for total > avail {
			mi := 0
			for i := range widths {
				if widths[i] > widths[mi] {
					mi = i
				}
			}
			if widths[mi] <= 1 {
				return false
			}
			widths[mi]--
			total--
		}
	}

	b.blank()
	for ri, row := range cells {
		b.emitTableRow(row, widths)
		if ri == 0 && hdr {
			b.emitTableRule(widths)
		}
	}
	b.blank()
	return true
}

// emitTableRow writes one aligned row. Cells wider than their column are
// cut with an ellipsis. Links are reported only if their text or marker
// survives the cut.
func (b *builder) emitTableRow(row [][]word, widths []int) {
	var plain, styled strings.Builder
	var links []int
	for ci, w := range widths {
		var segs []word
		if ci < len(row) {
			segs = truncSegs(row[ci], w)
		}
		if ci > 0 {
			plain.WriteString(" │ ")
			styled.WriteString(" │ ")
		}
		used := 0
		for _, s := range segs {
			plain.WriteString(s.text)
			styled.WriteString(b.style(s.text, s.k))
			used += runewidth.StringWidth(s.text)
			if s.link != 0 {
				links = append(links, s.link)
			}
		}
		if ci < len(widths)-1 {
			pad := strings.Repeat(" ", w-used)
			plain.WriteString(pad)
			styled.WriteString(pad)
		}
	}
	b.emitRaw(plain.String(), styled.String(), links)
}

// emitTableRule writes the line under a header row.
func (b *builder) emitTableRule(widths []int) {
	var sb strings.Builder
	for ci, w := range widths {
		if ci > 0 {
			sb.WriteString("─┼─")
		}
		sb.WriteString(strings.Repeat("─", w))
	}
	s := sb.String()
	styled := s
	if b.opts.Color {
		styled = styleQuote.Render(s)
	}
	b.emitRaw(s, styled, nil)
}

// orgTable writes an Org table. Org tables take their full width, so
// cells are not shortened. Pipes in cell text are escaped.
func (b *builder) orgTable(cells [][][]word, hdr bool) {
	ncols := 0
	for _, row := range cells {
		ncols = max(ncols, len(row))
	}
	for _, row := range cells {
		for _, segs := range row {
			for i := range segs {
				segs[i].text = strings.ReplaceAll(segs[i].text, "|", `\vert{}`)
			}
		}
	}
	widths := make([]int, ncols)
	for _, row := range cells {
		for ci, segs := range row {
			widths[ci] = max(widths[ci], segsWidth(segs))
		}
	}
	for i := range widths {
		widths[i] = max(widths[i], 1)
	}

	b.blank()
	for ri, row := range cells {
		var plain, styled strings.Builder
		plain.WriteString("|")
		styled.WriteString("|")
		for ci, w := range widths {
			var segs []word
			if ci < len(row) {
				segs = row[ci]
			}
			plain.WriteString(" ")
			styled.WriteString(" ")
			used := 0
			for _, s := range segs {
				plain.WriteString(s.text)
				styled.WriteString(b.style(s.text, s.k))
				used += runewidth.StringWidth(s.text)
			}
			pad := strings.Repeat(" ", w-used+1)
			plain.WriteString(pad + "|")
			styled.WriteString(pad + "|")
		}
		b.emitRaw(plain.String(), styled.String(), nil)
		if ri == 0 && hdr {
			parts := make([]string, ncols)
			for ci, w := range widths {
				parts[ci] = strings.Repeat("-", w+2)
			}
			rule := "|" + strings.Join(parts, "+") + "|"
			b.emitRaw(rule, rule, nil)
		}
	}
	b.blank()
}

// cellSegs returns the styled words of a table cell. Links get numbers
// and a marker, as in running text. Whitespace collapses to single
// spaces.
func (b *builder) cellSegs(cell *html.Node) []word {
	var segs []word
	pending := false
	add := func(text string, k kind, link int) {
		if b.opts.MarkdownLinks != nil || b.opts.Document {
			segs = append(segs, word{text: text, k: k, link: link, space: pending && len(segs) > 0})
			pending = false
			return
		}
		if pending && len(segs) > 0 {
			segs = append(segs, word{text: " ", k: k})
		}
		pending = false
		segs = append(segs, word{text: text, k: k, link: link})
	}
	base := kPlain
	if cell.DataAtom == atom.Th {
		base = kBold
	}
	var walk func(n *html.Node, k kind, link int)
	walk = func(n *html.Node, k kind, link int) {
		switch n.Type {
		case html.TextNode:
			s := Sanitize(n.Data)
			fields := strings.Fields(s)
			if len(fields) == 0 {
				pending = pending || s != ""
				return
			}
			if isSpace(rune(s[0])) {
				pending = true
			}
			for i, f := range fields {
				if i > 0 {
					pending = true
				}
				add(f, k, link)
			}
			if isSpace(rune(s[len(s)-1])) {
				pending = true
			}
			return
		case html.ElementNode:
		default:
			return
		}
		if skip[n.DataAtom] || Hidden(n) {
			return
		}
		if b.opts.Document {
			k |= documentInlineKind(n)
		}
		setKind := func(next kind) {
			if b.opts.Document {
				k |= next
			} else {
				k = next
			}
		}
		switch n.DataAtom {
		case atom.Br:
			pending = true
			return
		case atom.Img:
			if b.opts.Document {
				src, alt := b.imageSource(n), strings.TrimSpace(attr(n, "alt"))
				if src != "" && !b.muted() {
					b.doc.Images = append(b.doc.Images, ImageRef{URL: src, Alt: alt})
				}
				b.documentImage(src, alt, link, add)
				return
			}
			if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
				add("[img: "+alt+"]", kItalic, link)
			}
			return
		case atom.B, atom.Strong, atom.Th:
			setKind(kBold)
		case atom.I, atom.Em, atom.Cite:
			setKind(kItalic)
		case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
			if b.opts.MarkdownLinks != nil {
				if s := strings.Join(strings.Fields(textContent(n)), " "); s != "" {
					add(markdownCodeSpan(s), kMarkdown, link)
				}
				return
			}
			setKind(kCode)
		case atom.A:
			href := b.resolve(attr(n, "href"))
			if href != "" && !isPermalink(n) {
				if b.opts.MarkdownLinks != nil {
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						walk(c, kLink, b.opts.MarkdownLinks[href])
					}
					return
				}
				if b.opts.Org {
					add(orgLink(href, textContent(n)), kPlain, link)
					return
				}
				num := b.linkNumber(href, textContent(n))
				before := len(segs)
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					linkKind := kLink
					if b.opts.Document {
						linkKind |= k
					}
					walk(c, linkKind, num)
				}
				if len(segs) > before {
					pending = false
					segs = append(segs, word{text: RefMarker(num), k: kRef, link: num})
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, k, link)
		}
	}
	for c := cell.FirstChild; c != nil; c = c.NextSibling {
		walk(c, base, 0)
	}
	return segs
}

// orgLink returns an Org bracket link with brackets in the URL and label
// escaped.
func orgLink(href, text string) string {
	label := strings.Join(strings.Fields(text), " ")
	if label == "" {
		label = href
	}
	href = strings.NewReplacer("[", "%5B", "]", "%5D", "\n", "%0A", "\r", "%0D").Replace(href)
	label = strings.NewReplacer("[", "\\[", "]", "\\]").Replace(label)
	return "[[" + href + "][" + label + "]]"
}

// tableRows returns the tr elements of a table, including those inside
// thead, tbody and tfoot, in document order.
func tableRows(n *html.Node) []*html.Node {
	var rows []*html.Node
	var f func(*html.Node)
	f = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || skip[c.DataAtom] || Hidden(c) {
				continue
			}
			switch c.DataAtom {
			case atom.Tr:
				rows = append(rows, c)
			case atom.Thead, atom.Tbody, atom.Tfoot:
				f(c)
			}
		}
	}
	f(n)
	return rows
}

// containsTable reports whether n or a descendant is a table.
func containsTable(n *html.Node) bool {
	if n.Type == html.ElementNode && n.DataAtom == atom.Table {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if containsTable(c) {
			return true
		}
	}
	return false
}

// truncSegs returns the leading words of segs that fit in w display cells.
// A cut word ends with an ellipsis.
func truncSegs(segs []word, w int) []word {
	var out []word
	used := 0
	for _, s := range segs {
		sw := runewidth.StringWidth(s.text)
		if used+sw <= w {
			out = append(out, s)
			used += sw
			continue
		}
		if rem := w - used; rem > 0 {
			s.text = runewidth.Truncate(s.text, rem, "…")
			out = append(out, s)
		} else if len(out) > 0 {
			last := &out[len(out)-1]
			last.text = runewidth.Truncate(last.text, runewidth.StringWidth(last.text)-1, "") + "…"
		}
		return out
	}
	return out
}

func segsWidth(segs []word) int {
	n := 0
	for _, s := range segs {
		n += runewidth.StringWidth(s.text)
	}
	return n
}

func sumWidths(ws []int) int {
	n := 0
	for _, w := range ws {
		n += w
	}
	return n
}
