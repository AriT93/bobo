package render

import (
	"regexp"
	"strings"
	"unicode"
)

// escSeq matches whole terminal escape sequences, in 7-bit (ESC) and 8-bit
// (C1) form: OSC strings (BEL, ST, or end-of-text terminated), CSI sequences,
// and other two-byte ESC sequences. Stripping them whole keeps their
// payload from showing up as stray text.
var escSeq = regexp.MustCompile(`(?s)(?:\x1b\]|\x{9d})[^\x07\x1b\x{9c}]*(?:\x07|\x1b\\|\x{9c})?` +
	`|(?:\x1b[PX^_]|[\x{90}\x{98}\x{9e}\x{9f}])[^\x1b\x{9c}]*(?:\x1b\\|\x{9c})?` +
	`|(?:\x1b\[|\x{9b})[0-?]*[ -/]*[@-~]?` +
	`|\x1b[ -/]*[0-~]?`)

// Sanitize removes terminal control content from untrusted text: escape
// sequences, C0 and C1 control characters, DEL, and bidi overrides. Tab and newline are
// kept. Call it before adding any application styling.
func Sanitize(s string) string {
	if !strings.ContainsFunc(s, isControl) {
		return s
	}
	s = escSeq.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if isControl(r) && r != '\t' && r != '\n' {
			return -1
		}
		return r
	}, s)
}

// isControl also takes the characters that reorder the text after them, which
// can make a link or a file name read as another one.
func isControl(r rune) bool {
	return unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}
