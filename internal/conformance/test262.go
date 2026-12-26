package conformance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// RunTest262 runs the test262 checkout in dir against engine. A file is one
// case; it passes only if every mode it must run in passes. It returns a
// report for all tests and one that leaves out intl402 and Temporal.
func RunTest262(dir string, engine JSEngine, o Options) ([]Report, error) {
	var files []string
	root := os.DirFS(dir)
	err := fs.WalkDir(root, "test", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// _FIXTURE files are imported by module tests and are not tests.
		if strings.HasSuffix(p, ".js") && !strings.Contains(p, "_FIXTURE") && o.Filter.Path(p) {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	r := &test262{dir: dir, engine: engine, timeout: o.Timeout}
	cases := make([]Case, len(files))
	optional := make([]bool, len(files)) // intl402 or Temporal
	skipped := make([]bool, len(files))  // by the feature filter
	workers := o.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	next := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				name := files[i]
				cases[i] = Case{ID: name}
				source, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
				if err != nil {
					cases[i].Detail = err.Error()
					continue
				}
				m, err := parseMeta(string(source))
				optional[i] = strings.HasPrefix(name, "test/intl402/") ||
					strings.Contains(name, "/Temporal/") || slices.Contains(m.features, "Temporal")
				switch {
				case err != nil:
					cases[i].Detail = err.Error()
				case !o.Filter.Feature(m.features):
					skipped[i] = true
				default:
					if err := r.test(name, string(source), m); err != nil {
						cases[i].Detail = firstLine(err.Error())
					} else {
						cases[i].Pass = true
					}
				}
			}
		})
	}
	for i := range files {
		next <- i
	}
	close(next)
	wg.Wait()

	all := Report{Suite: "test262/" + engine.Name(), Commit: Test262.Commit}
	core := Report{Suite: "test262-core/" + engine.Name(), Commit: Test262.Commit, CountOnly: true}
	for i, c := range cases {
		if skipped[i] {
			continue
		}
		all.Cases = append(all.Cases, c)
		if !optional[i] {
			core.Cases = append(core.Cases, c)
		}
	}
	return []Report{all, core}, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

type test262 struct {
	dir     string
	engine  JSEngine
	timeout time.Duration
	harness sync.Map // file name -> source
}

func (r *test262) include(name string) (string, error) {
	if s, ok := r.harness.Load(name); ok {
		return s.(string), nil
	}
	data, err := os.ReadFile(filepath.Join(r.dir, "harness", name))
	if err != nil {
		return "", err
	}
	r.harness.Store(name, string(data))
	return string(data), nil
}

// test runs one file in each of its modes.
func (r *test262) test(name, source string, m meta) error {
	switch {
	case m.flag("module"), m.flag("raw"), m.flag("noStrict"):
		return r.guard(name, source, m)
	case m.flag("onlyStrict"):
		return r.guard(name, "\"use strict\";\n"+source, m)
	}
	if err := r.guard(name, source, m); err != nil {
		return fmt.Errorf("sloppy: %w", err)
	}
	if err := r.guard(name, "\"use strict\";\n"+source, m); err != nil {
		return fmt.Errorf("strict: %w", err)
	}
	return nil
}

var errTimeout = errors.New("timed out")

// guard runs one mode with a time limit, turning an engine panic into a
// failure.
func (r *test262) guard(name, source string, m meta) error {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("engine panic: %v", p)
			}
			done <- err
		}()
		err = r.run(ctx, name, source, m)
	}()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			return errTimeout
		}
		return err
	case <-ctx.Done():
	}
	// Give an interrupted engine a moment to return. One that is stuck in
	// native code is abandoned and keeps its goroutine until the run ends.
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	return errTimeout
}

const (
	asyncComplete = "Test262:AsyncTestComplete"
	asyncFailure  = "Test262:AsyncTestFailure:"
)

func (r *test262) run(ctx context.Context, name, source string, m meta) error {
	var printed []string
	realm, err := r.engine.NewRealm(JSHost{
		Print:    func(s string) { printed = append(printed, s) },
		Load:     r.load,
		CanBlock: !m.flag("CanBlockIsFalse"),
	})
	if err != nil {
		return err
	}
	defer realm.Close()
	// Stop returns false once Interrupt has started, so wait for it before
	// the realm is closed.
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(interrupted)
		realm.Interrupt()
	})
	defer func() {
		if !stop() {
			<-interrupted
		}
	}()

	if !m.flag("raw") {
		includes := []string{"assert.js", "sta.js"}
		if m.flag("async") {
			includes = append(includes, "doneprintHandle.js")
		}
		for _, inc := range append(includes, m.includes...) {
			s, err := r.include(inc)
			if err != nil {
				return err
			}
			if err := realm.Run("harness/"+inc, s); err != nil {
				return fmt.Errorf("harness %s: %w", inc, err)
			}
		}
	}

	if m.flag("module") {
		err = realm.RunModule(name, source)
	} else {
		err = realm.Run(name, source)
	}

	if m.negative {
		var js *JSError
		phase := m.phase
		if phase == "early" {
			phase = PhaseParse
		}
		switch {
		case err == nil:
			return fmt.Errorf("want %s %s, got no error", m.phase, m.errType)
		case errors.As(err, &js) && js.Phase == phase && js.Type == m.errType:
			return nil
		}
		return fmt.Errorf("want %s %s, got %w", m.phase, m.errType, err)
	}
	if err != nil {
		return err
	}
	if m.flag("async") {
		complete := false
		for _, s := range printed {
			if strings.HasPrefix(s, asyncFailure) {
				return errors.New(s)
			}
			complete = complete || s == asyncComplete
		}
		if !complete {
			return errors.New("async test did not call $DONE")
		}
	}
	return nil
}

// load reads a module from the tests.
func (r *test262) load(name string) (string, error) {
	name = path.Clean(name)
	if !strings.HasPrefix(name, "test/") {
		return "", fmt.Errorf("module %q is outside the tests", name)
	}
	data, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(name)))
	return string(data), err
}
