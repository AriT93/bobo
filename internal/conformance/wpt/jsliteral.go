package wpt

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The encoding tests keep their data in JavaScript literals. literal reads one
// without a JavaScript engine: arrays, objects, strings, numbers, null and
// names looked up in vars. Arrays are []any, objects map[string]any, strings
// string and numbers int. A lone surrogate reads as U+FFFD.
type literal struct {
	src  string
	i    int
	vars map[string]any
}

func (l *literal) skip() {
	for l.i < len(l.src) {
		switch rest := l.src[l.i:]; {
		case strings.IndexByte(" \t\r\n", rest[0]) >= 0:
			l.i++
		case strings.HasPrefix(rest, "//"):
			n := strings.IndexByte(rest, '\n')
			if n < 0 {
				n = len(rest)
			}
			l.i += n
		case strings.HasPrefix(rest, "/*"):
			n := strings.Index(rest, "*/")
			if n < 0 {
				n = len(rest) - 2
			}
			l.i += n + 2
		default:
			return
		}
	}
}

// next consumes c if it comes next.
func (l *literal) next(c byte) bool {
	l.skip()
	if l.i < len(l.src) && l.src[l.i] == c {
		l.i++
		return true
	}
	return false
}

func (l *literal) value() (any, error) {
	l.skip()
	if l.i >= len(l.src) {
		return nil, fmt.Errorf("literal: unexpected end")
	}
	switch c := l.src[l.i]; {
	case c == '[':
		l.i++
		out := []any{}
		for !l.next(']') {
			v, err := l.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			l.next(',')
		}
		return out, nil
	case c == '{':
		l.i++
		out := map[string]any{}
		for !l.next('}') {
			var key string
			if c := l.peek(); c == '\'' || c == '"' {
				s, err := l.str()
				if err != nil {
					return nil, err
				}
				key = s
			} else {
				key = l.word()
			}
			if key == "" || !l.next(':') {
				return nil, l.fail()
			}
			v, err := l.value()
			if err != nil {
				return nil, err
			}
			out[key] = v
			l.next(',')
		}
		return out, nil
	case c == '\'' || c == '"':
		return l.str()
	}
	w := l.word()
	if w == "null" {
		return nil, nil
	}
	if v, ok := l.vars[w]; ok {
		return v, nil
	}
	n, err := strconv.ParseInt(w, 0, 64)
	if err != nil {
		return nil, l.fail()
	}
	return int(n), nil
}

func (l *literal) fail() error {
	return fmt.Errorf("literal: cannot read %q", l.src[l.i:min(len(l.src), l.i+30)])
}

func (l *literal) peek() byte {
	l.skip()
	if l.i < len(l.src) {
		return l.src[l.i]
	}
	return 0
}

func (l *literal) word() string {
	l.skip()
	start := l.i
	for l.i < len(l.src) && (l.src[l.i] == '_' || l.src[l.i] == '-' || isAlnum(l.src[l.i])) {
		l.i++
	}
	return l.src[start:l.i]
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (l *literal) str() (string, error) {
	quote := l.src[l.i]
	l.i++
	var units []uint16
	for l.i < len(l.src) && l.src[l.i] != quote {
		if l.src[l.i] != '\\' {
			start := l.i
			for l.i < len(l.src) && l.src[l.i] != quote && l.src[l.i] != '\\' {
				l.i++
			}
			units = append(units, utf16.Encode([]rune(l.src[start:l.i]))...)
			continue
		}
		if l.i+1 >= len(l.src) {
			return "", l.fail()
		}
		c := l.src[l.i+1]
		l.i += 2
		digits := ""
		switch {
		case c == 'x' && l.i+2 <= len(l.src):
			digits, l.i = l.src[l.i:l.i+2], l.i+2
		case c == 'u' && l.i < len(l.src) && l.src[l.i] == '{':
			end := strings.IndexByte(l.src[l.i:], '}')
			if end < 0 {
				return "", l.fail()
			}
			digits, l.i = l.src[l.i+1:l.i+end], l.i+end+1
		case c == 'u' && l.i+4 <= len(l.src):
			digits, l.i = l.src[l.i:l.i+4], l.i+4
		default:
			if n := strings.IndexByte("ntrf0", c); n >= 0 {
				c = "\n\t\r\f\x00"[n]
			}
			units = append(units, uint16(c))
			continue
		}
		n, err := strconv.ParseUint(digits, 16, 32)
		if err != nil {
			return "", l.fail()
		}
		if n > 0xffff {
			units = utf16.AppendRune(units, rune(n))
		} else {
			units = append(units, uint16(n))
		}
	}
	if l.i >= len(l.src) {
		return "", l.fail()
	}
	l.i++
	return string(utf16.Decode(units)), nil
}
