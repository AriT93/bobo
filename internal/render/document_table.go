package render

import (
	"strings"

	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
)

func (b *builder) documentTable(nodes [][]*html.Node, cells [][][]word, ncols int, header bool) {
	avail := b.avail()
	widths := make([]int, ncols)
	align := make([]string, ncols)
	for i := range widths {
		widths[i] = 2
	}
	for ri, row := range cells {
		for ci, cell := range row {
			width := 0
			for _, w := range cell {
				if w.space {
					width++
				}
				width += runewidth.StringWidth(w.text)
			}
			widths[ci] = max(widths[ci], min(avail, width))
			if align[ci] == "" {
				align[ci] = cellAlignment(nodes[ri][ci])
			}
		}
	}
	for total := sumWidths(widths) + 3*ncols + 1; total > avail; total-- {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		widths[widest]--
	}

	b.blank()
	b.documentTableRule(widths, "┌", "┬", "┐")
	for ri, row := range cells {
		b.documentTableRow(row, widths, align)
		if ri < len(cells)-1 {
			if ri == 0 && header {
				b.documentTableRule(widths, "╞", "╪", "╡")
			} else {
				b.documentTableRule(widths, "├", "┼", "┤")
			}
		}
	}
	b.documentTableRule(widths, "└", "┴", "┘")
	b.blank()
}

func cellAlignment(n *html.Node) string {
	if align := strings.ToLower(attr(n, "align")); align != "" {
		return align
	}
	for _, decl := range strings.Split(attr(n, "style"), ";") {
		if prop, value, ok := strings.Cut(decl, ":"); ok && strings.EqualFold(strings.TrimSpace(prop), "text-align") {
			return strings.ToLower(strings.TrimSpace(value))
		}
	}
	return ""
}

func (b *builder) documentTableRule(widths []int, left, cross, right string) {
	parts := make([]string, len(widths))
	rule := "─"
	if left == "╞" {
		rule = "═"
	}
	for i, width := range widths {
		parts[i] = strings.Repeat(rule, width+2)
	}
	b.emit(left+strings.Join(parts, cross)+right, styleQuote)
}

func (b *builder) documentTableRow(row [][]word, widths []int, align []string) {
	columns := make([][][]word, len(widths))
	height := 1
	for ci, words := range row {
		wrapWords(words, func() int { return widths[ci] }, func(line []word) {
			columns[ci] = append(columns[ci], line)
		})
		height = max(height, len(columns[ci]))
	}
	for i := range height {
		var plain, styled strings.Builder
		var links []int
		plain.WriteString("│")
		styled.WriteString(b.style("│", kDim))
		for ci, width := range widths {
			var text, ansiText string
			if col := columns[ci]; i < len(col) {
				var cellLinks []int
				text, ansiText, cellLinks = b.renderWords(col[i])
				links = append(links, cellLinks...)
			}
			pad := max(0, width-runewidth.StringWidth(text))
			left := 0
			switch align[ci] {
			case "right":
				left = pad
			case "center":
				left = pad / 2
			}
			before, after := strings.Repeat(" ", left+1), strings.Repeat(" ", pad-left+1)
			plain.WriteString(before + text + after + "│")
			styled.WriteString(before + ansiText + after + b.style("│", kDim))
		}
		b.emitRaw(plain.String(), styled.String(), links)
	}
}
