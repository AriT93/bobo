package docs

import (
	"bytes"
	"errors"
	"html"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func init() {
	Register(Source, convertSource)
}

// ErrBinary is returned for a source file that holds binary data.
var ErrBinary = errors.New("binary file")

// sourceExcluded names lexers whose files are not shown as source: web
// pages and images stay with Chromium, plain text stays plain.
var sourceExcluded = map[string]bool{
	"plaintext": true, "html": true, "xml": true, "markdown": true, "org mode": true,
}

// sourceExcludedExt keeps documents and images that a lexer also claims
// (the XML lexer matches .svg) out of the source view.
var sourceExcludedExt = map[string]bool{
	".svg": true, ".htm": true, ".html": true, ".xhtml": true, ".txt": true,
}

// sourceLexer returns the lexer for a file name, or nil when the name is
// not a source file bobo highlights.
func sourceLexer(name string) chroma.Lexer {
	base := path.Base(name)
	if base == "." || base == "/" || sourceExcludedExt[strings.ToLower(path.Ext(base))] {
		return nil
	}
	l := lexers.Match(base)
	if l == nil || sourceExcluded[strings.ToLower(l.Config().Name)] {
		return nil
	}
	return l
}

// LangKey returns the language key bobo uses for a chroma language name
// or alias ("ruby", "rb", "TypeScript"): the lexer's first alias, as in
// Meta.Lang. An unknown name is returned lowercased.
func LangKey(name string) string {
	if l := lexers.Get(name); l != nil {
		if a := l.Config().Aliases; len(a) > 0 {
			return a[0]
		}
	}
	return strings.ToLower(name)
}

// LangName returns chroma's display name for a language key, lowercased
// ("ruby" for "rb"), or the key when chroma does not know it.
func LangName(key string) string {
	if l := lexers.Get(key); l != nil {
		return strings.ToLower(l.Config().Name)
	}
	return key
}

// sourceMIME reports whether a response MIME type is program source. Only
// text/x-* types and script or data types are, never HTML or XML, so
// web pages served as XHTML keep loading as pages.
func sourceMIME(mt string) bool {
	if strings.Contains(mt, "html") || strings.Contains(mt, "xml") || strings.HasPrefix(mt, "image/") {
		return false
	}
	if !strings.HasPrefix(mt, "text/x-") && !strings.HasPrefix(mt, "application/") && mt != "text/javascript" && mt != "text/css" {
		return false
	}
	l := lexers.MatchMimeType(mt)
	return l != nil && !sourceExcluded[strings.ToLower(l.Config().Name)]
}

// convertSource wraps a source file in one <pre> whose code element names
// the language for the renderer. The lexer comes from the file name, then
// from the content.
func convertSource(body []byte, base *url.URL) (string, Meta, error) {
	if bytes.IndexByte(body[:min(len(body), 8192)], 0) >= 0 {
		return "", Meta{}, ErrBinary
	}
	if !utf8.Valid(body) {
		body = []byte(strings.ToValidUTF8(string(body), "�"))
	}
	meta := Meta{Title: baseName(base)}
	var lexer chroma.Lexer
	if base != nil {
		lexer = sourceLexer(base.Path)
	}
	if lexer == nil {
		lexer = lexers.Analyse(string(body[:min(len(body), 64<<10)]))
	}
	lang := "plaintext"
	if lexer != nil {
		lang = lexer.Config().Name
		if a := lexer.Config().Aliases; len(a) > 0 {
			meta.Lang = a[0]
		}
	}
	class := "plaintext"
	if meta.Lang != "" {
		class = meta.Lang
	}
	out := `<pre class="bobo-source" data-lang="` + html.EscapeString(lang) + `"><code class="language-` +
		html.EscapeString(class) + `">` +
		html.EscapeString(string(body)) + "</code></pre>\n"
	return page(meta, out), meta, nil
}
