package wpt

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/internal/conformance"
)

//go:embed testharness.js
var testharness string

// wasmLeftOut are the tests that need a browser or that test another proposal
// than the JavaScript API.
var wasmLeftOut = []string{
	"wasm/jsapi/esm-integration/",  // modules as ES modules
	"wasm/jsapi/idlharness.any.js", // needs files from the rest of WPT
}

var metaScript = regexp.MustCompile(`(?m)^// META: script=(\S+)$`)

// WebAssembly runs the tests of the WebAssembly JavaScript API in dir.
func WebAssembly(dir string, f conformance.Filter) (conformance.Report, error) {
	r := conformance.Report{Suite: "wpt-wasm-jsapi/wasm", Commit: conformance.WPTWasm.Commit}
	err := fs.WalkDir(os.DirFS(dir), "wasm/jsapi", func(file string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(file, ".any.js") || !f.Path(file) ||
			slices.ContainsFunc(wasmLeftOut, func(s string) bool { return strings.HasPrefix(file, s) }) {
			return err
		}
		cases, err := wasmFile(dir, file)
		r.Cases = append(r.Cases, cases...)
		return err
	})
	return r, err
}

// wasmFile runs one file. Its first case says whether the scripts ran at all.
func wasmFile(dir, file string) ([]conformance.Case, error) {
	src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if err != nil {
		return nil, err
	}
	type script struct{ name, src string }
	var scripts []script
	for _, m := range metaScript.FindAllSubmatch(src, -1) {
		name := string(m[1])
		if !strings.HasPrefix(name, "/") {
			name = path.Join("/", path.Dir(file), name)
		}
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		scripts = append(scripts, script{name, string(b)})
	}
	scripts = append(scripts, script{file, string(src)})

	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	var failure error // of a script outside of any test
	rt, err := js.New(js.Options{OnError: func(_ *js.Realm, err error) { failure = cmp.Or(failure, err) }})
	if err != nil {
		return nil, err
	}
	defer rt.Close()
	loop := js.NewLoop(rt, js.LoopOptions{})
	engine, err := wasm.New(rt, wasm.Options{Loop: loop})
	if err != nil {
		return nil, err
	}
	var rl *js.Realm
	var results *js.Ref
	err = rt.Do(ctx, func() error {
		if rl, err = rt.NewRealm(); err != nil {
			return err
		}
		if err := engine.Install(rl); err != nil {
			return err
		}
		v, err := rl.Eval("testharness.js", testharness)
		if err != nil {
			return err
		}
		results, err = rt.NewRef(nil, v)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, s := range scripts {
		loop.Post(js.SourceDOM, func() error {
			if failure != nil {
				return nil
			}
			_, err := rl.Eval(s.name, s.src)
			return err
		})
	}
	run, end := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- loop.Run(run) }()
	if err := loop.WaitSettled(ctx, 0, 0); err != nil {
		failure = cmp.Or(failure, fmt.Errorf("did not end: %w", err))
	}
	end()
	<-done

	var list [][2]string
	err = rt.Do(context.Background(), func() error {
		v, _ := results.Value()
		if v, err = rl.Call(v, js.Undefined); err != nil {
			return err
		}
		s, err := rl.ToString(v)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(s), &list)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	cases := []conformance.Case{{ID: file, Pass: failure == nil}}
	if failure != nil {
		cases[0].Detail = failure.Error()
	}
	seen := map[string]int{}
	for _, t := range list {
		id := file + ": " + strings.Join(strings.Fields(t[0]), " ")
		if seen[id]++; seen[id] > 1 {
			id += fmt.Sprintf(" (%d)", seen[id])
		}
		cases = append(cases, conformance.Case{ID: id, Pass: t[1] == "", Detail: t[1]})
	}
	return cases, nil
}
