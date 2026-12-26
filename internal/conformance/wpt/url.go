package wpt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AriT93/bobo/internal/conformance"
)

// A URLParser is a URL implementation under test.
type URLParser interface {
	// Parse parses input, relative to *base if base is not nil. It returns an
	// error where the URL Standard returns failure.
	Parse(input string, base *string) (URL, error)
}

// URL is a parsed URL. Get returns a property of the standard's URL class:
// href, origin, protocol, username, password, host, hostname, port, pathname,
// search or hash. "searchParams" is the serialized URLSearchParams.
type URL interface {
	Get(property string) string
}

// URLSetter is implemented by a URL whose properties can be assigned. The
// setter tests all fail for a URL that does not implement it. Set ignores an
// invalid value, as the standard's setters do.
type URLSetter interface {
	Set(property, value string)
}

type urlAdapter struct {
	name   string
	parser URLParser
}

var urlAdapters []urlAdapter

// registerURL adds an adapter. Call it from an init function in the adapter's
// own file.
func registerURL(name string, p URLParser) {
	urlAdapters = append(urlAdapters, urlAdapter{name, p})
	slices.SortFunc(urlAdapters, func(a, b urlAdapter) int { return strings.Compare(a.name, b.name) })
}

const urlDir = "url/resources"

func readJSON(dir, name string, v any) error {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(urlDir), name))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// try runs a test body, recording an error or a panic as a failure.
func try(id string, body func() error) (c conformance.Case) {
	c.ID = id
	defer func() {
		if p := recover(); p != nil {
			c.Pass, c.Detail = false, fmt.Sprintf("panic: %v", p)
		}
	}()
	if err := body(); err != nil {
		c.Detail = err.Error()
	} else {
		c.Pass = true
	}
	return c
}

// compare checks the properties named in want.
func compare(u URL, want map[string]string) error {
	var diffs []string
	for k, v := range want {
		if got := u.Get(k); got != v {
			diffs = append(diffs, fmt.Sprintf("%s = %q, want %q", k, got, v))
		}
	}
	if len(diffs) > 0 {
		slices.Sort(diffs)
		return fmt.Errorf("%s", strings.Join(diffs, "; "))
	}
	return nil
}

var urlProperties = []string{"href", "origin", "protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash", "searchParams"}

// The JSON files mix comment strings with test objects.
func objects(raw []json.RawMessage) []json.RawMessage {
	return slices.DeleteFunc(raw, func(m json.RawMessage) bool { return len(m) == 0 || m[0] != '{' })
}

func urlParse(dir string, p URLParser) ([]conformance.Case, error) {
	var raw []json.RawMessage
	if err := readJSON(dir, "urltestdata.json", &raw); err != nil {
		return nil, err
	}
	var cases []conformance.Case
	for i, m := range objects(raw) {
		var t struct {
			Input   string  `json:"input"`
			Base    *string `json:"base"`
			Failure bool    `json:"failure"`
		}
		var fields map[string]any
		if err := json.Unmarshal(m, &t); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(m, &fields); err != nil {
			return nil, err
		}
		id := fmt.Sprintf("#%d %+q", i+1, t.Input)
		if t.Base != nil {
			id += fmt.Sprintf(" base %+q", *t.Base)
		}
		cases = append(cases, try(id, func() error {
			u, err := p.Parse(t.Input, t.Base)
			switch {
			case t.Failure && err != nil:
				return nil
			case t.Failure:
				return fmt.Errorf("parsed as %q, want failure", u.Get("href"))
			case err != nil:
				return err
			}
			want := map[string]string{}
			for _, k := range urlProperties {
				if v, ok := fields[k].(string); ok {
					want[k] = v
				}
			}
			return compare(u, want)
		}))
	}
	return cases, nil
}

func urlSetters(dir string, p URLParser) ([]conformance.Case, error) {
	var groups map[string]json.RawMessage
	if err := readJSON(dir, "setters_tests.json", &groups); err != nil {
		return nil, err
	}
	delete(groups, "comment")
	var cases []conformance.Case
	for _, property := range urlProperties {
		group, ok := groups[property]
		if !ok {
			continue
		}
		delete(groups, property)
		var tests []struct {
			Href     string            `json:"href"`
			NewValue string            `json:"new_value"`
			Expected map[string]string `json:"expected"`
		}
		if err := json.Unmarshal(group, &tests); err != nil {
			return nil, err
		}
		for i, t := range tests {
			id := fmt.Sprintf("%s #%d %+q = %+q", property, i+1, t.Href, t.NewValue)
			cases = append(cases, try(id, func() error {
				u, err := p.Parse(t.Href, nil)
				if err != nil {
					return err
				}
				s, ok := u.(URLSetter)
				if !ok {
					return fmt.Errorf("setters not supported")
				}
				s.Set(property, t.NewValue)
				return compare(u, t.Expected)
			}))
		}
	}
	if len(groups) > 0 {
		return nil, fmt.Errorf("setters_tests.json has unknown properties")
	}
	return cases, nil
}

// urlToASCII follows url/toascii.window.js: each input is used as a host.
func urlToASCII(dir string, p URLParser) ([]conformance.Case, error) {
	var raw []json.RawMessage
	if err := readJSON(dir, "toascii.json", &raw); err != nil {
		return nil, err
	}
	var cases []conformance.Case
	for i, m := range objects(raw) {
		var t struct {
			Input  string  `json:"input"`
			Output *string `json:"output"`
		}
		if err := json.Unmarshal(m, &t); err != nil {
			return nil, err
		}
		cases = append(cases, try(fmt.Sprintf("#%d %+q", i+1, t.Input), func() error {
			u, err := p.Parse("https://"+t.Input+"/x", nil)
			switch {
			case t.Output == nil && err != nil:
				return nil
			case t.Output == nil:
				return fmt.Errorf("parsed as %q, want failure", u.Get("href"))
			case err != nil:
				return err
			}
			return compare(u, map[string]string{
				"host": *t.Output, "hostname": *t.Output,
				"pathname": "/x", "href": "https://" + *t.Output + "/x",
			})
		}))
	}
	return cases, nil
}

func urlSuites(dir string, f conformance.Filter, a urlAdapter) ([]conformance.Report, error) {
	var reports []conformance.Report
	for _, s := range []struct {
		name string
		run  func(string, URLParser) ([]conformance.Case, error)
	}{
		{"wpt-url-parse", urlParse},
		{"wpt-url-setters", urlSetters},
		{"wpt-url-toascii", urlToASCII},
	} {
		cases, err := s.run(dir, a.parser)
		if err != nil {
			return nil, err
		}
		reports = append(reports, conformance.Report{
			Suite: s.name + "/" + a.name, Commit: conformance.WPT.Commit, Cases: filtered(cases, f),
		})
	}
	return reports, nil
}
