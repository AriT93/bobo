package csstest

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// WPT returns the web-platform-tests checkout, or skips the test. The
// checkout only needs the css, dom/nodes and html/rendering directories.
func WPT(t testing.TB) string {
	t.Helper()
	dir := os.Getenv("BOBO_WPT_DIR")
	if dir == "" {
		t.Skip("BOBO_WPT_DIR unset")
	}
	return dir
}

// Files returns the HTML files that match any of the glob patterns, relative
// to the checkout.
func Files(t testing.TB, patterns ...string) map[string]string {
	dir := WPT(t)
	out := map[string]string{}
	for _, p := range patterns {
		names, err := filepath.Glob(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if names == nil {
			t.Logf("no files match %s", p)
		}
		for _, name := range names {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(dir, name)
			out[rel] = string(data)
		}
	}
	return out
}

// Skip marks a JavaScript argument that is not a literal.
type Skip struct{}

var comment = regexp.MustCompile(`(?m)^\s*//.*$|<!--(?s:.*?)-->`)

// Calls finds calls of a JavaScript function and returns their arguments:
// strings, []string for arrays of strings, float64 for numbers, or Skip.
func Calls(src, name string) [][]any {
	src = comment.ReplaceAllString(src, "")
	var out [][]any
	re := regexp.MustCompile(`(^|[^\w.])` + name + `\(`)
	for _, m := range re.FindAllStringIndex(src, -1) {
		if strings.HasSuffix(strings.TrimRight(src[:m[0]+1], " "), "function") {
			continue
		}
		s := scanner{s: src, i: m[1]}
		if args, ok := s.args(); ok {
			out = append(out, args)
		}
	}
	return out
}

// Literal reads the JavaScript literal at the start of s.
func Literal(s string) any {
	sc := scanner{s: s}
	return sc.value()
}

type scanner struct {
	s string
	i int
}

func (s *scanner) space() {
	for s.i < len(s.s) {
		switch {
		case strings.ContainsRune(" \t\r\n", rune(s.s[s.i])):
			s.i++
		case strings.HasPrefix(s.s[s.i:], "/*"):
			end := strings.Index(s.s[s.i:], "*/")
			if end < 0 {
				return
			}
			s.i += end + 2
		case strings.HasPrefix(s.s[s.i:], "//"):
			end := strings.IndexByte(s.s[s.i:], '\n')
			if end < 0 {
				return
			}
			s.i += end
		default:
			return
		}
	}
}

func (s *scanner) args() ([]any, bool) {
	var out []any
	for {
		s.space()
		if s.i >= len(s.s) {
			return nil, false
		}
		if s.s[s.i] == ')' {
			return out, true
		}
		out = append(out, s.value())
		s.space()
		if s.i < len(s.s) && s.s[s.i] == ',' {
			s.i++
		} else if s.i >= len(s.s) || s.s[s.i] != ')' {
			return nil, false
		}
	}
}

// value reads a literal. Anything else is skipped up to the next comma or
// closing bracket at this level.
func (s *scanner) value() any {
	s.space()
	start := s.i
	v := s.literal()
	s.space()
	if v != nil && (s.i >= len(s.s) || strings.ContainsRune(",)]};", rune(s.s[s.i]))) {
		return v
	}
	s.i = start
	depth := 0
	for s.i < len(s.s) {
		switch c := s.s[s.i]; c {
		case '"', '\'', '`':
			if _, ok := s.str(); ok {
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return Skip{}
			}
			depth--
		case ',':
			if depth == 0 {
				return Skip{}
			}
		}
		s.i++
	}
	return Skip{}
}

func (s *scanner) literal() any {
	if s.i >= len(s.s) {
		return nil
	}
	c := s.s[s.i]
	switch {
	case c == '"' || c == '\'' || c == '`':
		out, ok := s.str()
		for ok {
			s.space()
			if s.i >= len(s.s) || s.s[s.i] != '+' {
				return out
			}
			s.i++
			s.space()
			var more string
			if s.i >= len(s.s) {
				return nil
			}
			if more, ok = s.str(); ok {
				out += more
			}
		}
		return nil
	case c == '[':
		s.i++
		list := []string{}
		for {
			s.space()
			if s.i >= len(s.s) {
				return nil
			}
			if s.s[s.i] == ']' {
				s.i++
				return list
			}
			str, ok := s.str()
			if !ok {
				return nil
			}
			list = append(list, str)
			s.space()
			if s.i < len(s.s) && s.s[s.i] == ',' {
				s.i++
			}
		}
	case c == '-' || c >= '0' && c <= '9':
		end := s.i + 1
		for end < len(s.s) && strings.ContainsRune("0123456789.e", rune(s.s[end])) {
			end++
		}
		n, err := strconv.ParseFloat(s.s[s.i:end], 64)
		if err != nil {
			return nil
		}
		s.i = end
		return n
	}
	return nil
}

func (s *scanner) str() (string, bool) {
	quote := s.s[s.i]
	if quote != '"' && quote != '\'' && quote != '`' {
		return "", false
	}
	var b strings.Builder
	for i := s.i + 1; i < len(s.s); i++ {
		c := s.s[i]
		switch {
		case c == quote:
			s.i = i + 1
			return b.String(), true
		case c == '\n' && quote != '`', quote == '`' && strings.HasPrefix(s.s[i:], "${"):
			return "", false
		case c != '\\':
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s.s) {
			return "", false
		}
		hex := func(n int) {
			if i+n < len(s.s) {
				r, _ := strconv.ParseUint(s.s[i+1:i+1+n], 16, 32)
				b.WriteRune(rune(r))
				i += n
			}
		}
		switch s.s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case '0':
			b.WriteByte(0)
		case 'x':
			hex(2)
		case 'u':
			hex(4)
		case '\n':
		default:
			b.WriteByte(s.s[i])
		}
	}
	return "", false
}
