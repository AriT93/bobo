// Command webidlgen generates Go bindings from Web IDL files. See the README of
// package webidl.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/AriT93/bobo/engine/webidl"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "webidlgen:", err)
		os.Exit(1)
	}
}

func run() error {
	pkg := flag.String("package", "", "name of the package with the bindings")
	out := flag.String("o", "", "file for the bindings")
	types := flag.String("types", "", "import path of the package with the types")
	typesOut := flag.String("types-o", "", "file for the types")
	flag.Parse()
	if *pkg == "" || *out == "" || *types == "" || *typesOut == "" || flag.NArg() == 0 {
		flag.Usage()
		return errors.New("all flags and at least one IDL file are needed")
	}
	var defs []*webidl.Definition
	for _, name := range flag.Args() {
		src, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		d, err := webidl.Parse(name, string(src))
		if err != nil {
			return err
		}
		defs = append(defs, d...)
	}
	res, err := webidl.Generate(defs, webidl.Config{Package: *pkg, Types: *types})
	if err != nil {
		return err
	}
	if err := os.WriteFile(*typesOut, res.Types, 0o644); err != nil {
		return err
	}
	return os.WriteFile(*out, res.Bindings, 0o644)
}
