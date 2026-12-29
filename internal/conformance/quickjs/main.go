// Command quickjs runs test262 against QuickJS, as translated to Go by
// modernc.org/libquickjs, and compares the result with the baseline in
// internal/conformance. From this directory:
//
//	go run -mod=mod . -check
//
// docs/conformance.md describes it.
package main

import (
	"flag"

	"github.com/AriT93/bobo/internal/conformance"
)

const update = "(cd internal/conformance/quickjs && go run -mod=mod . -update)"

func main() {
	page := flag.Bool("page", false, "install page and worker realm features for filtered API tests")
	conformance.Main(update, func(o conformance.Options) ([]conformance.Report, error) {
		dir, err := conformance.Test262.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		return conformance.RunTest262(dir, engine{pageFeatures: *page}, o)
	})
}
