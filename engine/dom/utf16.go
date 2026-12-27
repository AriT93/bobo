package dom

import (
	"unicode/utf16"
	"unicode/utf8"
)

// Strings of scripts can hold half a surrogate pair. As in engine/js, it is
// kept as the three bytes that UTF-8 would use for it.

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// next decodes a code point or half a pair.
func next(s string) (rune, int) {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && n == 1 && len(s) >= 3 && s[0] == 0xed && s[1] >= 0xa0 && s[1] <= 0xbf && s[2]&0xc0 == 0x80 {
		return rune(s[0]&0xf)<<12 | rune(s[1]&0x3f)<<6 | rune(s[2]&0x3f), 3
	}
	return r, n
}

// Units is the length of s in UTF-16 units.
func Units(s string) int {
	if ascii(s) {
		return len(s)
	}
	size := 0
	for len(s) > 0 {
		r, n := next(s)
		if size++; r > 0xffff {
			size++
		}
		s = s[n:]
	}
	return size
}

func toUnits(s string) []uint16 {
	u := make([]uint16, 0, len(s))
	for len(s) > 0 {
		r, n := next(s)
		if r > 0xffff {
			a, b := utf16.EncodeRune(r)
			u = append(u, uint16(a), uint16(b))
		} else {
			u = append(u, uint16(r))
		}
		s = s[n:]
	}
	return u
}

func fromUnits(u []uint16) string {
	b := make([]byte, 0, len(u))
	for i := 0; i < len(u); i++ {
		r := rune(u[i])
		if utf16.IsSurrogate(r) {
			if i+1 < len(u) {
				if p := utf16.DecodeRune(r, rune(u[i+1])); p != utf8.RuneError {
					b = utf8.AppendRune(b, p)
					i++
					continue
				}
			}
			b = append(b, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0xbf, 0x80|byte(r)&0xbf)
			continue
		}
		b = utf8.AppendRune(b, r)
	}
	return string(b)
}

// SliceData cuts s at offsets in UTF-16 units.
func SliceData(s string, start, end int) string {
	if ascii(s) {
		return s[start:end]
	}
	return fromUnits(toUnits(s)[start:end])
}

// spliceData replaces units of s.
func spliceData(s string, offset, count int, data string) string {
	if ascii(s) && (data == "" || data[0] < utf8.RuneSelf) {
		return s[:offset] + data + s[offset+count:]
	}
	u := toUnits(s)
	out := append(make([]uint16, 0, len(u)+len(data)), u[:offset]...)
	return fromUnits(append(append(out, toUnits(data)...), u[offset+count:]...))
}
