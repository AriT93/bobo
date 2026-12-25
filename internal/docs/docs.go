// Package docs detects non-HTML documents (Markdown, Org, PDF, EPUB, program
// source, man pages) and converts them to HTML for the reader pipeline. Converters
// register per Kind.
package docs

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	diffdoc "github.com/AriT93/bobo/internal/diff"
	"github.com/AriT93/bobo/internal/images"
	"io"
	"mime"
	"net/url"
	"path"
	"strings"
	"sync"
)

// Kind is a document type.
type Kind int

const (
	HTML Kind = iota
	Markdown
	Org
	PDF
	Source // program source, shown with syntax highlighting
	Man    // roff man page, formatted by mandoc or groff
	Diff   // unified diff or patch
	Feed   // RSS, RDF, Atom or JSON Feed
	EPUB
	Image
)

// String returns the JSON name: "html", "markdown", "org", "pdf", "source"
// or "man".
func (k Kind) String() string {
	switch k {
	case Markdown:
		return "markdown"
	case Org:
		return "org"
	case PDF:
		return "pdf"
	case Source:
		return "source"
	case Man:
		return "man"
	case Diff:
		return "diff"
	case EPUB:
		return "epub"
	case Feed:
		return "feed"
	case Image:
		return "image"
	}
	return "html"
}

// MaxSize is the largest document body of kind that bobo converts:
// 100 MiB for PDF and EPUB, 20 MiB otherwise.
func MaxSize(kind Kind) int64 {
	if kind == PDF || kind == EPUB {
		return 100 << 20
	}
	return 20 << 20
}

// Detect returns the document kind for a URL (or local path) and the
// response MIME type. An explicit Markdown, Org, PDF or EPUB MIME type wins.
// With no MIME type, text/plain or application/octet-stream, the path
// extension decides. A program source MIME type (text/x-python,
// application/javascript) is Source. Any other MIME type (text/html) is HTML.
func Detect(rawURL, mimeType string) Kind {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if m, _, err := mime.ParseMediaType(mt); err == nil {
		mt = m
	}
	switch mt {
	case "application/rss+xml", "application/atom+xml", "application/rdf+xml", "application/feed+json":
		return Feed
	case "text/markdown", "text/x-markdown":
		return Markdown
	case "text/x-org", "text/org":
		return Org
	case "application/epub+zip":
		return EPUB
	case "application/pdf", "application/x-pdf":
		return PDF
	case "application/x-troff-man", "text/troff", "text/x-troff-man":
		return Man
	case "text/x-diff", "text/x-patch":
		return Diff
	case "", "text/plain", "application/octet-stream", "binary/octet-stream":
		return ByExtension(rawURL)
	}
	if strings.HasPrefix(mt, "image/") {
		return Image
	}
	if sourceMIME(mt) {
		return Source
	}
	return HTML
}

// NeedsResponseBody reports whether MIME type or URL hints require body
// inspection before the browser decides how to render a response.
func NeedsResponseBody(rawURL, mimeType string) bool {
	mt, _, err := mime.ParseMediaType(strings.ToLower(strings.TrimSpace(mimeType)))
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(mimeType))
	}
	switch mt {
	case "application/rss+xml", "application/atom+xml", "application/rdf+xml", "application/feed+json", "application/xml", "text/xml", "application/json":
		return true
	case "text/html", "application/xhtml+xml":
		return false
	}
	u, err := url.Parse(rawURL)
	p := strings.ToLower(rawURL)
	if err == nil {
		p = strings.ToLower(u.Path)
		if strings.Contains(strings.ToLower(u.Query().Get("feed")), "rss") || strings.Contains(strings.ToLower(u.Query().Get("feed")), "atom") || strings.Contains(strings.ToLower(u.Query().Get("feed")), "json") {
			return true
		}
	}
	return strings.Contains(p, "/feed") || strings.HasSuffix(p, ".rss") || strings.HasSuffix(p, ".atom") || strings.HasSuffix(p, ".xml") || strings.HasSuffix(p, ".json")
}

// DetectResponse uses the response media type and document root to identify
// feeds. A URL hint prompts inspection but cannot turn HTML into a feed.
func DetectResponse(rawURL, mimeType string, body []byte) Kind {
	mt, _, err := mime.ParseMediaType(strings.ToLower(strings.TrimSpace(mimeType)))
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(mimeType))
	}
	switch mt {
	case "text/html", "application/xhtml+xml":
		return HTML
	case "application/rss+xml", "application/atom+xml", "application/rdf+xml", "application/feed+json":
		return Feed
	}
	if mt == "application/xml" || mt == "text/xml" || mt == "application/json" || NeedsResponseBody(rawURL, mimeType) {
		if feedRoot(mt, body) {
			return Feed
		}
	}
	return Detect(rawURL, mimeType)
}

func feedRoot(mt string, body []byte) bool {
	trim := bytes.TrimSpace(body)
	if len(trim) == 0 {
		return false
	}
	if mt == "application/json" || mt == "application/feed+json" || strings.Contains(mt, "json") {
		var v struct {
			Version string `json:"version"`
		}
		return json.Unmarshal(trim, &v) == nil && strings.Contains(strings.ToLower(v.Version), "jsonfeed.org/version/")
	}
	d := xml.NewDecoder(bytes.NewReader(trim))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "rss":
				return true
			case "feed":
				return t.Name.Space == "http://www.w3.org/2005/Atom"
			case "rdf":
				return t.Name.Space == "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
			}
			return false
		}
	}
}

// ByExtension returns the kind implied by the path extension of rawURL,
// which may be a URL or a local path. A file name that a syntax
// highlighter recognizes (main.go, Makefile) is Source. A man page
// extension (ls.1, printf.3p, ls.1.gz) is Man.
func ByExtension(rawURL string) Kind {
	p := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Scheme != "" && len(u.Scheme) > 1 {
		p = u.Path
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".mdown":
		return Markdown
	case ".org":
		return Org
	case ".epub":
		return EPUB
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".avif", ".heic", ".heif", ".tif", ".tiff", ".bmp", ".ico", ".jxl":
		return Image
	case ".pdf":
		return PDF
	case ".diff", ".patch":
		return Diff
	}
	if isManPath(p) {
		return Man
	}
	if sourceLexer(p) != nil {
		return Source
	}
	return HTML
}

// ReadableFilename reports whether the file finder should list a path by default.
func ReadableFilename(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".html", ".htm", ".xhtml":
		return true
	}
	return ByExtension(name) != HTML
}

// Meta is document metadata found by a converter.
type Meta struct {
	Picture     *images.Picture `json:"-"`
	Title       string
	TitleInBody bool // leading heading repeats Title
	Byline      string
	Tags        []string    // Org #+filetags
	Chapters    int         // EPUB chapter count
	Pages       int         // PDF page count
	Language    string      // EPUB language
	Lang        string      // source code language alias, such as "go"
	Commits     []CommitNav // commit navigation entries, oldest first
	CommitIndex int         // selected commit index, or -1 on an overview
	OverviewURL string      // URL preceding Commits in linear navigation, if any
	Versions    []CommitNav // pushed versions available for comparison
	PR          *PRMeta
}

// PRMeta is the public pull-request summary attached to forge documents.
type PRMeta struct {
	URL      string      `json:"url"`
	Title    string      `json:"title"`
	State    string      `json:"state"`
	Author   string      `json:"author"`
	Base     string      `json:"base"`
	Head     string      `json:"head"`
	Commits  []CommitNav `json:"commits"`
	Versions []CommitNav `json:"versions"`
}

// CommitNav is a navigable commit or version entry associated with a page.
type CommitNav struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

// Converter turns a document body into HTML. base is the document's URL
// and resolves relative links; it may be nil.
type Converter func(body []byte, base *url.URL) (html string, meta Meta, err error)

// Options controls how a document is converted.
type Options struct {
	PDFLayout           bool
	FirstPage, LastPage int
	PDFToText           *string // nil uses the converter's environment
}

// StreamConverter reads a document with cancellation and per-load options.
type StreamConverter func(ctx context.Context, body io.Reader, base *url.URL, opts Options) (string, Meta, error)

// ErrNoConverter is returned by Convert when no converter is registered.
var ErrNoConverter = errors.New("no converter for document type")

var (
	mu         sync.RWMutex
	converters = map[Kind]Converter{}
	streams    = map[Kind]StreamConverter{}
)

// Register sets the converter for kind, replacing any earlier one.
func Register(kind Kind, c Converter) {
	mu.Lock()
	defer mu.Unlock()
	converters[kind] = c
	delete(streams, kind)
}

// RegisterStream sets a streaming converter for kind.
func RegisterStream(kind Kind, c StreamConverter) {
	mu.Lock()
	defer mu.Unlock()
	streams[kind] = c
	delete(converters, kind)
}

// Registered reports whether kind has a converter.
func Registered(kind Kind) bool {
	mu.RLock()
	defer mu.RUnlock()
	_, ok := converters[kind]
	return (ok || streams[kind] != nil) && kind != HTML
}

// Convert converts body with the converter registered for kind.
func Convert(kind Kind, body []byte, base *url.URL) (string, Meta, error) {
	mu.RLock()
	c, ok := converters[kind]
	stream := streams[kind]
	mu.RUnlock()
	if stream != nil {
		return stream(context.Background(), bytes.NewReader(body), base, Options{})
	}
	if !ok {
		return "", Meta{}, fmt.Errorf("%w: %s", ErrNoConverter, kind)
	}
	return c(body, base)
}

// LoadStream runs a streaming converter and describes the converted document.
func LoadStream(ctx context.Context, kind Kind, body io.Reader, base *url.URL, opts Options) (string, Info, error) {
	mu.RLock()
	c := streams[kind]
	mu.RUnlock()
	if c == nil {
		return "", Info{}, fmt.Errorf("%w: %s", ErrNoConverter, kind)
	}
	html, meta, err := c(ctx, body, base, opts)
	if err != nil {
		return "", Info{}, err
	}
	return html, Info{Kind: kind, Meta: meta}, nil
}

// HasSource reports whether a document of kind keeps its original text in
// Info.Source: Markdown, Org, program source and man pages.
func HasSource(kind Kind) bool {
	return kind == Markdown || kind == Org || kind == Source || kind == Man || kind == Diff
}

// Info describes a converted document. The zero value is an HTML page.
type Info struct {
	Kind   Kind
	Meta   Meta
	Source string // original text of a Markdown, Org, source or man page document
	Diff   *diffdoc.Patch
}

// Load converts body of the given kind to an HTML page and describes it.
func Load(kind Kind, body []byte, base *url.URL) (string, Info, error) {
	html, meta, err := Convert(kind, body, base)
	if err != nil {
		return "", Info{}, err
	}
	info := Info{Kind: kind, Meta: meta}
	if kind == Feed {
		info.Source = string(body)
	}
	if kind == Diff {
		info.Diff, _ = diffdoc.Parse(body)
		if info.Diff != nil {
			for i := range info.Diff.Files {
				if containsGeneratedHeader(info.Diff.Files[i]) {
					info.Diff.Files[i].Generated = true
				}
			}
		}
	}
	if kind == Man {
		// The page view and the disk cache keep the roff, not gzip.
		if body, err = ManBody(body); err != nil {
			return "", Info{}, err
		}
	}
	if HasSource(kind) {
		info.Source = string(body)
	}
	return html, info, nil
}
