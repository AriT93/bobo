package html

import (
	"bytes"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// Sniff checks a BOM, the transport charset label, then the first 1024 bytes.
// The second result is the number of BOM bytes to discard.
func Sniff(input []byte, transport string) (string, int) {
	switch {
	case bytes.HasPrefix(input, []byte{0xef, 0xbb, 0xbf}):
		return "utf-8", 3
	case bytes.HasPrefix(input, []byte{0xfe, 0xff}):
		return "utf-16be", 2
	case bytes.HasPrefix(input, []byte{0xff, 0xfe}):
		return "utf-16le", 2
	}
	if name := encodingName(transport); name != "" {
		return name, 0
	}
	input = input[:min(len(input), 1024)]
	var z Tokenizer
	z.Feed(input)
	z.Finish()
	for {
		t, ok := z.Next()
		if !ok || t.Type == ErrorToken {
			break
		}
		if t.Data != "meta" || t.Type != StartTagToken && t.Type != SelfClosingTagToken {
			continue
		}
		var label, content string
		var pragma, declared bool
		for _, attr := range t.Attr {
			switch attr.Key {
			case "charset":
				label = attr.Val
				declared = true
			case "http-equiv":
				pragma = lower(attr.Val) == "content-type"
			case "content":
				content = attr.Val
			}
		}
		if !declared && pragma {
			label = contentCharset(lower(content))
		}
		name := encodingName(label)
		if strings.HasPrefix(name, "utf-16") {
			return "utf-8", 0
		}
		if name == "x-user-defined" {
			return "windows-1252", 0
		}
		if name != "" {
			return name, 0
		}
	}
	for len(input) > 0 {
		if !utf8.FullRune(input) {
			break
		}
		r, size := utf8.DecodeRune(input)
		if r == utf8.RuneError && size == 1 {
			return "windows-1252", 0
		}
		input = input[size:]
	}
	return "utf-8", 0
}
func encodingName(label string) string {
	enc, err := htmlindex.Get(label)
	if err != nil {
		return ""
	}
	name, _ := htmlindex.Name(enc)
	return name
}
func contentCharset(s string) string {
	for {
		_, tail, ok := strings.Cut(s, "charset")
		if !ok {
			return ""
		}
		s = strings.TrimLeft(tail, whitespace)
		if !strings.HasPrefix(s, "=") {
			continue
		}
		s = strings.TrimLeft(s[1:], whitespace)
		if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
			value, _, ok := strings.Cut(s[1:], s[:1])
			if !ok {
				return ""
			}
			return value
		}
		if i := strings.IndexAny(s, whitespace+";"); i >= 0 {
			return s[:i]
		}
		return s
	}
}

// Decode returns a UTF-8 stream and its source encoding.
func Decode(r io.Reader, transport string) (io.Reader, string, error) {
	head := make([]byte, 1024)
	n, err := io.ReadFull(r, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, "", err
	}
	name, skip := Sniff(head[:n], transport)
	enc, err := htmlindex.Get(name)
	if err != nil {
		return nil, "", err
	}
	if name == "utf-8" {
		enc = unicode.UTF8
	}
	return transform.NewReader(io.MultiReader(bytes.NewReader(head[skip:n]), r), enc.NewDecoder()), name, nil
}
