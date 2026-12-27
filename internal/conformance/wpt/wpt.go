// Package wpt runs parts of web-platform-tests against Go implementations.
package wpt

import (
	"fmt"
	"slices"

	"github.com/AriT93/bobo/internal/conformance"
)

// Run runs the suites against the checkout in dir. adapter limits the URL
// suites to one URL adapter and leaves out the HTML suite.
func Run(dir string, f conformance.Filter, adapter string) ([]conformance.Report, error) {
	var reports []conformance.Report
	if adapter == "" {
		r, err := treeConstruction(dir, f)
		if err != nil {
			return nil, err
		}
		reports = append(reports, r...)
	} else if !slices.ContainsFunc(urlAdapters, func(a urlAdapter) bool { return a.name == adapter }) {
		return nil, fmt.Errorf("unknown URL adapter %q", adapter)
	}
	for _, a := range urlAdapters {
		if adapter != "" && a.name != adapter {
			continue
		}
		r, err := urlSuites(dir, f, a)
		if err != nil {
			return nil, err
		}
		reports = append(reports, r...)
	}
	return reports, nil
}

func filtered(cases []conformance.Case, f conformance.Filter) []conformance.Case {
	return slices.DeleteFunc(cases, func(c conformance.Case) bool { return !f.Path(c.ID) })
}
