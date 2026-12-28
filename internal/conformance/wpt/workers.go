package wpt

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/AriT93/bobo/internal/conformance"
)

// Workers runs the worker variants as actual dedicated workers, with WPT's
// harness in the worker. The page takes the results of its completion message.
func Workers(o conformance.Options, all bool) ([]conformance.Report, error) {
	type group struct {
		source conformance.Source
		suites []PageSuite
	}
	groups := []group{
		{conformance.WPTWorkers, []PageSuite{{dir: "workers", api: true}}},
		{conformance.WPTIndexedDB, []PageSuite{{dir: "IndexedDB", api: true, slow: true}}},
		{conformance.WPTStorage, []PageSuite{{dir: "webstorage", api: true}}},
	}
	for _, s := range PageSuites {
		source := conformance.WPTPages
		if s.streams {
			source = conformance.WPTStreams
		} else if s.api {
			source = conformance.WPTAPIs
		}
		groups = append(groups, group{source, []PageSuite{s}})
	}
	if all {
		groups = append(groups, group{conformance.WPTStyles, StyleSuites})
	}
	var reports []conformance.Report
	for _, g := range groups {
		for _, s := range g.suites {
			if !all && s.dir != "workers" && s.dir != "dom/abort" {
				continue
			}
			dir, err := g.source.Fetch(o.Cache)
			if err != nil {
				return nil, err
			}
			files, err := workerFiles(dir, s.dir, o.Filter, all)
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				continue
			}
			r := conformance.Report{Suite: "wpt-" + strings.ReplaceAll(s.dir, "/", "-") + "-workers/engine-web", Commit: g.source.Commit}
			if s.dir == "workers" {
				r.Suite = "wpt-workers/engine-web"
			}
			results := make([][]conformance.Case, len(files))
			room := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)*3/4))
			var wg sync.WaitGroup
			for i, file := range files {
				wg.Go(func() {
					room <- struct{}{}
					defer func() { <-room }()
					results[i] = pageFile(dir, file, true)
				})
			}
			wg.Wait()
			if s.dir == "workers" && all {
				slow := conformance.Report{Suite: "wpt-workers-slow/engine-web", Commit: r.Commit}
				for i, file := range files {
					if fastWorkerPage(file) {
						r.Cases = append(r.Cases, results[i]...)
					} else {
						slow.Cases = append(slow.Cases, results[i]...)
					}
				}
				reports = append(reports, slow)
			} else {
				r.Cases = slices.Concat(results...)
			}
			reports = append(reports, r)
		}
	}
	return reports, nil
}

func workerFiles(dir, suite string, f conformance.Filter, all bool) ([]string, error) {
	var files []string
	err := fs.WalkDir(os.DirFS(dir), suite, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(file, "-manual.") {
			return err
		}
		if strings.Contains(file, "/resources/") || strings.Contains(file, "/support/") || strings.Contains(file, "/tools/") {
			return nil
		}
		if !strings.HasSuffix(file, ".worker.js") && !strings.HasSuffix(file, ".any.js") {
			return nil
		}
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			return err
		}
		global := meta(src, "global")
		if strings.HasSuffix(file, ".any.js") && len(global) > 0 && !slices.ContainsFunc(strings.Split(global[0], ","), func(s string) bool { return s == "worker" || s == "dedicatedworker" }) {
			return nil
		}

		if !all && suite == "workers" && !fastWorkerPage(file) {
			return nil
		}
		if strings.HasSuffix(file, ".any.js") {
			file = strings.TrimSuffix(file, ".js") + ".worker.js"
		}
		if f.Path(file) {
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if suite == "workers" {
		pages, err := pageFiles(dir, suite, f)
		if err != nil {
			return nil, err
		}
		for _, file := range pages {
			if !strings.HasSuffix(file, ".any.js") && (all || fastWorkerPage(file)) {
				files = append(files, file)
			}
		}
	}
	slices.Sort(files)
	return files, nil
}

// The slow group includes tests needing server handlers, long timers or large
// numbers of new workers. Keep the default check on short standalone pages.
func fastWorkerPage(file string) bool {
	for _, part := range []string{"shared-worker", "sharedworker", "modules/", "semantics/", "baseurl/", "interfaces/WorkerGlobalScope/onerror/", "timeout-", "setinterval", "request-animation-frame", "data-url", "postmessage-happens-in-parallel"} {
		if strings.Contains(strings.ToLower(file), strings.ToLower(part)) {
			return false
		}
	}
	return true
}

func (h *pageHost) workerPage(file string) ([]byte, map[string][]string, error) {
	script := strings.TrimSuffix(file, ".html") + ".js"
	name, _ := json.Marshal(script)
	return []byte(`<!doctype html><script>
	const worker = new Worker(` + string(name) + `)
	worker.onmessage = ({data}) => {
		if (data.type !== "complete") return
		const {status, tests} = data
		__report(JSON.stringify([status.status, String(status.message ?? ""),
			tests.map(t => [String(t.name), t.status === 0 ? "" : String(t.message || "status " + t.status)])]))
		worker.terminate()
	}
	worker.onerror = e => __report(JSON.stringify([1, e.message || "worker failed", []]))
	function timeout() { __report(JSON.stringify([2, "worker did not finish", []])) }
	</script>`), map[string][]string{"content-type": {"text/html"}}, nil
}

func (h *pageHost) workerScript(file string) ([]byte, map[string][]string, error) {
	script := file
	if strings.HasSuffix(script, ".any.worker.js") {
		script = strings.TrimSuffix(script, ".worker.js") + ".js"
	}
	src, err := os.ReadFile(filepath.Join(h.dir, filepath.FromSlash(script)))
	if err != nil {
		return nil, nil, err
	}
	scripts := meta(src, "script")
	if !strings.Contains(string(src), `importScripts("/resources/testharness.js")`) {
		scripts = append([]string{"/resources/testharness.js"}, scripts...)
	}
	if len(scripts) == 0 {
		return src, map[string][]string{"content-type": {"text/javascript"}}, nil
	}
	if script == file {
		// A .worker.js file is the script itself, with a harness prefix.
		args, _ := json.Marshal(scripts)
		return append([]byte("importScripts(..."+string(args)+");\n"), append(src, []byte("\ndone();")...)...), map[string][]string{"content-type": {"text/javascript"}}, nil
	}
	scripts = append(scripts, path.Base(script))
	args, _ := json.Marshal(scripts)
	return []byte("importScripts(..." + string(args) + "); done();"), map[string][]string{"content-type": {"text/javascript"}}, nil
}
