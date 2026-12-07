package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

// documentNode handles markup specific to the Markdown and Org converters.
func (b *builder) documentNode(n *html.Node) bool {
	switch n.DataAtom {
	case atom.P:
		if hasClass(n, "bobo-diff-context") {
			s := textContent(n)
			b.emitRaw(s, b.style(s, kDim), nil)
			return true
		}
	case atom.Span:
		if b.heading > 0 && hasClass(n, "tags") {
			b.headingTags(strings.Join(strings.Fields(textContent(n)), " "))
			return true
		}
	case atom.A:
		href := attr(n, "href")
		switch {
		case hasClass(n, "footnote-backref"):
			return true
		case strings.HasPrefix(href, "#fn:"), strings.HasPrefix(href, "#footnote-"):
			if n.Parent != nil && n.Parent.DataAtom == atom.Sup {
				b.add("[^"+textContent(n)+"]", kDim, b.space)
				return true
			}
		}
	case atom.Div:
		if hasClass(n, "bobo-diff-prose") {
			prev := b.docStyle
			b.docStyle |= kDiffProse
			b.children(n)
			b.docStyle = prev
			return true
		}
		if hasClass(n, "bobo-diff-generated") {
			idx, _ := strconv.Atoi(attr(n, "data-file"))
			if !b.opts.DiffExpanded[idx] {
				lines, _ := strconv.Atoi(attr(n, "data-lines"))
				b.emit(fmt.Sprintf("generated · %d lines hidden", lines), styleQuote)
				href := "bobo-diff-expand:" + strconv.Itoa(idx)
				link := b.linkNumber(href, "expand generated file")
				b.linkN = link
				b.add("expand generated file", kLink, true)
				b.add(RefMarker(link), kRef, true)
				b.linkN = 0
				return true
			}
			b.children(n)
			return true
		}
		if hasClass(n, "footnote-definition") {
			b.orgFootnote(n)
			return true
		}
		if hasClass(n, "footnote") || hasClass(n, "footnotes") {
			b.blank()
			b.emit("Footnotes", styleBold)
		}
	case atom.Hr:
		if n.Parent != nil && (hasClass(n.Parent, "footnote") || hasClass(n.Parent, "footnotes")) {
			return true
		}
	}
	if k := documentInlineKindWithDiff(n, b.docStyle&kDiffProse != 0); k != 0 {
		prev := b.docStyle
		b.docStyle |= k
		b.children(n)
		b.docStyle = prev
		return true
	}
	return false
}

func (b *builder) orgFootnote(n *html.Node) {
	b.blank()
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.DataAtom != atom.Sup {
			b.walk(child)
			continue
		}
		marker := "[^" + strings.TrimSpace(textContent(child)) + "] "
		b.push(marker, strings.Repeat(" ", runewidth.StringWidth(marker)))
		defer b.pop()
	}
}

func documentInlineKind(n *html.Node) kind {
	return documentInlineKindWithDiff(n, false)
}

func documentInlineKindWithDiff(n *html.Node, inDiffProse bool) kind {
	switch n.DataAtom {
	case atom.S, atom.Strike:
		return kStrike
	case atom.U:
		return kUnderline
	case atom.Ins:
		if inDiffProse {
			return kUnderline | kBold | kDiffAdd
		}
		return kUnderline
	case atom.Del:
		if inDiffProse {
			return kStrike | kDiffDel
		}
		return kStrike
	case atom.Span:
		switch {
		case hasClass(n, "timestamp"), hasClass(n, "bobo-unresolved"), hasClass(n, "bobo-diff-paragraph-label"):
			return kDim
		case hasClass(n, "todo"):
			if hasClass(n, "status-done") {
				return kDone
			}
			return kTodo
		}
	}
	return 0
}

func (b *builder) documentStyle() kind {
	k := b.docStyle
	if b.heading > 0 {
		k |= kHeading
	}
	if b.bold > 0 {
		k |= kBold
	}
	if b.italic > 0 {
		k |= kItalic
	}
	if b.code > 0 {
		k |= kCode
	}
	if b.linkN != 0 {
		k |= kLink
	}
	return k
}

func documentStyle(s string, k kind, color bool, palette string) string {
	st := lipgloss.NewStyle()
	if color {
		switch {
		case k&kLink != 0:
			st = styleLink
		case k&kTodo != 0:
			st = st.Foreground(lipgloss.Color("#e3b341"))
		case k&kDone != 0:
			st = st.Foreground(lipgloss.Color("#3fb950"))
		case k&kCode != 0:
			st = styleCode
		case k&kHeading != 0:
			st = styleHeading
		}
	}
	if k&kDiffAdd != 0 && color {
		fg, bg := "#2ea043", "#183b25"
		if palette == "blue-orange" {
			fg, bg = "#58a6ff", "#15344a"
		}
		st = st.Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg))
	}
	if k&kDiffDel != 0 && color {
		fg, bg := "#f85149", "#482126"
		if palette == "blue-orange" {
			fg, bg = "#e3a64b", "#49321d"
		}
		st = st.Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg))
	}
	return st.Bold(k&(kHeading|kBold|kTodo|kDone|kDiffAdd) != 0).
		Italic(k&kItalic != 0).Underline(k&(kLink|kUnderline) != 0).
		Strikethrough(k&kStrike != 0).Faint(k&kDim != 0).Render(s)
}

func (b *builder) headingTags(tags string) {
	b.flush()
	if b.muted() || tags == "" {
		return
	}
	i := len(b.doc.Plain) - 1
	width := runewidth.StringWidth(tags)
	if i >= 0 && b.opts.Width-runewidth.StringWidth(b.doc.Plain[i])-width >= 2 {
		pad := strings.Repeat(" ", b.opts.Width-runewidth.StringWidth(b.doc.Plain[i])-width)
		b.doc.Plain[i] += pad + tags
		b.doc.Lines[i] += pad + b.style(tags, kDim)
		return
	}
	if pad := b.avail() - width; pad >= 0 {
		b.emitRaw(strings.Repeat(" ", pad)+tags, strings.Repeat(" ", pad)+b.style(tags, kDim), nil)
		return
	}
	for i, tag := range strings.Fields(tags) {
		b.add(tag, kDim, i > 0)
	}
}

var alertStyles = map[string]struct {
	label string
	color string
}{
	"NOTE":      {"Note", "#58a6ff"},
	"TIP":       {"Tip", "#3fb950"},
	"IMPORTANT": {"Important", "#a371f7"},
	"WARNING":   {"Warning", "#e3b341"},
	"CAUTION":   {"Caution", "#f85149"},
}

func (b *builder) documentAlert(alert string) {
	if style, ok := alertStyles[alert]; ok {
		b.emit(style.label, styleBold.Foreground(lipgloss.Color(style.color)))
	}
}

func (b *builder) documentImage(src, alt string, link int, add func(string, kind, int)) {
	label := "[image: " + firstNonEmpty(alt, "image") + "]"
	if link == 0 && src != "" {
		link = b.linkNumber(src, firstNonEmpty(alt, "image"))
		add(label, kLink, link)
		add(RefMarker(link), kRef, link)
		return
	}
	add(label, kItalic, link)
}

func (b *builder) documentPre(n *html.Node) {
	source := strings.TrimSuffix(strings.ReplaceAll(textContent(n), "\r\n", "\n"), "\n")
	source = strings.ReplaceAll(source, "\t", "    ")
	lines := strings.Split(source, "\n")
	if hasClass(n, "bobo-diff") {
		b.diffListingNode(n, lines)
		return
	}
	if hasClass(n, "bobo-source") {
		b.sourceListing(attr(n, "data-lang"), source, lines)
		return
	}
	if hasClass(n, "bobo-verse") {
		for _, line := range lines {
			b.emitRaw(line, line, nil)
		}
		return
	}
	lang := ""
	if c := n.FirstChild; c != nil && c.DataAtom == atom.Code {
		for _, class := range strings.Fields(attr(c, "class")) {
			if s, ok := strings.CutPrefix(class, "language-"); ok {
				lang = s
				break
			}
		}
	}

	label := firstNonEmpty(lang, "Code")
	if hasClass(n, "example") {
		label = "Example"
	}
	width := ansi.StringWidthWc(label) + 2
	for _, line := range lines {
		width = max(width, ansi.StringWidthWc(line))
	}
	width = min(width, b.avail()-4)
	label = ansi.TruncateWc(label, width-1, "…")
	b.emit("┌─ "+label+" "+strings.Repeat("─", width-1-ansi.StringWidthWc(label))+"┐", styleQuote)
	var formatter chroma.Formatter
	var tokens [][]chroma.Token
	if b.opts.Color {
		formatter = codeFormatter(b.opts.Profile)
		if formatter != nil {
			tokens = codeTokens(lang, source)
		}
	}
	for i, line := range lines {
		var lineTokens []chroma.Token
		if i < len(tokens) {
			lineTokens = tokens[i]
		}
		b.codeRows(line, width, formatter, lineTokens)
	}
	b.emit("└"+strings.Repeat("─", width+2)+"┘", styleQuote)
}

func (b *builder) diffListingNode(n *html.Node, lines []string) {
	lang := attr(n, "data-lang")
	var formatter chroma.Formatter
	var tokens [][]chroma.Token
	if b.opts.Color && len(strings.Join(lines, "\n")) <= maxHighlight {
		formatter = codeFormatter(b.opts.Profile)
		if formatter != nil {
			tokens = codeTokens(lang, strings.Join(lines, "\n"))
		}
	}
	rows := []*html.Node{}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && hasClass(c, "bobo-diff-line") {
			rows = append(rows, c)
		}
	}
	oldDigits, newDigits := 1, 1
	for _, row := range rows {
		oldDigits = max(oldDigits, len(attr(row, "data-old")))
		newDigits = max(newDigits, len(attr(row, "data-new")))
	}
	if b.opts.DiffSplit {
		b.diffSplitListing(rows, lines, lang, tokens, formatter, oldDigits, newDigits)
		return
	}
	for i, line := range lines {
		if b.opts.HideWhitespace && i < len(rows) && hasClass(rows[i], "whitespace-only") {
			if hasClass(rows[i], "add") {
				continue
			}
			if i+1 < len(rows) && hasClass(rows[i+1], "add") {
				oldNo, newNo := attr(rows[i], "data-old"), attr(rows[i], "data-new")
				g := fmt.Sprintf("%*s %*s │   ", oldDigits, oldNo, newDigits, newNo)
				b.emitRaw(g+textContent(rows[i]), b.style(g, kDim)+textContent(rows[i]), nil)
				continue
			}
		}
		op, mark, style := "context", " ", kind(0)
		if i < len(rows) && hasClass(rows[i], "add") || strings.HasPrefix(line, "+") {
			op, mark, style = "add", "+", kDone
		}
		if i < len(rows) && hasClass(rows[i], "del") || strings.HasPrefix(line, "-") {
			op, mark, style = "del", "−", kTodo
		}
		_ = op
		oldNo, newNo := "", ""
		if i < len(rows) {
			oldNo, newNo = attr(rows[i], "data-old"), attr(rows[i], "data-new")
		}
		oldNo, newNo = blankZero(oldNo), blankZero(newNo)
		oldNo = strings.Repeat(" ", max(0, oldDigits-len(oldNo))) + oldNo
		newNo = strings.Repeat(" ", max(0, newDigits-len(newNo))) + newNo
		gutter := oldNo + " " + newNo + " │ " + mark + " "
		text := line
		var styled strings.Builder
		if i < len(rows) {
			text = textContent(rows[i])
			for c := rows[i].FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					styled.WriteString(b.diffSyntax(c.Data, lang, formatter, style))
					continue
				}
				k := style
				if hasClass(c, "removed-word") {
					k |= kStrike
				}
				if hasClass(c, "added-word") {
					k |= kUnderline | kBold
				}
				styled.WriteString(b.diffSyntax(textContent(c), lang, formatter, k))
			}
		}
		if styled.Len() == 0 {
			colored := text
			if i < len(tokens) && formatter != nil && text != "" {
				rowTokens := tokens[i]
				colored = formatCodeRow(text, formatter, &rowTokens)
			}
			if b.opts.Color && style != 0 {
				bg := "#183b25"
				if style == kTodo {
					bg = "#482126"
				}
				if b.opts.DiffPalette == "blue-orange" {
					bg = "#15344a"
					if style == kTodo {
						bg = "#49321d"
					}
				}
				styled.WriteString(lipgloss.NewStyle().Background(lipgloss.Color(bg)).Render(colored))
			} else {
				styled.WriteString(colored)
			}
		}
		rowStyled := styled.String()
		if b.opts.Color && style != 0 {
			bg := "#183b25"
			if style == kTodo {
				bg = "#482126"
			}
			if b.opts.DiffPalette == "blue-orange" {
				bg = "#15344a"
				if style == kTodo {
					bg = "#49321d"
				}
			}
			rowStyled = lipgloss.NewStyle().Background(lipgloss.Color(bg)).Render(rowStyled)
		}
		marker := b.style(mark, style)
		if b.opts.DiffPalette == "blue-orange" {
			c := "#58a6ff"
			if style == kTodo {
				c = "#e3a64b"
			}
			if b.opts.Color {
				marker = lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render(mark)
			}
		}
		b.emitRaw(gutter+text, b.style(oldNo+" "+newNo+" │ ", kDim)+marker+" "+rowStyled, nil)
	}
}

func (b *builder) diffSyntax(text, lang string, formatter chroma.Formatter, style kind) string {
	if formatter != nil && text != "" {
		rows := codeTokens(lang, text)
		if len(rows) > 0 {
			tokens := rows[0]
			text = formatCodeRow(text, formatter, &tokens)
		}
	}
	if !b.opts.Color && style&(kStrike|kUnderline|kBold) != 0 {
		st := lipgloss.NewStyle().Strikethrough(style&kStrike != 0).Underline(style&kUnderline != 0).Bold(style&kBold != 0)
		return st.Render(text)
	}
	return b.style(text, style)
}

func (b *builder) diffRowContent(row *html.Node, lang string, formatter chroma.Formatter, style kind) string {
	if row == nil {
		return ""
	}
	var out strings.Builder
	for c := row.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			out.WriteString(b.diffSyntax(c.Data, lang, formatter, style))
			continue
		}
		k := style
		if hasClass(c, "removed-word") {
			k |= kStrike
		}
		if hasClass(c, "added-word") {
			k |= kUnderline | kBold
		}
		out.WriteString(b.diffSyntax(textContent(c), lang, formatter, k))
	}
	return out.String()
}

func (b *builder) diffSplitListing(rows []*html.Node, lines []string, lang string, tokens [][]chroma.Token, formatter chroma.Formatter, oldDigits, newDigits int) {
	cell := max(20, (b.avail()-3)/2)
	pairedAdds := make(map[int]bool)
	for i := 0; i < len(rows); {
		op := "context"
		left, right := rows[i], rows[i]
		if hasClass(rows[i], "add") && pairedAdds[i] {
			i++
			continue
		}
		if hasClass(rows[i], "del") {
			op = "del"
			right = nil
			if pair, err := strconv.Atoi(attr(rows[i], "data-pair")); err == nil && pair > 0 && pair-1 < len(rows) && hasClass(rows[pair-1], "add") {
				right = rows[pair-1]
				pairedAdds[pair-1] = true
			}
		}
		if left != nil && hasClass(left, "add") {
			op = "add"
			left = nil
			right = rows[i]
		}
		leftText, leftNo := "", ""
		rightText, rightNo := "", ""
		if left != nil {
			leftText = textContent(left)
			leftNo = attr(left, "data-old")
		}
		if right != nil {
			rightText = textContent(right)
			rightNo = attr(right, "data-new")
		}
		leftNo, rightNo = blankZero(leftNo), blankZero(rightNo)
		oldMark, newMark := " ", " "
		white := left != nil && right != nil && hasClass(left, "whitespace-only") && hasClass(right, "whitespace-only") && b.opts.HideWhitespace
		if white {
			op = "context"
		}
		if left != nil && hasClass(left, "del") && !white {
			oldMark = "−"
		}
		if right != nil && hasClass(right, "add") && !white {
			newMark = "+"
		}
		leftPlain := fmt.Sprintf("%*s %s %s", oldDigits, leftNo, oldMark, ansi.TruncateWc(leftText, max(0, cell-oldDigits-3), "…"))
		rightPlain := fmt.Sprintf("%*s %s %s", newDigits, rightNo, newMark, ansi.TruncateWc(rightText, max(0, cell-newDigits-3), "…"))
		leftKind, rightKind := kind(0), kind(0)
		if left != nil && hasClass(left, "del") && !white {
			leftKind = kTodo
		}
		if right != nil && hasClass(right, "add") && !white {
			rightKind = kDone
		}
		leftCode, rightCode := b.diffRowContent(left, lang, formatter, leftKind), b.diffRowContent(right, lang, formatter, rightKind)
		leftPrefix := fmt.Sprintf("%*s %s ", oldDigits, leftNo, oldMark)
		rightPrefix := fmt.Sprintf("%*s %s ", newDigits, rightNo, newMark)
		leftStyled, rightStyled := b.style(leftPrefix, kDim)+leftCode, b.style(rightPrefix, kDim)+rightCode
		leftStyled = ansi.TruncateWc(leftStyled, cell, "")
		rightStyled = ansi.TruncateWc(rightStyled, cell, "")
		if left != nil && op == "del" && b.opts.Color {
			bg := "#482126"
			if b.opts.DiffPalette == "blue-orange" {
				bg = "#49321d"
			}
			leftStyled = lipgloss.NewStyle().Background(lipgloss.Color(bg)).Render(leftStyled)
		}
		if right != nil && op == "add" && b.opts.Color {
			bg := "#183b25"
			if b.opts.DiffPalette == "blue-orange" {
				bg = "#15344a"
			}
			rightStyled = lipgloss.NewStyle().Background(lipgloss.Color(bg)).Render(rightStyled)
		}
		pad := strings.Repeat(" ", max(0, cell-runewidth.StringWidth(leftPlain)))
		b.emitRaw(leftPlain+pad+" │ "+rightPlain, leftStyled+pad+b.style(" │ ", kDim)+rightStyled, nil)
		i++
	}
}

func blankZero(s string) string {
	if s == "0" {
		return ""
	}
	return s
}

func (b *builder) codeRows(line string, width int, formatter chroma.Formatter, tokens []chroma.Token) {
	for {
		head := ansi.TruncateWc(line, width, "")
		pad := strings.Repeat(" ", width-ansi.StringWidthWc(head))
		styled := head
		if len(tokens) > 0 && head != "" {
			styled = formatCodeRow(head, formatter, &tokens)
		}
		b.emitRaw("│ "+head+pad+" │", b.style("│ ", kDim)+styled+pad+b.style(" │", kDim), nil)
		if len(head) == len(line) {
			return
		}
		line = line[len(head):]
	}
}

func codeFormatter(profile colorprofile.Profile) chroma.Formatter {
	switch profile {
	case colorprofile.TrueColor:
		return formatters.TTY16m
	case colorprofile.ANSI256:
		return formatters.TTY256
	case colorprofile.ANSI:
		return formatters.TTY16
	default:
		return nil
	}
}

func codeTokens(lang, source string) [][]chroma.Token {
	if lang == "" || source == "" {
		return nil
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return nil
	}
	it, err := lexer.Tokenise(source)
	if err != nil {
		return nil
	}
	return slices.Collect(chroma.SplitTokensIntoLines(it))
}

var codeTheme = styles.Get("github-dark")

// formatCodeRow consumes exactly the source bytes in a wrapped row so the
// lexer can keep its state across both source lines and display wraps.
func formatCodeRow(row string, formatter chroma.Formatter, tokens *[]chroma.Token) string {
	rest := row
	pieces := func(yield func(chroma.Token) bool) {
		for len(*tokens) > 0 && rest != "" {
			token := &(*tokens)[0]
			piece := chroma.Token{Type: token.Type, Value: token.Value[:min(len(rest), len(token.Value))]}
			if !strings.HasPrefix(rest, piece.Value) {
				return
			}
			rest = rest[len(piece.Value):]
			token.Value = token.Value[len(piece.Value):]
			if token.Value == "" {
				*tokens = (*tokens)[1:]
			}
			if piece.Value != "" && !yield(piece) {
				return
			}
		}
	}
	var buf strings.Builder
	if err := formatter.Format(&buf, codeTheme, pieces); err != nil || rest != "" {
		*tokens = nil
		return row
	}
	return buf.String()
}

// maxHighlight is the largest source listing that is colored; a larger one
// is shown with line numbers only, since lexing it would stall the UI.
const maxHighlight = 2 << 20

// sourceListing shows a whole source file: a line-number gutter, then each
// line wrapped to the width, colored when the terminal has color. A
// wrapped continuation gets a blank gutter so numbers match the file.
func (b *builder) sourceListing(lang, source string, lines []string) {
	digits := len(strconv.Itoa(len(lines)))
	gutter := digits + 3 // "NNN │ "
	width := max(b.avail()-gutter, 10)
	b.doc.SourceGutter = gutter
	var formatter chroma.Formatter
	var tokens [][]chroma.Token
	if b.opts.Color && len(source) <= maxHighlight {
		formatter = codeFormatter(b.opts.Profile)
		if formatter != nil {
			tokens = codeTokens(lang, source)
		}
	}
	for i, line := range lines {
		var lineTokens []chroma.Token
		if i < len(tokens) {
			lineTokens = tokens[i]
		}
		b.anchor("L" + strconv.Itoa(i+1))
		num := fmt.Sprintf("%*d │ ", digits, i+1)
		cont := strings.Repeat(" ", digits) + " ┆ "
		first, col := true, 0
		for {
			head := ansi.TruncateWc(line, width, "")
			styled := head
			if len(lineTokens) > 0 && head != "" {
				styled = formatCodeRow(head, formatter, &lineTokens)
			}
			g := num
			if !first {
				g = cont
			}
			if line == "" {
				g = strings.TrimRight(g, " ")
			}
			b.sourceRow(SourcePos{Line: i + 1, Col: col})
			b.emitRaw(g+head, b.style(g, kDim)+styled, nil)
			if len(head) == len(line) || head == "" {
				break
			}
			line, first = line[len(head):], false
			col += utf8.RuneCountInString(head)
		}
	}
}

// sourceRow records the file position of the next emitted line.
func (b *builder) sourceRow(pos SourcePos) {
	if b.muted() {
		return
	}
	for len(b.doc.SourceRows) < len(b.doc.Plain) {
		b.doc.SourceRows = append(b.doc.SourceRows, SourcePos{})
	}
	b.doc.SourceRows = append(b.doc.SourceRows, pos)
}
