package wpt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/web"
	"github.com/AriT93/bobo/internal/conformance"
)

// PageSuite is a directory that runs as pages, with a report of its own. One that
// waits for timers most of the time runs on request only.
type PageSuite struct {
	dir  string
	slow bool
	api  bool // of conformance.WPTAPIs, with the fetch of the engine
	// streams takes the files from conformance.WPTStreams.
	streams bool
}

// imageSuite runs with heavy resources allowed.
const imageSuite = "html/semantics/embedded-content/the-img-element"

// These pages need image bytes and dimensions to test image loading behavior.
var heavyResourceFiles = []string{
	imageSuite + "/",
	"html/semantics/forms/the-input-element/image-width-height.html",
}

func needsHeavyResources(file string) bool {
	for _, path := range heavyResourceFiles {
		if strings.HasSuffix(path, "/") && strings.HasPrefix(file, path) || file == path {
			return true
		}
	}
	return false
}

// PageSuites are in the checkouts of WPTPages and WPTAPIs, and StyleSuites in
// WPTStyles.
var PageSuites = []PageSuite{
	{dir: "dom/abort"}, {dir: "dom/collections"}, {dir: "dom/events", slow: true}, {dir: "dom/lists"}, {dir: "dom/nodes"},
	{dir: "dom/ranges"}, {dir: "dom/traversal"}, {dir: "html/dom", slow: true}, {dir: "html/syntax"},
	{dir: "html/semantics/scripting-1", slow: true}, {dir: imageSuite, slow: true},
	{dir: "custom-elements", slow: true},
	{dir: "fetch/api", api: true}, {dir: "xhr", slow: true, api: true}, {dir: "FileAPI", api: true}, {dir: "encoding", slow: true, api: true},
	{dir: "html/webappapis/structured-clone", api: true}, {dir: "webmessaging", slow: true, api: true},
	{dir: "WebCryptoAPI", slow: true, api: true}, {dir: "html/semantics/forms", slow: true, api: true}, {dir: "websockets", slow: true, api: true},
	{dir: "eventsource", slow: true, api: true},
	{dir: "streams", api: true, streams: true}, {dir: "compression", api: true, streams: true},
}
var StyleSuites = []PageSuite{
	{dir: "css/css-grid/grid-definition"}, {dir: "css/css-grid/parsing"},
	{dir: "css/css-writing-modes", slow: true},
	{dir: "css/cssom", slow: true}, {dir: "css/cssom-view", slow: true}, {dir: "resize-observer", slow: true}, {dir: "intersection-observer", slow: true},
}

const pageOrigin = "http://web-platform.test:8000"

var (
	// The tests that run by themselves and report through testharness.js.
	harness  = regexp.MustCompile(`src\s*=\s*["']?/resources/testharness\.js`)
	metaLine = regexp.MustCompile(`(?m)^// META: (\w+)=(.*?)\r?$`)
	pipe     = regexp.MustCompile(`(header|status|trickle)\(([^)]*)\)`)
	template = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
)

// Pages runs the tests of suites in dir that need a document, in this process
// and with WPT's own testharness.js. Without all it leaves out the slow
// directories.
func Pages(dir, apis, streams string, suites []PageSuite, f conformance.Filter, all bool) ([]conformance.Report, error) {
	var reports []conformance.Report
	for _, s := range suites {
		if s.slow && !all {
			continue
		}
		suite, from := s.dir, dir
		switch {
		case s.streams:
			from = streams
		case s.api:
			from = apis
		}
		shared := ""
		if s.api {
			shared = dir
		}
		r, err := pageReport(from, suite, f, s.api, shared)
		if err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// Storage runs the Web Storage pages in their own pinned checkout.
func Storage(dir string, f conformance.Filter) (conformance.Report, error) {
	return pageReport(dir, "webstorage", f, true, "")
}

func IndexedDB(dir string, f conformance.Filter) (conformance.Report, error) {
	return pageReport(dir, "IndexedDB", f, true, "")
}

func pageReport(from, suite string, f conformance.Filter, api bool, shared string) (conformance.Report, error) {
	files, err := pageFiles(from, suite, f)
	if err != nil {
		return conformance.Report{}, err
	}
	if strings.HasPrefix(suite, "dom/") || suite == "html/semantics/forms" || suite == "FileAPI" || suite == "custom-elements" {
		kept := files[:0]
		for _, file := range files {
			src, err := os.ReadFile(filepath.Join(from, filepath.FromSlash(file)))
			if err != nil {
				return conformance.Report{}, err
			}
			usesFrames := suite == "html/semantics/forms" && formsFileUsesFrames(file, src)
			if strings.HasPrefix(suite, "dom/") {
				usesFrames = domFileUsesFrames(file, src)
			}
			if suite == "FileAPI" {
				usesFrames = fileAPIFileUsesFrames(file, src)
			}
			if suite == "custom-elements" {
				usesFrames = customElementsFileUsesFrames(src)
			}
			if !usesFrames {
				kept = append(kept, file)
			}
		}
		files = kept
	}
	if suite == "fetch/api" {
		files = slices.DeleteFunc(files, func(file string) bool { return !fetchPageFile(file) })
	}
	results := make([][]conformance.Case, len(files))
	var wg sync.WaitGroup
	room := make(chan struct{}, max(runtime.GOMAXPROCS(0)*3/4, 1))
	for i, file := range files {
		wg.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			results[i] = pageFile(from, file, api, shared)
		})
	}
	wg.Wait()
	r := conformance.Report{Suite: "wpt-" + strings.ReplaceAll(suite, "/", "-") + "/engine-web", Commit: conformance.WPTPages.Commit}
	r.Cases = slices.Concat(results...)
	return r, nil
}

func fetchPageFile(file string) bool {
	return strings.Contains(file, ".https.") || strings.Contains(file, ".h2.")
}

func fetchBrokerFile(file string) bool { return !fetchPageFile(file) }

func skipPage(file string) bool {
	for _, part := range []string{"getter-tampered", "/resources/", "/support/", "/crashtests/", "/tools/",
		"/legacy-mb-", "/modern-algos/", "/secure-curves/", "/okp_"} {
		if strings.Contains(file, part) {
			return true
		}
	}
	return false
}

func customElementsFileUsesFrames(src []byte) bool {
	text := string(src)
	return frameUse.Match(src) || strings.Contains(text, "targetted-form.js") || strings.Contains(text, "test_with_window(") ||
		strings.Contains(text, "create_window_in_test(") || strings.Contains(text, "create_window_in_test_async(") ||
		strings.Contains(text, "document_types(")
}

func pageFiles(dir, suite string, f conformance.Filter) (files []string, err error) {
	err = fs.WalkDir(os.DirFS(dir), suite, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !f.Path(file) || strings.Contains(file, "-manual.") {
			return err
		}
		// NodeList-static-length-getter-tampered has tests of 50 million steps
		// for engines that compile.
		// The legacy multi-byte tests of encoding need frames and make 700,000
		// subtests. The others are of algorithms that are still drafts.
		if skipPage(file) {
			return nil
		}
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			return err
		}
		switch path.Ext(file) {
		case ".html", ".htm", ".xhtml", ".xml", ".svg":
			if !harness.Match(b) {
				return nil
			}
		case ".js":
			if strings.HasSuffix(file, ".any.js") {
				global := meta(b, "global")
				if len(global) > 0 && !strings.Contains(global[0], "window") {
					return nil
				}
			} else if !strings.HasSuffix(file, ".window.js") {
				return nil
			}
		default:
			return nil
		}
		files = append(files, file)
		return nil
	})
	return files, err
}

func meta(src []byte, key string) (values []string) {
	for _, m := range metaLine.FindAllSubmatch(src, -1) {
		if string(m[1]) == key {
			values = append(values, string(m[2]))
		}
	}
	return values
}

// report takes the results from testharness.js as [status, message, tests].
const report = `setup({output: false, explicit_timeout: true});
add_completion_callback((tests, status) => __report(JSON.stringify([status.status, String(status.message ?? ""),
	tests.map(t => [String(t.name), t.status === t.PASS ? "" : String(t.message || "status " + t.status)])])));`

const consoleForTests = `globalThis.console = {log() {}, info() {}, warn() {}, error() {}, debug() {}}; 0`

// fetchForTests is a console and as much of fetch as test scripts need for their data.
const fetchForTests = `(get => { globalThis.console = {log() {}, info() {}, warn() {}, error() {}, debug() {}}
	globalThis.fetch = async url => {
	const text = get(new URL(url, document.baseURI).href)
	if (text === null) throw new TypeError("not found")
	return {ok: true, status: 200, text: async () => text, json: async () => JSON.parse(text)}
} })`

// pageHost serves the checkout.
type pageHost struct {
	dir        string
	shared     string // shared WPT resources from the full pages checkout
	apis       bool
	testdriver bool
	origin     string // of the page
	ports      [2]string
	reporter   string
	instrument func(string, []byte) []byte
	workerFile string

	touched atomic.Int64 // when the server was last heard
	mu      sync.Mutex
	log     []string
	stashMu sync.Mutex
	stash   map[string]fetchStash
}

// read returns a file as the server of WPT would send it.
func (h *pageHost) read(u *url.URL) (body []byte, header map[string][]string, err error) {
	file := path.Clean("/" + u.Path)
	header = map[string][]string{}
	name := func(s string) string { return filepath.Join(h.dir, filepath.FromSlash(s)) }
	switch {
	case strings.HasSuffix(file, ".any.worker.html"), strings.HasSuffix(file, ".worker.html"):
		return h.workerPage(file)
	case file == h.workerFile:
		return h.workerScript(file)
	case file == "/resources/testharnessreport.js":
		script := h.reporter
		if script == "" {
			script = report
		}
		return []byte(script), map[string][]string{"content-type": {"text/javascript"}}, nil
	case file == "/resources/testdriver-vendor.js" && h.testdriver:
		return []byte(testdriverVendor), map[string][]string{"content-type": {"text/javascript"}}, nil
	case strings.HasSuffix(file, ".window.html"), strings.HasSuffix(file, ".any.html"):
		script := strings.TrimSuffix(file, ".html") + ".js"
		src, err := os.ReadFile(name(script))
		if err != nil {
			return nil, nil, err
		}
		var b strings.Builder
		b.WriteString("<!doctype html>\n<meta charset=utf-8>\n")
		for _, t := range meta(src, "title") {
			b.WriteString("<title>" + t + "</title>\n")
		}
		b.WriteString("<script src=/resources/testharness.js></script>\n<script src=/resources/testharnessreport.js></script>\n")
		for _, s := range meta(src, "script") {
			b.WriteString(`<script src="` + s + "\"></script>\n")
		}
		b.WriteString("<div id=log></div>\n<script src=\"" + script + "\"></script>\n")
		return []byte(b.String()), map[string][]string{"content-type": {"text/html; charset=utf-8"}}, nil
	case file == "/workers/support/imported_script.py":
		kind, err := url.QueryUnescape(strings.TrimPrefix(u.RawQuery, "mime="))
		return []byte{}, map[string][]string{"content-type": {kind}}, err
	case path.Ext(file) == ".py":
		return nil, nil, errors.New("no Python here")
	}
	if body, err = os.ReadFile(name(file)); err != nil {
		if h.shared == "" {
			return nil, nil, err
		}
		body, err = os.ReadFile(filepath.Join(h.shared, filepath.FromSlash(strings.TrimPrefix(file, "/"))))
		if err != nil {
			return nil, nil, err
		}
	}
	expand := func(b []byte) []byte {
		return template.ReplaceAllFunc(b, func(m []byte) []byte {
			switch key := string(m[2 : len(m)-2]); key {
			case "host", "domains[]", "hosts[][]":
				return []byte("web-platform.test")
			case "domains[www]", "domains[www1]", "domains[www2]":
				return []byte(key[8:len(key)-1] + ".web-platform.test")
			case "hosts[][www]", "hosts[][www1]", "hosts[][www2]":
				return []byte(key[8:len(key)-1] + ".web-platform.test")
			case "location[port]":
				return []byte(u.Port())
			case "hosts[][nonexistent]":
				return []byte("nonexistent.web-platform.test")
			case "hosts[alt][]":
				return []byte("not-web-platform.test")
			case "ports[http][0]":
				if h.ports[0] != "" {
					return []byte(h.ports[0])
				}
				return []byte("8000")
			case "ports[http][1]":
				if h.ports[1] != "" {
					return []byte(h.ports[1])
				}
				return []byte("8001")
			case "ports[https][0]", "ports[wss][0]", "ports[h2][0]":
				return []byte("8443")
			case "ports[https][1]":
				return []byte("8444")
			case "ports[ws][0]":
				return []byte("8000")
			case "location[host]":
				return []byte(u.Host)
			case "location[path]":
				return []byte(u.Path)
			case "location[scheme]":
				return []byte(u.Scheme)
			default:
				if q, ok := strings.CutPrefix(key, "GET["); ok {
					return []byte(u.Query().Get(strings.TrimSuffix(q, "]")))
				}
				return m
			}
		})
	}
	if strings.Contains(path.Base(file), ".sub.") || u.Query().Get("pipe") == "sub" {
		body = expand(body)
	}
	header["content-type"] = []string{contentType(file)}
	for _, s := range []string{path.Dir(file) + "/__dir__.headers", file + ".headers", file + ".sub.headers"} {
		b, err := os.ReadFile(name(s))
		if err != nil {
			continue
		}
		if strings.HasSuffix(s, ".sub.headers") {
			b = expand(b)
		}
		for line := range strings.Lines(string(b)) {
			if k, v, ok := strings.Cut(line, ":"); ok {
				k = strings.ToLower(strings.TrimSpace(k))
				if k == "content-type" {
					header[k] = nil
				}
				header[k] = append(header[k], strings.TrimSpace(v))
			}
		}
	}
	return body, header, nil
}

func contentType(file string) string {
	switch path.Ext(file) {
	case ".html", ".htm":
		return "text/html"
	case ".xhtml", ".xht":
		return "application/xhtml+xml"
	case ".xml":
		return "text/xml"
	case ".svg":
		return "image/svg+xml"
	case ".js", ".mjs":
		return "text/javascript"
	case ".json":
		return "application/json"
	}
	return mime.TypeByExtension(path.Ext(file))
}

func (h *pageHost) Fetch(ctx context.Context, r web.Request) (*web.Response, error) {
	// Scripts name a method, loads of elements do not.
	if h.apis && r.Destination == "" {
		return h.api(r)
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(r.URL, "data:") {
		data, kind, err := fetch.ParseDataURL(r.URL, 8<<20)
		if err != nil {
			return nil, err
		}
		return &web.Response{URL: r.URL, Status: 200, ContentType: kind, Body: io.NopCloser(bytes.NewReader(data))}, nil
	}
	if r.Destination == "script" && r.Mode == "no-cors" && u.Path == "/common/redirect.py" {
		next, err := url.Parse(u.Query().Get("location"))
		if err != nil {
			return nil, err
		}
		r.URL = next.String()
		u = next
	}
	if u.Path == "/common/slow.py" {
		// Tests hold back the load event with it: an answer at once is a race.
		ms, err := strconv.Atoi(orElse(u.Query().Get("delay"), "2000"))
		if err != nil {
			return nil, err
		}
		select {
		case <-time.After(time.Duration(min(max(ms, 0), 3000)) * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &web.Response{URL: r.URL, Status: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	res := &web.Response{URL: r.URL, Status: 200, CrossOrigin: !strings.HasPrefix(r.URL, h.origin+"/")}
	body, header, err := h.read(u)
	if errors.Is(err, fs.ErrNotExist) {
		res.Status, err = 404, nil
	}
	res.Status = applyPipe(u, header, res.Status)
	if err != nil {
		return nil, err
	}
	if res.CrossOrigin && r.Mode != "no-cors" {
		if !slices.Contains(header["access-control-allow-origin"], "*") {
			return nil, errors.New("no access")
		}
		res.CrossOrigin = false
	}
	if r.Destination == "worker" {
		res.WorkerPolicies = header["content-security-policy"]
	}
	if t := header["content-type"]; len(t) > 0 {
		res.ContentType = t[0]
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	return res, nil
}

func applyPipe(u *url.URL, header map[string][]string, status int) int {
	for _, m := range pipe.FindAllStringSubmatch(u.Query().Get("pipe"), -1) {
		if m[1] == "status" {
			fmt.Sscan(m[2], &status)
		} else if m[1] == "trickle" {
			var seconds float64
			fmt.Sscanf(m[2], "d%g", &seconds)
			time.Sleep(time.Duration(min(seconds, 5) * float64(time.Second)))
		} else if k, v, ok := strings.Cut(m[2], ","); ok {
			appendValue := false
			if value, flag, found := strings.Cut(v, ","); found {
				v, appendValue = value, strings.EqualFold(flag, "true")
			}
			key := strings.ToLower(k)
			v = strings.ReplaceAll(v, `\`, "")
			if appendValue {
				header[key] = append(header[key], v)
			} else {
				header[key] = []string{v}
			}
		}
	}
	return status
}

func (h *pageHost) Cookie() string          { return "" }
func (h *pageHost) SetCookie(string)        {}
func (h *pageHost) Navigate(web.Navigation) {}
func (h *pageHost) Console(_, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.log) < 5 {
		h.log = append(h.log, text)
	}
}

// pageFile runs one test. Its first case says whether the harness was content.

func pageFile(dir, file string, apis bool, sharedDirs ...string) []conformance.Case {
	shared := ""
	if len(sharedDirs) > 0 {
		shared = sharedDirs[0]
	}
	h := &pageHost{dir: dir, shared: shared, apis: apis, testdriver: true, origin: pageOrigin}
	if strings.HasSuffix(file, ".worker.js") {
		h.workerFile = "/" + file
	}
	if apis && strings.Contains(file, ".https.") {
		h.origin = "https://web-platform.test:8443"
	}
	text, err := h.run(file)
	return reportCases(file, text, err, h.log)
}

func reportCases(file, text string, err error, log []string) []conformance.Case {
	var out struct {
		status  int
		message string
		tests   [][2]string
	}
	if err == nil {
		err = json.Unmarshal([]byte(text), &[]any{&out.status, &out.message, &out.tests})
	}
	first := conformance.Case{ID: file, Pass: err == nil && out.status == 0}
	switch {
	case err != nil:
		first.Detail = err.Error() + ": " + strings.Join(log, "; ")
	case !first.Pass:
		first.Detail = fmt.Sprintf("status %d: %s", out.status, out.message)
	}
	cases := []conformance.Case{first}
	seen := map[string]int{}
	for _, t := range out.tests {
		id := file + ": " + strings.Join(strings.Fields(t[0]), " ")
		if seen[id]++; seen[id] > 1 {
			id += fmt.Sprintf(" (%d)", seen[id])
		}
		cases = append(cases, conformance.Case{ID: id, Pass: t[1] == "", Detail: t[1]})
	}
	return cases
}

func (h *pageHost) run(file string) (result string, err error) {
	address := h.origin + "/" + strings.TrimSuffix(file, ".js")
	if strings.HasSuffix(file, ".js") {
		address += ".html"
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	body, header, err := h.read(u)
	if err != nil {
		return "", err
	}
	ended := false
	reported := make(chan struct{})
	budget := 30 * time.Second
	if strings.HasSuffix(file, ".js") {
		script := strings.Replace(file, ".any.worker.js", ".any.js", 1)
		src, err := os.ReadFile(filepath.Join(h.dir, filepath.FromSlash(script)))
		if err == nil && slices.Contains(meta(src, "timeout"), "long") {
			budget = 4 * time.Minute
		}
	}
	// The thousands of short operations of a crypto worker leave quiet gaps too.
	waitReport := h.workerFile != "" && budget > 30*time.Second
	if h.workerFile != "" && strings.HasPrefix(file, "WebCryptoAPI/") {
		budget, waitReport = 4*time.Minute, true // it ends with the report
	}
	p, err := web.New(web.Options{Host: h, AllowHeavyResources: needsHeavyResources(file),
		JS: js.Options{OnPanic: func(v any, stack []byte) { h.Console("error", fmt.Sprintf("panic: %v\n%s", v, stack)) }},
		// For a script that never ends. Other agents may be slow, so it is long.
		Loop: js.LoopOptions{TaskLimit: 2 * time.Minute, ChildHorizon: budget},
		// One task of a crypto worker can run thousands of cases.
		WorkerTaskLimit: max(budget, time.Minute),
		Layout:          web.Rendered(layout.Options{Width: 800, Height: 600, Measurer: ahem{layout.NewMeasurer()}}),
		Setup: func(p *web.Page) error {
			rl := p.Realm
			if h.testdriver {
				input, err := rl.NewFunction("__wptInput", 1, func(c *js.Call) (js.Value, error) {
					encoded, err := rl.ToString(c.Arg(0))
					if err != nil {
						return js.Undefined, err
					}
					var op testdriverOperation
					if err := json.Unmarshal([]byte(encoded), &op); err != nil {
						return js.Undefined, err
					}
					pending, err := rl.NewPromise()
					if err != nil {
						return js.Undefined, err
					}
					p.Loop.Post(js.SourceUser, func() error {
						var err error
						if op.Kind == "key" {
							err = p.Key(web.KeyInput{Key: op.Key, Code: op.Code, Down: op.Down,
								CtrlKey: op.Ctrl, ShiftKey: op.Shift, AltKey: op.Alt, MetaKey: op.Meta})
						} else {
							err = p.Pointer(web.PointerInput{Action: op.Action, X: op.X, Y: op.Y, Button: op.Button,
								CtrlKey: op.Ctrl, ShiftKey: op.Shift, AltKey: op.Alt, MetaKey: op.Meta})
						}
						if err != nil {
							return pending.Reject(err)
						}
						return pending.Resolve(js.Undefined)
					})
					return pending.Value(), nil
				})
				if err != nil {
					return err
				}
				if err := rl.Define(rl.Global(), "__wptInput", input, 0); err != nil {
					return err
				}
			}
			f, err := rl.NewFunction("__report", 1, func(c *js.Call) (js.Value, error) {
				if ended {
					return js.Undefined, nil
				}
				ended = true
				close(reported)
				result, err = rl.ToString(c.Arg(0))
				return js.Undefined, err
			})
			if err != nil {
				return err
			}
			if err := rl.Define(rl.Global(), "__report", f, 0); err != nil {
				return err
			}
			get, err := rl.NewFunction("get", 1, func(c *js.Call) (js.Value, error) {
				s, err := rl.ToString(c.Arg(0))
				if err != nil {
					return js.Undefined, err
				}
				u, err := url.Parse(s)
				if err != nil {
					return js.Null, nil
				}
				b, _, err := h.read(u)
				if err != nil {
					return js.Null, nil
				}
				return rl.NewString(js.USVString(string(b)))
			})
			if err != nil {
				return err
			}
			if apis := h.apis; apis {
				_, err := rl.Eval("console", consoleForTests)
				return err
			}
			install, err := rl.Eval("fetch", fetchForTests)
			if err != nil {
				return err
			}
			_, err = rl.Call(install, js.Undefined, get)
			return err
		}})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	run, end := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Loop.Run(run); close(done) }()
	s := web.Source{URL: address, Policies: header["content-security-policy"], Body: bytes.NewReader(body)}
	if t := header["content-type"]; len(t) > 0 {
		s.ContentType = t[0]
	}
	p.Load(s)
	// The harness does not give up by itself. It hears when a page waits for
	// nothing that can still come, or polls for something that does not. Slow
	// pages take a second or two here, but over ten on a busy CI machine.
	wait, stop := context.WithTimeout(ctx, budget)
	// Long workers can have quiet gaps between batches of asynchronous work.
	// Wait for the harness itself before treating an idle loop as completion.
	if waitReport {
		select {
		case <-reported:
		case <-wait.Done():
		}
	}
	p.Loop.WaitSettled(wait, 0, 5*time.Second)
	stop()
	// Wait as long as the server of an API test is still heard.
	for end := time.Now().Add(3 * time.Second); time.Since(time.Unix(0, h.touched.Load())) < 200*time.Millisecond && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
		wait, stop = context.WithTimeout(ctx, 10*time.Second)
		p.Loop.WaitSettled(wait, 0, 5*time.Second)
		stop()
	}
	told := make(chan struct{})
	p.Loop.Post(js.SourceUser, func() error {
		defer close(told)
		if !ended {
			p.Realm.Eval("timeout", "timeout()")
		}
		return nil
	})
	select {
	case <-told:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err == nil {
		wait, stop = context.WithTimeout(ctx, 5*time.Second)
		p.Loop.WaitSettled(wait, 0, 0)
		stop()
	}
	cancel()
	end()
	<-done
	p.RT.Close()
	p.WaitWorkers()

	if !ended && err == nil {
		err = errors.New("no results")
	}
	return result, err
}
