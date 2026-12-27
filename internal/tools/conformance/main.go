// Command conformance runs the WPT suites and compares them with the baseline
// in internal/conformance. It is a development tool and is not released.
// docs/conformance.md describes it.
package main

import (
	"flag"

	"github.com/AriT93/bobo/internal/conformance"
	"github.com/AriT93/bobo/internal/conformance/wpt"
)

func main() {
	adapter := flag.String("url-adapter", "", "run only the URL adapter `name` (default: all)")
	only := flag.Bool("pages", false, "run only the tests that load as a page, with the slow ones")
	conformance.Main("go run ./internal/tools/conformance -update", func(o conformance.Options) ([]conformance.Report, error) {
		pages := func() ([]conformance.Report, error) {
			dir, err := conformance.WPTPages.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			reports, err := wpt.Pages(dir, wpt.PageSuites, o.Filter, *only)
			if err != nil || !*only {
				return reports, err
			}
			if dir, err = conformance.WPTStyles.Fetch(o.Cache); err != nil {
				return nil, err
			}
			more, err := wpt.Pages(dir, wpt.StyleSuites, o.Filter, true)
			return append(reports, more...), err
		}
		if *only {
			return pages()
		}
		dir, err := conformance.WPT.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		reports, err := wpt.Run(dir, o.Filter, *adapter)
		if err != nil || *adapter != "" {
			return reports, err
		}
		encodingDir, err := conformance.WPTEncoding.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		encodingReports, err := wpt.Encoding(encodingDir, dir, o.Filter)
		if err != nil {
			return nil, err
		}
		reports = append(reports, encodingReports...)
		wasmDir, err := conformance.WPTWasm.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		wasmReport, err := wpt.WebAssembly(wasmDir, o.Filter)
		if err != nil {
			return nil, err
		}
		layoutDir, err := conformance.WPTLayout.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		layoutReports, err := wpt.Layout(layoutDir, o.Filter, o.Workers)
		if err != nil {
			return nil, err
		}
		pageReports, err := pages()
		return append(append(append(reports, wasmReport), layoutReports...), pageReports...), err
	})
}
