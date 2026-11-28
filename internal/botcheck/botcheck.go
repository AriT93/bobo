// Package botcheck detects bot-challenge and human-verification pages. The
// TUI shows a hint for them, and -dump exits 5. bobo never tries to get past
// a challenge.
package botcheck

import "strings"

// phrases are matched case-insensitively against a page's title and first
// lines. They mark a page that asks for a human check.
var phrases = []string{
	"unusual traffic", "are you a robot", "are you human", "verify you are human", "not a robot", "captcha",
	"prove your humanity", "just a moment",
}

// maxLines is how many rendered lines after the title are checked.
const maxLines = 5

// Looks reports whether a loaded page looks like a bot or captcha check. It
// reads the title and the first few rendered lines only, so an article that
// mentions a captcha deeper in the text does not match.
func Looks(title string, lines []string) bool {
	var sb strings.Builder
	sb.WriteString(title)
	for i, l := range lines {
		if i == maxLines {
			break
		}
		sb.WriteString("\n")
		sb.WriteString(l)
	}
	text := strings.ToLower(sb.String())
	for _, p := range phrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}
