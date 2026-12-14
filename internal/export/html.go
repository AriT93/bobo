package export

import (
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"git.turetzky.org/bobo/bobo/internal/safefile"
)

// Slug makes a file name stem from a page title, else the URL's host, else
// "page": lowercase letters and digits joined by hyphens, at most 60 runes.
func Slug(title, pageURL string) string {
	if s := slugify(title); s != "" {
		return s
	}
	if u, err := url.Parse(pageURL); err == nil {
		if s := slugify(u.Hostname()); s != "" {
			return s
		}
	}
	return "page"
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			dash = b.Len() > 0
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteRune(r)
	}
	out := []rune(b.String())
	if len(out) > 60 {
		out = out[:60]
	}
	return strings.TrimRight(string(out), "-")
}

// SaveHTML writes content to path with mode 0600, replacing any file there.
// Missing parent directories are created with mode 0700.
func SaveHTML(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return safefile.Replace(path, func(w io.Writer) error {
		_, err := io.WriteString(w, content)
		return err
	})
}
