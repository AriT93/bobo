package syntax

import (
	"bytes"
	"io"
	"strings"

	"golang.org/x/net/html/charset"
)

// Decoder converts bytes in the named encoding to UTF-8. It returns false
// when the label is unknown.
type Decoder func(label string, data []byte) (string, bool)

// DefaultDecoder supports the encodings of the WHATWG Encoding Standard.
func DefaultDecoder(label string, data []byte) (string, bool) {
	if e, _ := charset.Lookup(label); e == nil {
		return "", false
	}
	r, err := charset.NewReaderLabel(label, bytes.NewReader(data))
	if err != nil {
		return "", false
	}
	out, err := io.ReadAll(r)
	return string(out), err == nil
}

// CharsetRule returns the label of a leading @charset rule, or "".
func CharsetRule(data []byte) string {
	const prefix = `@charset "`
	if !bytes.HasPrefix(data, []byte(prefix)) {
		return ""
	}
	rest := data[len(prefix):min(len(data), 1024)]
	end := bytes.IndexByte(rest, '"')
	if end < 0 || end+1 >= len(rest) || rest[end+1] != ';' {
		return ""
	}
	label := string(rest[:end])
	// A sheet that was UTF-16 could not have been read this far.
	if l := Lower(strings.TrimSpace(label)); l == "utf-16be" || l == "utf-16le" || l == "utf-16" {
		return "utf-8"
	}
	return label
}

// Decode converts a stylesheet to UTF-8. A byte order mark wins, then the
// protocol label, then @charset, then the label of the referring document,
// then UTF-8. A nil decode means DefaultDecoder.
func Decode(data []byte, protocol, environment string, decode Decoder) string {
	if decode == nil {
		decode = DefaultDecoder
	}
	for _, bom := range []struct{ mark, label string }{{"\xEF\xBB\xBF", "utf-8"}, {"\xFE\xFF", "utf-16be"}, {"\xFF\xFE", "utf-16le"}} {
		if rest, ok := bytes.CutPrefix(data, []byte(bom.mark)); ok {
			if bom.label != "utf-8" {
				if s, ok := decode(bom.label, rest); ok {
					return s
				}
			}
			return string(rest)
		}
	}
	for _, label := range []string{protocol, CharsetRule(data), environment} {
		if label == "" {
			continue
		}
		if s, ok := decode(label, data); ok {
			return s
		}
	}
	return string(data)
}
