// Package siterules matches and applies per-navigation settings.
package siterules

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

// Spec is one editable rule, shared by TOML and the dump protocol.
type Spec struct {
	Match    string   `toml:"match,omitempty" json:"match,omitempty"`
	MatchURL string   `toml:"match_url,omitempty" json:"match_url,omitempty"`
	Rewrite  []string `toml:"rewrite,omitempty" json:"rewrite,omitempty"`
	View     string   `toml:"view,omitempty" json:"view,omitempty"`
	WaitFor  string   `toml:"wait_for,omitempty" json:"wait_for,omitempty"`
	Settle   string   `toml:"settle,omitempty" json:"settle,omitempty"`
	Select   string   `toml:"select,omitempty" json:"select,omitempty"`
	Live     bool     `toml:"live,omitempty" json:"live,omitempty"`
	Strip    []string `toml:"strip,omitempty" json:"strip,omitempty"`
}

// Overrides records flags explicitly set by the caller, including zero values.
type Overrides struct {
	View    bool `json:"view,omitempty"`
	WaitFor bool `json:"wait_for,omitempty"`
	Settle  bool `json:"settle,omitempty"`
	Select  bool `json:"select,omitempty"`
}

// Rule contains the validated settings. A zero Rule takes no action.
type Rule struct {
	ID         string
	View       *reader.Mode
	WaitFor    string
	Live       bool
	Settle     *time.Duration
	Extraction reader.Extraction

	host              string
	matchURL, rewrite *regexp.Regexp
	replacement       string
}

type Rules []Rule

func Compile(specs []Spec) (Rules, error) {
	var rules Rules
	for i, spec := range specs {
		rule, err := compile(spec)
		if err != nil {
			return nil, fmt.Errorf("site[%d].%w", i+1, err)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func compile(s Spec) (Rule, error) {
	r := Rule{WaitFor: s.WaitFor, Live: s.Live}
	if (s.Match == "") == (s.MatchURL == "") {
		return r, fmt.Errorf("match: set exactly one of match and match_url")
	}
	if s.Match != "" {
		r.host = canonicalHost(s.Match)
		if !validHost(r.host) {
			return r, fmt.Errorf("match: expected a hostname or IP address")
		}
		r.ID = s.Match
	} else {
		exp, err := regexp.Compile(s.MatchURL)
		if err != nil {
			return r, fmt.Errorf("match_url: %w", err)
		}
		r.matchURL, r.ID = exp, s.MatchURL
	}
	if s.Rewrite != nil {
		if len(s.Rewrite) != 2 || s.Rewrite[0] == "" {
			return r, fmt.Errorf("rewrite: expected a nonempty regex and a replacement")
		}
		exp, err := regexp.Compile(s.Rewrite[0])
		if err != nil {
			return r, fmt.Errorf("rewrite: %w", err)
		}
		r.rewrite, r.replacement = exp, s.Rewrite[1]
	}
	switch s.View {
	case "":
	case "reader":
		r.View = new(reader.Reader)
	case "page":
		r.View = new(reader.Page)
	default:
		return r, fmt.Errorf("view: expected reader or page")
	}
	if s.Settle != "" {
		d, err := time.ParseDuration(s.Settle)
		if err != nil || d < 0 {
			return r, fmt.Errorf("settle: expected a nonnegative duration")
		}
		r.Settle = &d
	}
	if s.Select != "" {
		sel, err := reader.CompileSelector(s.Select)
		if err != nil {
			return r, fmt.Errorf("select: invalid CSS selector: %w", err)
		}
		r.Extraction.Select = &sel
	}
	for i, css := range s.Strip {
		sel, err := reader.CompileSelector(css)
		if err != nil {
			return r, fmt.Errorf("strip[%d]: invalid CSS selector: %w", i+1, err)
		}
		r.Extraction.Strip = append(r.Extraction.Strip, sel)
	}
	return r, nil
}

func canonicalHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	for label := range strings.SplitSeq(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

// Match returns the first entry matching the requested URL in file order.
func (rules Rules) Match(raw string) Rule {
	if len(rules) == 0 {
		return Rule{}
	}
	var host string
	if u, err := url.Parse(raw); err == nil {
		host = canonicalHost(u.Hostname())
	}
	_, ipErr := netip.ParseAddr(host)
	for _, r := range rules {
		if r.matchURL != nil {
			if r.matchURL.MatchString(raw) {
				return r
			}
		} else if host == r.host || (ipErr != nil && strings.HasSuffix(host, "."+r.host) && !isIP(r.host)) {
			return r
		}
	}
	return Rule{}
}

func isIP(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}

func (r Rule) WithOverrides(o Overrides) Rule {
	if o.View {
		r.View = nil
	}
	if o.WaitFor || o.Settle {
		r.WaitFor = ""
	}
	if o.Settle {
		r.Settle = nil
	}
	if o.Select {
		r.Extraction.Select = nil
	}
	return r
}

func (r Rule) Mode(fallback reader.Mode) reader.Mode {
	if r.View != nil {
		return *r.View
	}
	return fallback
}

// Destination replaces at most one match. The result never goes through
// rule matching again during this navigation.
func (r Rule) Destination(raw string) (string, error) {
	if r.rewrite == nil {
		return raw, nil
	}
	m := r.rewrite.FindStringSubmatchIndex(raw)
	if m == nil {
		return raw, nil
	}
	var b strings.Builder
	b.WriteString(raw[:m[0]])
	b.Write(r.rewrite.ExpandString(nil, r.replacement, raw, m))
	b.WriteString(raw[m[1]:])
	dest := b.String()
	u, err := url.Parse(dest)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", fmt.Errorf("site rule %q: rewrite must produce an absolute HTTP or HTTPS URL without credentials", r.ID)
	}
	return dest, nil
}
