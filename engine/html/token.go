// Package html parses HTML into dom trees. Input to the streaming API is UTF-8.
package html

import (
	"bytes"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	a "golang.org/x/net/html/atom"
)

type Attribute = dom.Attribute
type TokenType uint8

const (
	ErrorToken TokenType = iota // EOF
	TextToken
	StartTagToken
	EndTagToken
	SelfClosingTagToken
	CommentToken
	DoctypeToken
	ProcessingInstructionToken
)

type Token struct {
	Type        TokenType
	Data        string
	DataAtom    a.Atom
	Attr        []Attribute
	Target      string
	ForceQuirks bool
}
type State uint8

const (
	Data State = iota
	RCDATA
	RawText
	ScriptData
	Plaintext
	CDATA
)
const whitespace = " \t\r\n\f"

func space(c byte) bool  { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func digit(c byte) bool  { return c >= '0' && c <= '9' }
func lower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 32
				}
			}
			return string(b)
		}
	}
	return s
}
func clean(s string) string { return strings.ReplaceAll(s, "\x00", "\ufffd") }

// Tokenizer keeps only unconsumed input. Next returns false when more input
// is needed. Finish makes EOF available even inside an unfinished token.
type Tokenizer struct {
	buf                 []byte
	pos                 int
	final, done, skipLF bool
	state               State
	endTag              string
	escaped, double     bool
	allowCDATA          bool
	tag                 tagScanner
	comment, inMarkup   bool
	consumed            int // bytes of input turned into tokens
	lines               int // line ends in them
}

func (z *Tokenizer) SetState(state State, lastStartTag string) {
	z.state = state
	z.endTag = lower(lastStartTag)
	z.escaped = false
	z.double = false
}
func (z *Tokenizer) AllowCDATA(allow bool) { z.allowCDATA = allow }
func (z *Tokenizer) Feed(chunk []byte) {
	if z.final {
		return
	}
	if z.skipLF && len(chunk) > 0 {
		if chunk[0] == '\n' {
			chunk = chunk[1:]
		}
		z.skipLF = false
	}
	for len(chunk) > 0 {
		i := bytes.IndexByte(chunk, '\r')
		if i < 0 {
			z.buf = append(z.buf, chunk...)
			break
		}
		z.buf = append(z.buf, chunk[:i]...)
		z.buf = append(z.buf, '\n')
		chunk = chunk[i+1:]
		if len(chunk) == 0 {
			z.skipLF = true
		} else if chunk[0] == '\n' {
			chunk = chunk[1:]
		}
	}
}
func (z *Tokenizer) Finish() { z.final = true }
func (z *Tokenizer) take(n int, t Token) (Token, bool) {
	z.consumed += n
	z.lines += bytes.Count(z.buf[:n], []byte{'\n'})
	z.buf = z.buf[n:]
	z.pos = 0
	z.tag = tagScanner{}
	z.comment = false
	z.inMarkup = false
	if len(z.buf) == 0 {
		z.buf = nil
	}
	return t, true
}
func (z *Tokenizer) text(n int) (Token, bool) {
	s := string(z.buf[:n])
	if z.state != Data && z.state != CDATA {
		s = clean(s)
	}
	if z.state == Data || z.state == RCDATA {
		s = references(s, false)
	}
	return z.take(n, Token{Type: TextToken, Data: s})
}
func (z *Tokenizer) Next() (Token, bool) {
	for {
		b := z.buf
		if len(b) == 0 {
			if z.final && !z.done {
				z.done = true
				return Token{Type: ErrorToken}, true
			}
			return Token{}, false
		}
		if z.tag.pos != 0 {
			if t, ok := z.scanTag(); ok {
				return t, true
			}
			if !z.final {
				return Token{}, false
			}
			z.take(len(b), Token{})
			continue
		}
		if z.comment {
			return z.scanComment()
		}
		if z.inMarkup {
			if z.allowCDATA && len(b) >= 9 && string(b[:9]) == "<![CDATA[" {
				z.take(9, Token{})
				z.state = CDATA
				continue
			}
			return z.markup()
		}
		if z.state == CDATA {
			if i := bytes.Index(b[z.pos:], []byte("]]>")); i >= 0 {
				n := z.pos + i
				t, _ := z.text(n)
				z.take(3, Token{})
				z.state = Data
				if n > 0 {
					return t, true
				}
				continue
			}
			z.pos = max(0, len(b)-2)
		} else if z.state != Data {
			if z.state != Plaintext && z.scanRaw() {
				if z.pos > 0 {
					return z.text(z.pos)
				}
				z.state = Data
				continue
			}
		} else {
			for z.pos < len(b) {
				i := bytes.IndexByte(b[z.pos:], '<')
				if i < 0 {
					z.pos = len(b)
					break
				}
				z.pos += i
				tail := b[z.pos:]
				if len(tail) == 1 || len(tail) == 2 && tail[1] == '/' {
					break
				}
				if letter(tail[1]) || tail[1] == '!' || tail[1] == '?' || tail[1] == '/' {
					if z.pos > 0 {
						return z.text(z.pos)
					}
					if tail[1] == '!' || tail[1] == '?' || tail[1] == '/' && !letter(tail[2]) {
						if len(tail) >= 3 && tail[1] == '/' && tail[2] == '>' {
							z.take(3, Token{})
							break
						}

						z.inMarkup = true
						break
					}
					z.tag.pos = 1
					if tail[1] == '/' {
						z.tag.pos = 2
						z.tag.end = true
					}
					break
				}
				z.pos++
			}
			if len(z.buf) != len(b) || z.tag.pos != 0 || z.inMarkup {
				continue
			}
		}
		if !z.final {
			return Token{}, false
		}
		return z.text(len(b))
	}
}

// Match only a bounded prefix at chunk boundaries. Script escapes switch
// between ordinary, escaped and double-escaped script data.
func (z *Tokenizer) scanRaw() bool {
	b := z.buf
	for z.pos < len(b) {
		c := b[z.pos]
		if c != '<' && !(z.escaped && c == '-') {
			z.pos++
			continue
		}
		s := b[z.pos:]
		if z.state == ScriptData {
			if !z.final && len(s) < 4 {
				return false
			}
			if !z.escaped && bytes.HasPrefix(s, []byte("<!--")) {
				z.escaped = true
				z.pos += 2
				continue
			}
			if z.escaped && bytes.HasPrefix(s, []byte("-->")) {
				z.escaped = false
				z.double = false
				z.pos += 3
				continue
			}
		}
		if c != '<' {
			z.pos++
			continue
		}
		if len(s) == 1 && !z.final {
			return false
		}
		closing := len(s) > 1 && s[1] == '/'
		if !closing && (!z.escaped || z.double) {
			z.pos++
			continue
		}
		start := 1
		if closing {
			start++
		}
		end := start + len(z.endTag)
		if len(s) <= end {
			if !z.final {
				return false
			}
			z.pos++
			continue
		}
		if z.endTag != "" && lower(string(s[start:end])) == z.endTag && (space(s[end]) || s[end] == '/' || s[end] == '>') {
			if closing && !z.double {
				return true
			}
			z.double = !closing
			z.pos += end
			continue
		}
		z.pos++
	}
	return false
}

func (z *Tokenizer) markup() (Token, bool) {
	b := z.buf
	if len(b) < 9 && !z.final && bytes.IndexByte(b, '>') < 0 {
		return Token{}, false
	}
	if bytes.HasPrefix(b, []byte("<!--")) {
		z.comment = true
		z.pos = 4
		return z.scanComment()
	}
	doctype := len(b) >= 9 && lower(string(b[:9])) == "<!doctype"
	if z.pos < 2 {
		z.pos = 2
	}
	i := bytes.IndexByte(b[z.pos:], '>')
	if i < 0 && !z.final {
		z.pos = len(b)
		return Token{}, false
	}
	end := len(b)
	used := end
	if i >= 0 {
		end = z.pos + i
		used = end + 1
	}
	if doctype {
		return z.take(used, readDoctype(clean(string(b[9:end])), i < 0))
	}
	s := clean(string(b[2:end]))
	if b[1] == '?' {
		target := 0
		for target < len(s) && (letter(s[target]) || s[target] == '_' || target > 0 && (digit(s[target]) || s[target] == '-')) {
			target++
		}
		if target > 0 && !strings.HasPrefix(lower(s[:target]), "xml") && (target == len(s) || space(s[target]) || s[target] == '?') {
			if i < 0 {
				z.take(used, Token{})
				return z.Next()
			}
			return z.take(used, Token{Type: ProcessingInstructionToken, Target: s[:target], Data: strings.TrimSuffix(strings.TrimLeft(s[target:], whitespace), "?")})
		}
		if s == "" && i < 0 {
			z.take(used, Token{})
			return z.Next()
		}
		s = "?" + s
	}
	return z.take(used, Token{Type: CommentToken, Data: s})
}
func (z *Tokenizer) scanComment() (Token, bool) {
	b := z.buf
	for z.pos < len(b) {
		i := z.pos
		z.pos++
		if b[i] != '>' {
			continue
		}
		end := i
		switch {
		case i == 4 || i == 5 && b[4] == '-':
			end = 4
		case i >= 6 && string(b[i-2:i]) == "--":
			end -= 2
		case i >= 7 && string(b[i-3:i]) == "--!":
			end -= 3
		default:
			continue
		}
		return z.take(i+1, Token{Type: CommentToken, Data: clean(string(b[4:end]))})
	}
	if !z.final {
		return Token{}, false
	}
	s := string(b[4:])
	for _, suffix := range []string{"--!", "--", "-"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	return z.take(len(b), Token{Type: CommentToken, Data: clean(s)})
}
