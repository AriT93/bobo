package ui

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// DefaultKeywords are the built-in search keywords. Input such as
// "wk: typewriter" searches with the template for "wk".
var DefaultKeywords = map[string]string{
	"ddg": "https://html.duckduckgo.com/html/?q=%s",
	"wk":  "https://en.wikipedia.org/w/index.php?search=%s",
	"gh":  "https://github.com/search?q=%s",
	"go":  "https://pkg.go.dev/search?q=%s",
}

// keywords is the table in use, keyed by lower-case name.
var keywords = maps.Clone(DefaultKeywords)

var keywordName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// SetKeywords replaces the keyword table with DefaultKeywords overridden by
// m. An empty template removes that keyword. Names are matched without
// regard to case. On error the table is left unchanged; the error names the
// first bad keyword.
func SetKeywords(m map[string]string) error {
	next := maps.Clone(DefaultKeywords)
	for _, name := range slices.Sorted(maps.Keys(m)) {
		tmpl := m[name]
		if err := ValidateKeyword(name, tmpl); err != nil {
			return fmt.Errorf("keyword %q: %w", name, err)
		}
		if key := strings.ToLower(name); tmpl == "" {
			delete(next, key)
		} else {
			next[key] = tmpl
		}
	}
	keywords = next
	return nil
}

// ValidateKeyword reports whether name and tmpl make a usable keyword. An
// empty tmpl is valid: it removes the keyword.
func ValidateKeyword(name, tmpl string) error {
	if !keywordName.MatchString(name) {
		return fmt.Errorf("name may only use letters, digits, - and _")
	}
	if tmpl == "" {
		return nil
	}
	return ValidateSearchEngine(tmpl)
}

// Keywords returns a copy of the keyword table in use.
func Keywords() map[string]string { return maps.Clone(keywords) }

// ExpandKeyword turns "NAME: query" into the search URL for keyword NAME.
// "NAME:" with no query gives the origin of the template. ok is false when
// the input does not start with a configured keyword followed by a space or
// the end of input, so "http:" and "mailto:" never match.
func ExpandKeyword(in string) (string, bool) {
	in = strings.TrimSpace(in)
	name, rest, found := strings.Cut(in, ":")
	if !found || !keywordName.MatchString(name) {
		return "", false
	}
	tmpl, ok := keywords[strings.ToLower(name)]
	if !ok {
		return "", false
	}
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	if q := strings.TrimSpace(rest); q != "" {
		return strings.Replace(tmpl, "%s", url.QueryEscape(q), 1), true
	}
	u, err := url.Parse(strings.Replace(tmpl, "%s", "", 1))
	if err != nil {
		return "", false
	}
	return u.Scheme + "://" + u.Host + "/", true
}
