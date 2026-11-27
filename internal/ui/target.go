package ui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
	return strings.Replace(searchEngine, "%s", url.QueryEscape(in), 1)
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

// botCheckPhrases are matched case-insensitively against a page's title and
// first lines. They mark a page that asks for a human check.
var botCheckPhrases = []string{
	"unusual traffic", "are you a robot", "are you human", "verify you are human", "not a robot", "captcha",
}

// LooksLikeBotCheck reports whether a loaded page looks like a bot or
// captcha check. It reads the title and the first few rendered lines only,
// so an article that mentions a captcha deeper in the text does not match.
func LooksLikeBotCheck(title string, lines []string) bool {
	const maxLines = 5
	var sb strings.Builder
	sb.WriteString(title)
	for i, l := range lines {
		if i == maxLines {
			break
		}
		sb.WriteString("\n")
		sb.WriteString(l)
	}
	text := strings.ToLower(sb.String())
	for _, p := range botCheckPhrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}
