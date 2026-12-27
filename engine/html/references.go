package html

import "strings"

var c1 = [32]rune{0x20ac, 0x81, 0x201a, 0x192, 0x201e, 0x2026, 0x2020, 0x2021, 0x2c6, 0x2030, 0x160, 0x2039, 0x152, 0x8d, 0x17d, 0x8f, 0x90, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014, 0x2dc, 0x2122, 0x161, 0x203a, 0x153, 0x9d, 0x17e, 0x178}

func references(s string, attribute bool) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		s = s[i+1:]
		if len(s) > 0 && s[0] == '#' {
			if r, n := numeric(s); n > 0 {
				b.WriteRune(r)
				s = s[n:]
				continue
			}
		} else {
			// The longest named reference has 32 bytes including the semicolon.
			end := 0
			for end < len(s) && end < 32 && (letter(s[end]) || digit(s[end])) {
				end++
			}
			if end < len(s) && s[end] == ';' {
				end++
			}
			for ; end > 0; end-- {
				name := s[:end]
				if attribute && name[end-1] != ';' && end < len(s) && (letter(s[end]) || digit(s[end]) || s[end] == '=') {
					end = 0
					break
				}
				if r, ok := entity[name]; ok {
					b.WriteRune(r)
					break
				}
				if pair, ok := entity2[name]; ok {
					b.WriteRune(pair[0])
					b.WriteRune(pair[1])
					break
				}
			}
			if end > 0 {
				s = s[end:]
				continue
			}
		}
		b.WriteByte('&')
	}
	return b.String()
}
func numeric(s string) (rune, int) {
	start, base := 1, 10
	if len(s) > 1 && (s[1] == 'x' || s[1] == 'X') {
		start = 2
		base = 16
	}
	i, value := start, 0
	for ; i < len(s); i++ {
		c := s[i]
		var d int
		switch {
		case digit(c):
			d = int(c - '0')
		case base == 16 && c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case base == 16 && c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		default:
			d = base
		}
		if d >= base {
			break
		}
		if value <= 0x10ffff {
			value = value*base + d
		}
	}
	if i == start {
		return 0, 0
	}
	if i < len(s) && s[i] == ';' {
		i++
	}
	if value == 0 || value > 0x10ffff || value >= 0xd800 && value <= 0xdfff {
		return '\ufffd', i
	}
	if value >= 0x80 && value <= 0x9f {
		return c1[value-0x80], i
	}
	return rune(value), i
}
