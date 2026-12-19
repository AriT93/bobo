package render

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var markdownEscape = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "[", `\[`, "]", `\]`, "*", `\*`, "_", `\_`,
	"<", `\<`, ">", `\>`, "~", `\~`, "&", `\&`,
)

// A div styled as inline can contain the punctuation following an anchor.
// Keep its children in the current Markdown line.
func markdownInlineDiv(n *html.Node) bool {
	display := ""
	for declaration := range strings.SplitSeq(attr(n, "style"), ";") {
		if name, value, ok := strings.Cut(declaration, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "display") {
			value, _, _ = strings.Cut(value, "!")
			display = strings.ToLower(strings.TrimSpace(value))
		}
	}
	switch display {
	case "inline", "inline-block", "inline-flex", "inline-grid", "contents":
		return true
	}
	return false
}

var markdownDestinationEscape = strings.NewReplacer(
	`\`, `\\`, "(", `\(`, ")", `\)`, "&", `\&`, "|", "%7C",
)

func (b *builder) closeMarkdownLink(out *strings.Builder, link int) {
	if b.opts.MarkdownInlineLinks {
		out.WriteString("](")
		out.WriteString(markdownDestinationEscape.Replace(b.markdownURLs[link]))
		out.WriteByte(')')
		return
	}
	fmt.Fprintf(out, "][%d]", link)
}

// markdownWords emits links around contiguous runs. An anchor around a block
// becomes one link per line, since Markdown link labels are inline.
func (b *builder) markdownWords(words []word, cell bool) string {
	var out strings.Builder
	link := 0
	for _, w := range words {
		if link != 0 && link != w.link {
			b.closeMarkdownLink(&out, link)
		}
		if w.space {
			out.WriteByte(' ')
		}
		if w.link != 0 && link != w.link {
			out.WriteByte('[')
		}
		link = w.link
		s := w.text
		if w.k != kMarkdown {
			s = markdownEscape.Replace(s)
		}
		if cell {
			s = strings.ReplaceAll(s, "|", `\|`)
		}
		out.WriteString(s)
	}
	if link != 0 {
		b.closeMarkdownLink(&out, link)
	}
	return out.String()
}

func backtickRun(s string) int {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

func markdownCodeSpan(s string) string {
	fence := strings.Repeat("`", backtickRun(s)+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

func (b *builder) markdownPre(n *html.Node) {
	code := strings.TrimSuffix(textContent(n), "\n")
	fence := strings.Repeat("`", max(3, backtickRun(code)+1))
	lang := ""
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom != atom.Code {
			continue
		}
		for _, class := range strings.Fields(attr(c, "class")) {
			if name, ok := strings.CutPrefix(class, "language-"); ok && !strings.ContainsAny(name, "`<>") {
				lang = name
				break
			}
		}
		break
	}
	b.emit(fence+lang, styleCode)
	for _, line := range strings.Split(code, "\n") {
		b.emit(line, styleCode)
	}
	b.emit(fence, styleCode)
	if b.opts.MarkdownCompactFences && !b.muted() {
		// A closing fence already separates the code block from what follows.
		b.markdownFence = len(b.doc.Plain)
	}
}

func spansCells(n *html.Node, key string) bool {
	s := strings.TrimSpace(attr(n, key))
	return s != "" && s != "1"
}

func (b *builder) markdownTable(rows [][][]word, ncols int, header bool) {
	emitRow := func(row [][]word) {
		var line strings.Builder
		line.WriteByte('|')
		for i := range ncols {
			line.WriteByte(' ')
			if i < len(row) {
				line.WriteString(b.markdownWords(row[i], true))
			}
			line.WriteString(" |")
		}
		b.emit(line.String(), styleHeading)
	}
	b.blank()
	if header {
		emitRow(rows[0])
		rows = rows[1:]
	} else {
		emitRow(nil)
	}
	b.emit("|"+strings.Repeat(" --- |", ncols), styleHeading)
	for _, row := range rows {
		emitRow(row)
	}
	b.blank()
}
