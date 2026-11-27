package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// SearchURL is the search endpoint for input that is not a URL. The
// DuckDuckGo HTML endpoint works without JavaScript and renders well.
var SearchURL = "https://html.duckduckgo.com/html/?q="

// Normalize turns user input into a URL: an absolute URL is kept, an
// existing file becomes file://, a bare host gets https://, and anything
// else becomes a web search.
func Normalize(in string) string {
	in = strings.TrimSpace(in)
	if in == "" {
		return ""
	}
	if u, err := url.Parse(in); err == nil && u.Scheme != "" && u.Opaque == "" && u.Host != "" {
		return in
	}
	for _, scheme := range []string{"about:", "data:", "file:"} {
		if strings.HasPrefix(strings.ToLower(in), scheme) {
			return in
		}
	}
	if p := expandHome(in); fileExists(p) {
		if abs, err := filepath.Abs(p); err == nil {
			return (&url.URL{Scheme: "file", Path: abs}).String()
		}
	}
	if !strings.ContainsAny(in, " \t") && looksLikeHost(in) {
		return "https://" + in
	}
	return SearchURL + url.QueryEscape(in)
}

func looksLikeHost(s string) bool {
	host := s
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	return host == "localhost" || (strings.Contains(host, ".") && !strings.HasPrefix(host, ".") && !strings.HasSuffix(host, "."))
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
