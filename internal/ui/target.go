package ui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// SearchURL is the default search endpoint for input that is not a URL. The
// DuckDuckGo HTML endpoint works without JavaScript and renders well.
var SearchURL = "https://html.duckduckgo.com/html/?q=%s"

// searchEngine is the search template in use: an http or https URL with one
// %s placeholder that receives the URL-escaped query.
var searchEngine = SearchURL

// SetSearchEngine sets the template used for search input. The template
// must be an absolute http or https URL containing %s exactly once.
func SetSearchEngine(tmpl string) error {
	if err := ValidateSearchEngine(tmpl); err != nil {
		return err
	}
	searchEngine = tmpl
	return nil
}

// ValidateSearchEngine reports whether tmpl is a usable search template.
func ValidateSearchEngine(tmpl string) error {
	if strings.Count(tmpl, "%s") != 1 {
		return fmt.Errorf("search URL must contain %%s exactly once")
	}
	u, err := url.Parse(strings.Replace(tmpl, "%s", "x", 1))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("search URL must be an absolute http or https URL")
	}
	return nil
}

// Normalize turns user input into a URL: a search keyword such as
// "wk: query" expands first, an absolute URL is kept, an existing file
// becomes file:// (main.go#L42 and main.go:42 keep the line as a
// fragment), man:NAME(SECTION) is kept, a bare host gets https://, and
// anything else becomes a web search.
func Normalize(in string) string {
	in = strings.TrimSpace(in)
	if in == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(in), "view-source:") {
		return "view-source:" + Normalize(in[len("view-source:"):])
	}
	if u, ok := ExpandKeyword(in); ok {
		return u
	}
	if u, err := url.Parse(in); err == nil && u.Scheme != "" && u.Opaque == "" && u.Host != "" {
		return in
	}
	for _, scheme := range []string{"about:", "data:", "file:", "man:", "git:"} {
		if strings.HasPrefix(strings.ToLower(in), scheme) {
			return in
		}
	}
	if p := expandHome(in); pathExists(p) {
		if abs, err := filepath.Abs(p); err == nil {
			return localFileURL(abs)
		}
	}
	if p, frag, ok := fileWithLine(expandHome(in)); ok {
		if abs, err := filepath.Abs(p); err == nil {
			return (&url.URL{Scheme: "file", Path: abs, Fragment: frag}).String()
		}
	}
	if !strings.ContainsAny(in, " \t") && looksLikeHost(in) {
		return "https://" + in
	}
	return strings.Replace(searchEngine, "%s", url.QueryEscape(in), 1)
}

// IsSearch reports whether Normalize turns in into a web search: it is
// not a keyword, URL, existing file or host name.
func IsSearch(in string) bool {
	in = strings.TrimSpace(in)
	return in != "" && Normalize(in) == strings.Replace(searchEngine, "%s", url.QueryEscape(in), 1)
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
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	return p
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// fileLine matches "path:42" and "path:42-50" as compilers and grep print them.
var fileLine = regexp.MustCompile(`^(.+):(\d+)(?:-(\d+))?:?$`)

// fileWithLine splits an existing file from a "#fragment" or ":line"
// suffix, returning the file and the fragment to open.
func fileWithLine(in string) (string, string, bool) {
	if p, frag, ok := strings.Cut(in, "#"); ok && frag != "" && fileExists(p) {
		return p, frag, true
	}
	if m := fileLine.FindStringSubmatch(in); m != nil && fileExists(m[1]) {
		frag := "L" + m[2]
		if m[3] != "" {
			frag += "-L" + m[3]
		}
		return m[1], frag, true
	}
	return "", "", false
}
