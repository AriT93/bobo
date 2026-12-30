// Package conformance runs pinned web-platform test suites and compares the
// results with a committed baseline, so pass counts can only go up.
//
// This package uses only the standard library, so that engine adapters in
// nested modules can import it without pulling in bobo's dependencies.
package conformance

import (
	"slices"
	"strings"
)

// Case is the result of one test.
type Case struct {
	// ID is a single line that is stable for a pinned commit.
	ID   string
	Pass bool
	// Detail says why a test failed.
	Detail string
}

// Report is the result of one suite run against one implementation.
type Report struct {
	// Suite names the tests and the implementation, such as
	// "wpt-url-parse/whatwg".
	Suite  string
	Commit string
	Cases  []Case
	// CountOnly records totals in the baseline without an expected-failure
	// list, for a subset of another report.
	CountOnly bool
}

// Passed returns the number of passing cases.
func (r Report) Passed() int {
	n := 0
	for _, c := range r.Cases {
		if c.Pass {
			n++
		}
	}
	return n
}

// Filter limits a run to some tests. The zero value matches everything.
type Filter struct {
	Paths         []string   // substrings of the test file or ID; any may match
	RequiredPaths [][]string // each group must match at least one substring
	Features      []string   // test262 features; any may match
	SkipFeatures  []string   // test262 features; none may match
}

// Active reports whether the filter leaves anything out.
func (f Filter) Active() bool {
	return len(f.Paths)+len(f.RequiredPaths)+len(f.Features)+len(f.SkipFeatures) > 0
}

// Path reports whether name passes the path filter.
func (f Filter) Path(name string) bool {
	if len(f.Paths) > 0 && !slices.ContainsFunc(f.Paths, func(p string) bool {
		return strings.Contains(name, p)
	}) {
		return false
	}
	for _, group := range f.RequiredPaths {
		if !slices.ContainsFunc(group, func(p string) bool { return strings.Contains(name, p) }) {
			return false
		}
	}
	return true
}

// Feature reports whether a test with these features passes the filter.
func (f Filter) Feature(features []string) bool {
	has := func(want []string) bool {
		return slices.ContainsFunc(features, func(s string) bool { return slices.Contains(want, s) })
	}
	return (len(f.Features) == 0 || has(f.Features)) && !has(f.SkipFeatures)
}
