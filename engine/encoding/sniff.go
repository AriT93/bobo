package encoding

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Confidence says whether a parser may still change the encoding. A tentative
// one gives way to a later <meta> declaration, which restarts the parse.
type Confidence uint8

const (
	Tentative Confidence = iota
	Certain
)

// Source says which step of the sniffing algorithm chose the encoding.
type Source uint8

const (
	FromBOM Source = iota
	FromTransport
	FromMeta // a <meta> or XML declaration found by the prescan
	FromContent
	FromDefault
)

// SniffOptions are the inputs of the sniffing algorithm besides the bytes.
type SniffOptions struct {
	// Label is the charset parameter of the Content-Type, or empty.
	Label string
	// Default is used when nothing else decides. Nil means windows-1252.
	Default *Encoding
	// DetectUTF8 takes input with valid non-ASCII UTF-8 as UTF-8 when
	// nothing declares an encoding.
	DetectUTF8 bool
}

// Sniffed is the result of Sniff.
type Sniffed struct {
	Encoding   *Encoding
	Confidence Confidence
	Source     Source
}

// PrescanLimit is how much of a document the prescan reads.
const PrescanLimit = 1024

// Sniff is HTML's encoding sniffing algorithm over the first bytes of a
// document: byte order mark, transport label, <meta> prescan and default. Give
// it at least PrescanLimit bytes when the document has that many.
func Sniff(prefix []byte, opts SniffOptions) Sniffed {
	if e, _ := BOMSniff(prefix); e != nil {
		return Sniffed{e, Certain, FromBOM}
	}
	if e, ok := Lookup(opts.Label); ok {
		return Sniffed{e, Certain, FromTransport}
	}
	if e := Prescan(prefix); e != nil {
		return Sniffed{e, Tentative, FromMeta}
	}
	if opts.DetectUTF8 && looksUTF8(prefix) {
		return Sniffed{UTF8, Tentative, FromContent}
	}
	e := opts.Default
	if e == nil {
		e = Windows1252
	}
	return Sniffed{e, Tentative, FromDefault}
}

// looksUTF8 reports whether b is valid UTF-8 with something beyond ASCII. The
// last sequence may be cut off.
func looksUTF8(b []byte) bool {
	found := false
	for len(b) > 0 {
		if b[0] < utf8.RuneSelf {
			b = b[1:]
			continue
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			return found && !utf8.FullRune(b)
		}
		found, b = true, b[n:]
	}
	return found
}

// Prescan looks for a declaration in the first PrescanLimit bytes of an HTML
// document. It returns nil if there is none.
func Prescan(b []byte) *Encoding {
	b = b[:min(len(b), PrescanLimit)]
	switch {
	case bytes.HasPrefix(b, []byte("<\x00?\x00x\x00")):
		return UTF16LE
	case bytes.HasPrefix(b, []byte("\x00<\x00?\x00x")):
		return UTF16BE
	}
	s := scanner{b: b}
	for ; s.i < len(b); s.i++ {
		rest := b[s.i:]
		switch {
		case rest[0] != '<':
		case bytes.HasPrefix(rest, []byte("<!--")):
			// The two hyphens of "<!--" may also end the comment.
			n := bytes.Index(rest[2:], []byte("-->"))
			if n < 0 {
				return xmlEncoding(b)
			}
			s.i += n + 4
		case len(rest) > 5 && lower(string(rest[1:5])) == "meta" && (space(rest[5]) || rest[5] == '/'):
			s.i += 5
			if e := s.meta(); e != nil {
				return e
			}
		case len(rest) > 1 && letter(rest[1]) || len(rest) > 2 && rest[1] == '/' && letter(rest[2]):
			for s.i < len(b) && !space(b[s.i]) && b[s.i] != '>' {
				s.i++
			}
			for {
				if _, _, ok := s.attribute(); !ok {
					break
				}
			}
		case len(rest) > 1 && (rest[1] == '!' || rest[1] == '/' || rest[1] == '?'):
			n := bytes.IndexByte(rest, '>')
			if n < 0 {
				return xmlEncoding(b)
			}
			s.i += n
		}
	}
	return xmlEncoding(b)
}

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func space(c byte) bool  { return c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' ' }

// lower lowercases ASCII only.
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

type scanner struct {
	b []byte
	i int
}

// meta reads the attributes of a <meta> tag and returns what it declares.
func (s *scanner) meta() *Encoding {
	seen := map[string]bool{}
	var pragma, needPragma, declared bool
	var charset *Encoding
	for {
		name, value, ok := s.attribute()
		if !ok {
			break
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "http-equiv":
			pragma = pragma || value == "content-type"
		case "content":
			if e := MetaCharset(value); e != nil && !declared {
				charset, declared, needPragma = e, true, true
			}
		case "charset":
			charset, _ = Lookup(value)
			declared, needPragma = true, false
		}
	}
	// Running out of bytes inside the tag discards it.
	if s.i >= len(s.b) || charset == nil || needPragma && !pragma {
		return nil
	}
	return declaredAs(charset)
}

// declaredAs maps a declaration found in ASCII-readable bytes to the encoding
// it can mean.
func declaredAs(e *Encoding) *Encoding {
	switch {
	case e.utf16():
		return UTF8
	case e == UserDefined:
		return Windows1252
	}
	return e
}

// attribute is HTML's "get an attribute". Names and values are lowercased. ok
// is false at the end of the tag or of the input.
func (s *scanner) attribute() (name, value string, ok bool) {
	b := s.b
	for s.i < len(b) && (space(b[s.i]) || b[s.i] == '/') {
		s.i++
	}
	if s.i >= len(b) || b[s.i] == '>' {
		return "", "", false
	}
	start := s.i
	for ; s.i < len(b); s.i++ {
		c := b[s.i]
		if c == '=' && s.i > start || space(c) {
			break
		}
		if c == '/' || c == '>' {
			return lower(string(b[start:s.i])), "", true
		}
	}
	name = lower(string(b[start:s.i]))
	for s.i < len(b) && space(b[s.i]) {
		s.i++
	}
	if s.i >= len(b) {
		return "", "", false
	}
	if b[s.i] != '=' {
		return name, "", true
	}
	for s.i++; s.i < len(b) && space(b[s.i]); s.i++ {
	}
	if s.i >= len(b) {
		return "", "", false
	}
	switch c := b[s.i]; c {
	case '"', '\'':
		n := bytes.IndexByte(b[s.i+1:], c)
		if n < 0 {
			s.i = len(b)
			return "", "", false
		}
		value = lower(string(b[s.i+1 : s.i+1+n]))
		s.i += n + 2
		return name, value, true
	case '>':
		return name, "", true
	}
	start = s.i
	for ; s.i < len(b); s.i++ {
		if space(b[s.i]) || b[s.i] == '>' {
			return name, lower(string(b[start:s.i])), true
		}
	}
	return "", "", false
}

// MetaCharset is HTML's algorithm for extracting a character encoding from the
// content attribute of a <meta> element. It returns nil if there is none.
func MetaCharset(content string) *Encoding {
	s := lower(content)
	for {
		i := strings.Index(s, "charset")
		if i < 0 {
			return nil
		}
		s = strings.TrimLeft(s[i+len("charset"):], "\t\n\f\r ")
		if strings.HasPrefix(s, "=") {
			break
		}
	}
	s = strings.TrimLeft(s[1:], "\t\n\f\r ")
	if s == "" {
		return nil
	}
	if q := s[0]; q == '"' || q == '\'' {
		end := strings.IndexByte(s[1:], q)
		if end < 0 {
			return nil
		}
		s = s[1 : end+1]
	} else if end := strings.IndexAny(s, "\t\n\f\r ;"); end >= 0 {
		s = s[:end]
	}
	e, _ := Lookup(s)
	return e
}

// xmlEncoding is HTML's "get an XML encoding".
func xmlEncoding(b []byte) *Encoding {
	if !bytes.HasPrefix(b, []byte("<?xml")) {
		return nil
	}
	end := bytes.IndexByte(b, '>')
	if end < 0 {
		return nil
	}
	b = b[:end]
	i := bytes.Index(b, []byte("encoding"))
	if i < 0 {
		return nil
	}
	b = b[i+len("encoding"):]
	skip := func() {
		for len(b) > 0 && b[0] <= ' ' {
			b = b[1:]
		}
	}
	skip()
	if len(b) == 0 || b[0] != '=' {
		return nil
	}
	b = b[1:]
	skip()
	if len(b) == 0 || b[0] != '"' && b[0] != '\'' {
		return nil
	}
	n := bytes.IndexByte(b[1:], b[0])
	if n < 0 {
		return nil
	}
	label := b[1 : n+1]
	if bytes.ContainsFunc(label, func(r rune) bool { return r <= ' ' }) {
		return nil
	}
	e, ok := Lookup(string(label))
	if !ok {
		return nil
	}
	if e.utf16() {
		return UTF8
	}
	return e
}
