package history

import (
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
	starts := make([]int, 0, len(plain))
	lines := make([]int, 0, len(plain))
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
	text := sb.String()
	best, bestDist := -1, 0
	for off := 0; ; {
		i := strings.Index(text[off:], anchor)
		if i < 0 {
			break
		}
		at := off + i
		// The line holding at is the last one starting at or before it.
		n := lines[sort.Search(len(starts), func(k int) bool { return starts[k] > at })-1]
		if d := abs(n - line); best < 0 || d < bestDist {
			best, bestDist = n, d
		}
		off = at + 1
	}
	return best
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
