package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type dumpPaging struct {
	limit, offset int
}

type linePage struct {
	body              string
	start, end, total int // rune positions in the full body
}

// pageLines keeps complete lines, including their original line endings. An
// offset inside a line selects that line, unless the line is longer than
// limit: such a line is split after its last space within limit (or at
// limit when it has none), and an offset inside it is used as is, so every
// page makes progress. A zero limit means unlimited.
func pageLines(body string, offset, limit int) linePage {
	total := utf8.RuneCountInString(body)
	if offset >= total {
		return linePage{start: total, end: total, total: total}
	}
	if offset == 0 && (limit == 0 || limit >= total) {
		return linePage{body: body, end: total, total: total}
	}

	startByte, start := 0, 0
	for start < offset {
		lineBytes := lineSize(body[startByte:])
		lineEnd := start + utf8.RuneCountInString(body[startByte:startByte+lineBytes])
		if lineEnd > offset {
			if limit > 0 && lineEnd-start > limit {
				startByte += len(string([]rune(body[startByte : startByte+lineBytes])[:offset-start]))
				start = offset
			}
			break
		}
		startByte += lineBytes
		start = lineEnd
	}
	if limit == 0 || limit >= total-start {
		return linePage{body: body[startByte:], start: start, end: total, total: total}
	}

	endByte, end := startByte, start
	for endByte < len(body) {
		lineBytes := lineSize(body[endByte:])
		chars := utf8.RuneCountInString(body[endByte : endByte+lineBytes])
		if chars > limit-(end-start) {
			break
		}
		endByte += lineBytes
		end += chars
	}
	if end == start {
		endByte, end = splitLine(body[startByte:startByte+lineSize(body[startByte:])], limit)
		endByte += startByte
		end += start
	}
	return linePage{body: body[startByte:endByte], start: start, end: end, total: total}
}

// splitLine cuts the first limit runes of an over-long line after its last
// space, or at limit when there is none. It returns the cut in bytes and
// runes.
func splitLine(line string, limit int) (int, int) {
	cut, runes, space, spaceRunes := 0, 0, 0, 0
	for i, r := range line {
		if runes == limit {
			break
		}
		cut, runes = i+utf8.RuneLen(r), runes+1
		if r == ' ' {
			space, spaceRunes = cut, runes
		}
	}
	if space > 0 {
		return space, spaceRunes
	}
	return cut, runes
}

func lineSize(s string) int {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return i + 1
	}
	return len(s)
}

func (p dumpPaging) write(w io.Writer, body string) error {
	if p == (dumpPaging{}) {
		_, err := io.WriteString(w, body)
		return err
	}
	page := pageLines(body, p.offset, p.limit)
	if _, err := io.WriteString(w, page.body); err != nil {
		return err
	}
	if page.end < page.total {
		// One added line break puts the trailer on its own line, even when
		// the chunk ends inside a split line. Readers remove both.
		_, err := fmt.Fprintf(w, "\n[truncated: %d of %d chars; next -offset %d]\n", page.end-page.start, page.total, page.end)
		return err
	}
	return nil
}
