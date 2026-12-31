// Command conformance runs the WPT suites and compares them with the baseline
// in internal/conformance. It is a development tool and is not released.
// docs/conformance.md describes it.
package main

import (
	"flag"
	"os"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/internal/conformance"
	"github.com/AriT93/bobo/internal/conformance/wpt"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "content" {
		os.Exit(content.Main("", os.Args[2:]))
	}
	workers := flag.Bool("worker-tests", false, "run only dedicated worker tests")
	frames := flag.Bool("frames", false, "run only the frame tests through the broker")
	adapter := flag.String("url-adapter", "", "run only the URL adapter `name` (default: all)")
	indexed := flag.Bool("indexeddb", false, "run only IndexedDB pages")
	reftests := flag.Bool("reftests", false, "run the pinned CSS reftest suites")
	reftestOut := flag.String("reftest-out", "", "write failure images to `DIR` (at most 50)")
	storage := flag.Bool("webstorage", false, "run only the Web Storage pages")
	only := flag.Bool("pages", false, "run only the tests that load as a page, with the slow ones")
	conformance.Main("go run ./internal/tools/conformance -update", func(o conformance.Options) ([]conformance.Report, error) {
		storageReport := func() (conformance.Report, error) {
			dir, err := conformance.WPTStorage.Fetch(o.Cache)
			if err != nil {
				return conformance.Report{}, err
			}
			return wpt.Storage(dir, o.Filter)
		}
		indexedReport := func() (conformance.Report, error) {
			dir, err := conformance.WPTIndexedDB.Fetch(o.Cache)
			if err != nil {
				return conformance.Report{}, err
			}
			return wpt.IndexedDB(dir, o.Filter)
		}
		if *workers {
			return wpt.Workers(o, *only)
		}
		if *reftests {
			dir, err := conformance.WPTLayout.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			return wpt.Reftests(dir, o.Filter, o.Workers, *reftestOut)
		}
		if *frames {
			return wpt.Frames(o)
		}
		if *indexed {
			r, err := indexedReport()
			return []conformance.Report{r}, err
		}
		if *storage {
			r, err := storageReport()
			return []conformance.Report{r}, err
		}
		pages := func() ([]conformance.Report, error) {
			dir, err := conformance.WPTPages.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			apis, err := conformance.WPTAPIs.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			streams, err := conformance.WPTStreams.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			reports, err := wpt.Pages(dir, apis, streams, wpt.PageSuites, o.Filter, *only)
			if err != nil {
				return nil, err
			}
			if *only {
				if dir, err = conformance.WPTStyles.Fetch(o.Cache); err != nil {
					return nil, err
				}
				more, err := wpt.Pages(dir, "", "", wpt.StyleSuites, o.Filter, true)
				if err != nil {
					return nil, err
				}
				reports = append(reports, more...)
			}
			r, err := storageReport()
			if err != nil {
				return nil, err
			}
			index, err := indexedReport()
			if err != nil {
				return nil, err
			}
			more, err := wpt.Workers(o, *only)
			return append(append(reports, r, index), more...), err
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
		if err != nil {
			return nil, err
		}
		acid, err := wpt.Acid(o)
		if err != nil {
			return nil, err
		}
		reports = append(reports, acid...)
		frameReports, err := wpt.Frames(o)
		return append(append(append(append(reports, wasmReport), layoutReports...), pageReports...), frameReports...), err
	})
}
