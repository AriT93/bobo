// Command quickjs runs test262 against QuickJS, as translated to Go by
// modernc.org/libquickjs, and compares the result with the baseline in
// internal/conformance. From this directory:
//
//	go run -mod=mod . -check
//
// docs/conformance.md describes it.
package main

import (
	"strings"

	"github.com/AriT93/bobo/internal/conformance"
)

const update = "(cd internal/conformance/quickjs && go run -mod=mod . -update)"

func main() {
	conformance.Main(update, func(o conformance.Options) ([]conformance.Report, error) {
		dir, err := conformance.Test262.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		reports, err := conformance.RunTest262(dir, engine{}, o)
		if err != nil {
			return nil, err
		}
		featureOptions := o
		featureOptions.Filter.RequiredPaths = [][]string{{
			"test/built-ins/Array/fromAsync/",
			"test/built-ins/DisposableStack/",
			"test/built-ins/AsyncDisposableStack/",
			"test/built-ins/SuppressedError/",
			"test/built-ins/Iterator/",
			"test/built-ins/Symbol/dispose",
			"test/built-ins/Symbol/asyncDispose",
			"test/built-ins/AsyncIteratorPrototype/",
			"test/built-ins/NativeErrors/SuppressedError",
		}}
		features, err := conformance.RunTest262(dir, engineJS{}, featureOptions)
		if err != nil {
			return nil, err
		}
		// The core subset holds the same tests again.
		for _, r := range features {
			if name, ok := strings.CutPrefix(r.Suite, "test262/"); ok {
				r.Suite = "test262-features/" + name
				reports = append(reports, r)
			}
		}
		return reports, nil
	})
}
