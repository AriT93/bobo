package fetch

import (
	"bufio"
	"bytes"
	"regexp"
	"strings"
)

// scriptPeek is how much of an opaque script is looked at.
const scriptPeek = 1024

var (
	scriptComment = regexp.MustCompile(`(?s)^<!--.*?-->`)
	jsonObject    = regexp.MustCompile(`^\{[\t\n\r ]*"(?:[^"\\]|\\.)*"[\t\n\r ]*:`)
	jsonPrefix    = regexp.MustCompile(`^\{[\t\n\r ]*(?:"(?:[^"\\]|\\.)*(?:\\|"[\t\n\r ]*)?)?$`)
)

// neverScript tells whether the start of a response that does not say it is a
// script shows that it is data or a document. Without that a page that took
// over its process could read the JSON of other sites, with the user's
// cookies, by asking for it as a script. more is true when it needs more bytes.
func neverScript(data []byte) (never, more bool) {
	const mark = "\xef\xbb\xbf"
	if len(data) < len(mark) && strings.HasPrefix(mark, string(data)) {
		return false, true
	}
	data = bytes.TrimLeft(bytes.TrimPrefix(data, []byte(mark)), "\t\n\r ")
	for bytes.HasPrefix(data, []byte("<!--")) { // allowed in scripts
		c := scriptComment.Find(data)
		if c == nil {
			return false, true
		}
		data = bytes.TrimLeft(data[len(c):], "\t\n\r ")
	}
	if len(data) == 0 {
		return false, true
	}
	switch data[0] {
	case '<':
		return len(data) >= 4, len(data) < 4 // or "<!--"
	case '[':
		return true, false
	case '{':
		return jsonObject.Match(data), jsonPrefix.Match(data)
	case ')':
		return bytes.HasPrefix(data, []byte(")]}'")), len(data) < 4
	}
	return false, false
}

// blockData refuses an opaque script response whose body is no script.
func blockData(res *Response) error {
	buf := bufio.NewReaderSize(res.Body, scriptPeek)
	res.Body = &bufferedBody{buf, res.Body}
	for want := 1; ; {
		_, err := buf.Peek(want)
		data, _ := buf.Peek(buf.Buffered())
		never, more := neverScript(data)
		if never {
			return ErrBlocked
		}
		if !more || err != nil || len(data) >= scriptPeek {
			return nil // a real error comes back when the body is read
		}
		want = len(data) + 1
	}
}
