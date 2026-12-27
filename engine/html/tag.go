package html

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	a "golang.org/x/net/html/atom"
)

type tagState uint8

const (
	tagName tagState = iota
	beforeName
	attrName
	afterName
	beforeValue
	unquoted
	quoted
	selfClosing
)

type tagScanner struct {
	pos, start int
	state      tagState
	end        bool
	quote      byte
	token      Token
	key        string
	seen       map[string]bool
}

func (t *tagScanner) attribute(val string) {
	if !t.end && !t.seen[t.key] {
		if t.seen == nil {
			t.seen = make(map[string]bool)
		}
		t.seen[t.key] = true
		t.token.Attr = append(t.token.Attr, Attribute{Key: t.key, Val: references(clean(val), true)})
	}
	t.key = ""
}
func (z *Tokenizer) scanTag() (Token, bool) {
	t := &z.tag
	b := z.buf
	if t.start == 0 {
		t.start = t.pos
	}
	for t.pos < len(b) {
		c := b[t.pos]
		switch t.state {
		case tagName:
			if space(c) || c == '/' || c == '>' {
				t.token.Data = lower(clean(string(b[t.start:t.pos])))
				t.token.DataAtom = a.Lookup([]byte(t.token.Data))
				t.state = beforeName
				continue
			}
		case beforeName:
			switch {
			case space(c):
			case c == '>':
				t.token.Type = StartTagToken
				if t.end {
					t.token.Type = EndTagToken
				}
				return z.take(t.pos+1, t.token)
			case c == '/':
				t.state = selfClosing
			default:
				t.start = t.pos
				t.state = attrName
			}
		case attrName:
			if space(c) || c == '/' || c == '>' || c == '=' {
				t.key = lower(clean(string(b[t.start:t.pos])))
				t.state = afterName
				continue
			}
		case afterName:
			if !space(c) {
				if c == '=' {
					t.state = beforeValue
				} else {
					t.attribute("")
					t.state = beforeName
					continue
				}
			}
		case beforeValue:
			if space(c) {
				break
			}
			if c == '"' || c == '\'' {
				t.quote = c
				t.start = t.pos + 1
				t.state = quoted
			} else {
				t.start = t.pos
				t.state = unquoted
				continue
			}
		case quoted:
			if c == t.quote {
				t.attribute(string(b[t.start:t.pos]))
				t.state = beforeName
			}
		case unquoted:
			if space(c) || c == '>' {
				t.attribute(string(b[t.start:t.pos]))
				t.state = beforeName
				continue
			}
		case selfClosing:
			if c == '>' && !t.end {
				t.token.Type = SelfClosingTagToken
				return z.take(t.pos+1, t.token)
			}
			t.state = beforeName
			continue
		}
		t.pos++
	}
	return Token{}, false
}

func readDoctype(s string, eof bool) Token {
	t := Token{Type: DoctypeToken, ForceQuirks: eof}
	s = strings.TrimLeft(s, whitespace)
	i := strings.IndexAny(s, whitespace)
	if i < 0 {
		i = len(s)
	}
	t.Data = lower(s[:i])
	if t.Data == "" {
		t.ForceQuirks = true
	}
	s = strings.TrimLeft(s[i:], whitespace)
	if s == "" {
		return t
	}
	if len(s) < 6 {
		t.ForceQuirks = true
		return t
	}
	key := lower(s[:6])
	s = s[6:]
	if key != "public" && key != "system" {
		t.ForceQuirks = true
		return t
	}
	for {
		s = strings.TrimLeft(s, whitespace)
		if len(s) == 0 || s[0] != '"' && s[0] != '\'' {
			t.ForceQuirks = true
			return t
		}
		quote := s[0]
		s = s[1:]
		i = strings.IndexByte(s, quote)
		if i < 0 {
			i = len(s)
			t.ForceQuirks = true
		}
		t.Attr = append(t.Attr, Attribute{Key: key, Val: s[:i]})
		if key == "system" && i < len(s) && strings.Trim(s[i+1:], whitespace) != "" {
			t.ForceQuirks = false
		}
		if key == "system" || i == len(s) {
			return t
		}
		s = strings.TrimLeft(s[i+1:], whitespace)
		if s == "" {
			return t
		}
		key = "system"
	}
}

func doctypeMode(t Token) dom.Mode {
	if t.ForceQuirks || t.Data != "html" {
		return dom.Quirks
	}
	var public string
	system := false
	for _, v := range t.Attr {
		if v.Key == "public" {
			public = lower(v.Val)
		} else {
			system = true
			if lower(v.Val) == "http://www.ibm.com/data/dtd/v11/ibmxhtml1-transitional.dtd" {
				return dom.Quirks
			}
		}
	}
	switch public {
	case "-//w3o//dtd w3 html strict 3.0//en//", "-/w3d/dtd html 4.0 transitional/en", "html":
		return dom.Quirks
	}
	for _, q := range quirkyIDs {
		if strings.HasPrefix(public, q) {
			return dom.Quirks
		}
	}
	if strings.HasPrefix(public, "-//w3c//dtd html 4.01 frameset//") || strings.HasPrefix(public, "-//w3c//dtd html 4.01 transitional//") {
		if !system {
			return dom.Quirks
		}
		return dom.LimitedQuirks
	}
	if strings.HasPrefix(public, "-//w3c//dtd xhtml 1.0 frameset//") || strings.HasPrefix(public, "-//w3c//dtd xhtml 1.0 transitional//") {
		return dom.LimitedQuirks
	}
	return dom.NoQuirks
}
