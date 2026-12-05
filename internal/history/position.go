package history

import (
	"math"
	"sort"
	"strings"
)

// AnchorLen is the number of characters kept as a position anchor.
const AnchorLen = 40

// Anchor returns the reading position for a view whose top visible
// document line is top: the first non-blank line at or below top, and the
// first AnchorLen characters of it with runs of spaces collapsed.
func Anchor(plain []string, top int) (int, string) {
	if top < 0 {
		top = 0
	}
	for i := top; i < len(plain); i++ {
		if a := norm(plain[i]); a != "" {
			if r := []rune(a); len(r) > AnchorLen {
				a = strings.TrimRight(string(r[:AnchorLen]), " ")
			}
			return i, a
		}
	}
	return top, ""
}

// Locate finds a saved position in a new render of the same page. It
// returns the line where anchor starts, choosing the occurrence nearest to
// line when there are several. The search ignores line breaks, so it finds
// the anchor after the text was wrapped at another width. Without a match
// it returns line clamped to the document.
func Locate(plain []string, line int, anchor string) int {
	if len(plain) == 0 {
		return 0
	}
	clamped := min(max(line, 0), len(plain)-1)
	anchor = norm(anchor)
	if anchor == "" {
		return clamped
	}
	if match := locate(plain, line, anchor, " "); match >= 0 {
		return match
	}
	// Hard-wrapped words, including unspaced CJK, can gain a space
	// at a different point in the new render. Try again without spaces.
	if match := locate(plain, line, strings.ReplaceAll(anchor, " ", ""), ""); match >= 0 {
		return match
	}
	return clamped
}

func locate(plain []string, line int, anchor, separator string) int {
	text, starts, lines := joinLines(plain, separator)
	best, bestDist := -1, 0
	for off := 0; ; {
		i := strings.Index(text[off:], anchor)
		if i < 0 {
			break
		}
		at := off + i
		n := lineAt(starts, lines, at)
		if d := abs(n - line); best < 0 || d < bestDist {
			best, bestDist = n, d
		}
		off = at + 1
	}
	return best
}

// joinLines joins the nonblank lines of plain, each with its whitespace
// folded, using separator. starts[k] is the byte offset in text where
// plain[lines[k]] begins.
func joinLines(plain []string, separator string) (text string, starts, lines []int) {
	starts = make([]int, 0, len(plain))
	lines = make([]int, 0, len(plain))
	var sb strings.Builder
	for i, l := range plain {
		l = strings.Join(strings.Fields(l), separator)
		if l == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString(separator)
		}
		starts = append(starts, sb.Len())
		lines = append(lines, i)
		sb.WriteString(l)
	}
	return sb.String(), starts, lines
}

// lineAt returns the line holding byte at: the last one starting at or
// before it.
func lineAt(starts, lines []int, at int) int {
	return lines[max(sort.Search(len(starts), func(k int) bool { return starts[k] > at })-1, 0)]
}

// TextOffset returns the byte offset where the first nonblank line at or
// after line begins in the page text with line breaks folded to spaces.
// It is the same at any wrap width, so it marks a place across reflows.
func TextOffset(plain []string, line int) int {
	text, starts, lines := joinLines(plain, " ")
	for k, n := range lines {
		if n >= line {
			return starts[k]
		}
	}
	return len(text)
}

// InLine reports whether text offset off falls inside plain[line].
func InLine(plain []string, line, off int) bool {
	_, starts, lines := joinLines(plain, " ")
	for k, n := range lines {
		if n == line {
			end := math.MaxInt
			if k+1 < len(starts) {
				end = starts[k+1]
			}
			return starts[k] <= off && off < end
		}
	}
	return false
}

// TextAt returns the anchor text that starts at text offset off.
func TextAt(plain []string, off int) string {
	text, _, _ := joinLines(plain, " ")
	if off < 0 || off >= len(text) {
		return ""
	}
	r := []rune(text[off:])
	if len(r) > AnchorLen {
		r = r[:AnchorLen]
	}
	return strings.TrimRight(string(r), " ")
}

// LocateOffset finds anchor in a new render of the same text, choosing
// the occurrence nearest to text offset off. It returns the line holding
// that occurrence and the occurrence's offset, or -1, -1 without a match.
func LocateOffset(plain []string, off int, anchor string) (line, at int) {
	anchor = norm(anchor)
	if anchor == "" {
		return -1, -1
	}
	text, starts, lines := joinLines(plain, " ")
	best, bestDist := -1, 0
	for from := 0; ; {
		i := strings.Index(text[from:], anchor)
		if i < 0 {
			break
		}
		a := from + i
		if d := abs(a - off); best < 0 || d < bestDist {
			best, bestDist = a, d
		}
		from = a + 1
	}
	if best < 0 {
		return -1, -1
	}
	return lineAt(starts, lines, best), best
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
