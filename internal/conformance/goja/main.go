// Command goja runs test262 against the goja JavaScript engine and compares
// the result with the baseline in internal/conformance. From this directory:
//
//	go run -mod=mod . -check
//
// docs/conformance.md describes it.
package main

import "github.com/AriT93/bobo/internal/conformance"

func main() {
	conformance.Main(func(o conformance.Options) ([]conformance.Report, error) {
		dir, err := conformance.Test262.Fetch(o.Cache)
		if err != nil {
			return nil, err
		}
		return conformance.RunTest262(dir, &engine{}, o)
	})
}
