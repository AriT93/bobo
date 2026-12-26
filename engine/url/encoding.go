package url

import (
	"strings"
	"unicode/utf8"
)

const (
	fragmentSet = " \"<>`"
	querySet    = " \"#<>"
	pathSet     = querySet + "?^`{}"
	userSet     = pathSet + "/:;=@[\\]|"
	formSet     = " !\"#$%&'()+,/:;<=>?@[\\]^\x60{|}~"
)

func hex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return -1
}
func escaped(s string) bool { return len(s) >= 3 && hex(s[1]) >= 0 && hex(s[2]) >= 0 }
func decode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && escaped(s[i:]) {
			b.WriteByte(byte(hex(s[i+1])*16 + hex(s[i+2])))
			i += 2
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func encode(s, set string) string {
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c < 32 || c >= 127 || strings.IndexByte(set, c) >= 0 {
			b.WriteByte('%')
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (p *parser) encode(s, set string) string {
	for i, r := range s {
		if r == '%' && !escaped(s[i:]) {
			p.warn("invalid-URL-unit")
		}
		if r < 33 || strings.ContainsRune("\"<>[\\]^`{|}", r) || r >= 127 && r <= 159 || r&65535 >= 65534 || r >= 0xfdd0 && r <= 0xfdef {
			p.warn("invalid-URL-unit")
		}
	}
	return encode(s, set)
}

// Replace each maximal invalid UTF-8 subsequence with U+FFFD.
func scalar(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			for n < len(s) && n < 4 && !utf8.FullRune([]byte(s[:n+1])) {
				n++
			}
		}
		b.WriteRune(r)
		s = s[n:]
	}
	return b.String()
}
