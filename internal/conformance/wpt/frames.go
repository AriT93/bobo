package wpt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AriT93/bobo/engine/broker"
	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/web"
	"github.com/AriT93/bobo/internal/conformance"
)

var frameDirs = []string{
	"html/browsers/windows", "html/browsers/origin", "html/browsers/sandboxing",
	"html/semantics/embedded-content/the-iframe-element", "webmessaging", "IndexedDB", "dom",
	"html/semantics/forms", "FileAPI", "custom-elements",
}

var frameUse = regexp.MustCompile(`(?i)iframe|cross.realm|window\.open|contentWindow|contentDocument|<frame\b`)

// These groups wait for popup activation, top-level navigation, a driver,
// or large sets of layout and range cases. Keep the shorter frame tests.
var slowFrames = []string{
	"/origin-keyed-agent-clusters/", "/browsing-context-names/", "/auxiliary-browsing-contexts/opener",
	"/noreferrer-", "/targeting-cross-origin-", "/name-attribute.window", "/frameElement-siblings",
	"/origin/api/", "/cross-origin-objects-on-new-window", "/document_domain_access_details",
	"/sandbox-disallow-scripts-via-unsandboxed-popup", "/sandbox-document-open-mutation", "/sandbox-javascript-window-open",
	"iframe-loading-lazy", "iframe_sandbox_allow_top_navigation", "iframe_sandbox_popups_", "iframe_sandbox_navigate_ancestor",
	"iframe_sandbox_block_modals", "iframe_navigate_ancestor", "content_document_changes_only_after_load_matures",
	"sandbox-inherit-to-blank-document-unsandboxed", "sandbox_002.", "sandbox_005.", "src-repeated-in-ancestor",
	"/broadcastchannel/ordering.", "/broadcastchannel/opaque-origin", "/broadcastchannel/origin.", "/multi-globals/messageport-current",
	"postMessage_CryptoKey_insecure", "postMessage_MessagePorts_xorigin", "/with-ports/018.html", "/without-ports/018.html",
	"/idb-partitioned-", "/database-names-by-origin",
	"/observable/", "/moveBefore/", "EventListener-incumbent-global-", "Document-characterSet-normalization",
	"MutationObserver-cross-realm-callback-report-exception", "node-realm-preserved-across-gc",
}

// Only HTTP and static resources. Leave out the long layout and agent cluster
// runs, and tests that require a driver to supply user actions.
func frameFiles(dir, suite string, f conformance.Filter) ([]string, error) {
	files, err := pageFiles(dir, suite, f)
	if err != nil {
		return nil, err
	}
	var selected []string
	for _, file := range files {
		if strings.Contains(file, ".https.") || strings.Contains(file, ".h2.") ||
			(suite != "dom" && slices.ContainsFunc(slowFrames, func(part string) bool { return strings.Contains(file, part) })) ||
			strings.Contains(file, "-crash.") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			return nil, err
		}
		// The dispatcher and iframe_harness.js use Python endpoints for their stash.
		text := string(src)
		if strings.Contains(text, ".py") || strings.Contains(text, "/common/dispatcher/") || strings.Contains(text, "iframe_harness.js") ||
			strings.Contains(text, "testdriver") || strings.Contains(text, ".HTTPS_NOTSAMESITE_ORIGIN") {
			continue
		}
		if suite == "dom" && !domFileUsesFrames(file, src) {
			continue
		}
		if suite == "html/semantics/forms" && !formsFileUsesFrames(file, src) {
			continue
		}
		if suite == "FileAPI" && !fileAPIFileUsesFrames(file, src) {
			continue
		}
		if suite == "custom-elements" && !customElementsFileUsesFrames(src) {
			continue
		}
		if (suite == "IndexedDB" || suite == "webmessaging") && !frameUse.Match(src) {
			continue
		}
		selected = append(selected, file)
	}
	return selected, nil
}

func fileAPIFileUsesFrames(file string, src []byte) bool {
	return strings.HasPrefix(file, "FileAPI/file/send-file-form") && strings.HasSuffix(file, ".html") &&
		strings.Contains(string(src), "formPostFileUploadTest(")
}

// formsFileUsesFrames selects form submission tests that navigate an iframe or
// use the targetted-form helper. The page runner cannot observe that response.
func formsFileUsesFrames(file string, src []byte) bool {
	if !strings.HasPrefix(file, "html/semantics/forms/form-submission-0/") {
		return false
	}
	text := strings.ToLower(string(src))
	return strings.Contains(text, "targetted-form.js") || strings.Contains(text, "<iframe") ||
		slices.Contains(meta(src, "script"), "enctypes-helper.js") && strings.Contains(text, "formsubmissiontemplate(")
}

// domFileUsesFrames is the shared ownership rule for DOM page and broker
// suites. Files with frame, cross-realm, or popup behavior run only in frames.
func domFileUsesFrames(file string, src []byte) bool {
	if !strings.HasPrefix(file, "dom/") || !frameUse.Match(src) ||
		strings.Contains(file, ".https.") || strings.Contains(file, ".h2.") || strings.Contains(file, "-crash.") {
		return false
	}
	text := string(src)
	return !strings.Contains(text, ".py") && !strings.Contains(text, "/common/dispatcher/") &&
		!strings.Contains(text, "iframe_harness.js") && !strings.Contains(text, "testdriver") &&
		!strings.Contains(text, ".HTTPS_NOTSAMESITE_ORIGIN")
}

// Frames serves one checkout on two loopback ports, with a fresh broker per test.
func Frames(o conformance.Options) ([]conformance.Report, error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dir, err := conformance.WPTFrames.Fetch(o.Cache)
	if err != nil {
		return nil, err
	}
	reports, err := runFrames(ctx, dir, o)
	if err != nil || len(o.Filter.Paths) > 0 && !slices.ContainsFunc(o.Filter.Paths, func(p string) bool {
		return strings.Contains("fetch/api", p) || strings.Contains(p, "fetch/api")
	}) {
		return reports, err
	}
	apiDir, err := conformance.WPTAPIs.Fetch(o.Cache)
	if err != nil {
		return nil, err
	}
	fetchReports, err := runFetchFrames(ctx, apiDir, o)
	return append(reports, fetchReports...), err
}

func runFetchFrames(ctx context.Context, dir string, o conformance.Options) ([]conformance.Report, error) {
	h := &pageHost{dir: dir, reporter: frameReporter, apis: true}
	return h.serveFrames(func() ([]conformance.Report, error) {
		files, err := pageFiles(dir, "fetch/api", o.Filter)
		if err != nil {
			return nil, err
		}
		selected := files[:0]
		for _, file := range files {
			if !fetchBrokerFile(file) {
				continue
			}
			selected = append(selected, file)
		}
		results := make([][]conformance.Case, len(selected))
		room := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for i, file := range selected {
			room <- struct{}{}
			wg.Go(func() {
				defer func() { <-room }()
				results[i] = h.frameFile(ctx, file)
			})
		}
		wg.Wait()
		return []conformance.Report{{Suite: "wpt-fetch-api/engine-broker", Commit: conformance.WPTAPIs.Commit, Cases: slices.Concat(results...)}}, nil
	})
}

func runFrames(ctx context.Context, dir string, o conformance.Options) ([]conformance.Report, error) {
	h := &pageHost{dir: dir, reporter: frameReporter}
	return h.serveFrames(func() ([]conformance.Report, error) {
		return h.frameReports(ctx, o)
	})
}

func (h *pageHost) serveFrames(run func() ([]conformance.Report, error)) ([]conformance.Report, error) {
	for i := range h.ports {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		h.ports[i] = fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
		srv := &http.Server{Handler: http.HandlerFunc(h.serveFrame), ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
		defer srv.Close()
		go srv.Serve(l)
	}
	h.origin = "http://web-platform.test:" + h.ports[0]
	return run()
}

func (h *pageHost) frameReports(ctx context.Context, o conformance.Options) ([]conformance.Report, error) {
	dir := h.dir
	workers := o.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	room := make(chan struct{}, min(4, workers))
	var reports []conformance.Report
	for _, suite := range frameDirs {
		files, err := frameFiles(dir, suite, o.Filter)
		if err != nil {
			return nil, err
		}
		results := make([][]conformance.Case, len(files))
		var wg sync.WaitGroup
		for i, file := range files {
			if ctx.Err() != nil {
				break
			}
			room <- struct{}{}
			wg.Go(func() {
				defer func() { <-room }()
				results[i] = h.frameFile(ctx, file)
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reports = append(reports, conformance.Report{Suite: "wpt-" + strings.ReplaceAll(suite, "/", "-") + "/engine-broker", Commit: conformance.WPTFrames.Commit, Cases: slices.Concat(results...)})
	}
	return reports, nil
}

func frameHost(host string) bool {
	switch host {
	case "web-platform.test", "www.web-platform.test", "www1.web-platform.test", "www2.web-platform.test", "not-web-platform.test":
		return true
	}
	return false
}

func (h *pageHost) client() *fetch.Client {
	return fetch.New(fetch.Config{Private: true, MaxBody: 8 << 20,

		Proxy: func(r *http.Request) (*url.URL, error) {
			if r.URL.Scheme != "http" || !frameHost(r.URL.Hostname()) || !slices.Contains(h.ports[:], r.URL.Port()) {
				return nil, fetch.ErrBlocked
			}
			return nil, nil
		},
		LookupIP: func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if !frameHost(host) {
				return nil, fetch.ErrBlocked
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	})
}

func (h *pageHost) serveFrame(w http.ResponseWriter, r *http.Request) {
	r.URL.Host = r.Host
	if !frameHost(r.URL.Hostname()) || strings.Contains(r.URL.Path, "/.git") || strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.Path, "\\") {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/FileAPI/file/resources/echo-content-escaped.py" && r.Method == http.MethodPost {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "could not read form submission", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(escapeFormBody(body))
		return
	}
	r.URL.Scheme = "http"
	if h.apis && strings.HasSuffix(r.URL.Path, ".py") {
		body, _ := io.ReadAll(r.Body)
		request := web.Request{URL: r.URL.String(), Method: r.Method, Body: body}
		for name, values := range r.Header {
			for _, value := range values {
				request.Header = append(request.Header, [2]string{name, value})
			}
		}
		answer, err := h.serve(r.URL, request, r.Header.Get("Origin"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		status := applyPipe(r.URL, answer.header, answer.status)
		for name, values := range answer.header {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		w.WriteHeader(status)
		answer.write(w, r)
		return
	}
	body, headers, err := h.read(r.URL)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if h.instrument != nil {
		body = h.instrument(r.URL.Path, body)
	}
	status := applyPipe(r.URL, headers, http.StatusOK)
	for name, values := range headers {
		for _, v := range values {
			w.Header().Add(name, v)
		}
	}
	if status < 200 || status > 599 {
		http.Error(w, "invalid status", 400)
		return
	}
	w.WriteHeader(status)
	w.Write(body)
}

func escapeFormBody(body []byte) []byte {
	var escaped bytes.Buffer
	for _, b := range body {
		switch {
		case b == '\\':
			escaped.WriteString(`\\`)
		case b < 0x20 || b >= 0x7f:
			fmt.Fprintf(&escaped, `\x%02x`, b)
		default:
			escaped.WriteByte(b)
		}
	}
	return bytes.ReplaceAll(escaped.Bytes(), []byte(`\x0d\x0a`), []byte("\r\n"))
}

// Use the ordinary console, in pieces shorter than its message limit.
const frameReporter = `if (window === top && !window.opener) {
 const __report = text => {
  for (let i = 0; i < text.length; i += 1000)
   console.log("WPT:" + text.slice(i, i + 1000));
  console.log("WPT:end");
 };
` + report + `
}`

func (h *pageHost) frameFile(parent context.Context, file string) []conformance.Case {
	text, log, err := h.frameResult(parent, file, frameLimit(h.dir, file))
	return reportCases(file, text, err, log)
}

func frameLimit(dir, file string) time.Duration {
	src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if err == nil && slices.Contains(meta(src, "timeout"), "long") {
		return 4 * time.Minute
	}
	return 30 * time.Second
}

func (h *pageHost) frameResult(parent context.Context, file string, limit time.Duration) (string, []string, error) {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	messages := make(chan string, 128)
	popups := make(chan *broker.Popup, 8)
	b, err := broker.New(broker.Config{
		Client: h.client(),
		Limits: broker.Limits{Pages: 8, Processes: 8, AllProcesses: 8, Memory: 256 << 20,
			Limits: content.Limits{JSMemory: 64 << 20, WasmMemory: 64 << 20}},
		OnPopup: func(_ *broker.Page, p *broker.Popup) {
			select {
			case popups <- p:
			default:
			}
		},
		OnClosing: func(p *broker.Page) { go p.Close() },
		OnConsole: func(_ *broker.Page, m ipc.ConsoleMessage) {
			select {
			case messages <- m.Text:
			default:
			}
		},
	})
	if err != nil {
		return "", nil, err
	}
	defer b.Close()
	address := h.origin + "/" + strings.TrimSuffix(file, ".js")
	if strings.HasSuffix(file, ".js") {
		address += ".html"
	}
	p, err := b.Open(ctx, address)
	if err != nil {
		return "", nil, err
	}
	var result strings.Builder
	var log []string
	for {
		select {
		case <-ctx.Done():
			return "", log, ctx.Err()
		case <-p.Done():
			err := p.Err()
			if err == nil {
				err = errors.New("page closed")
			}
			return "", log, err
		case popup := <-popups:
			if _, err := b.Adopt(ctx, popup); err != nil {
				log = append(log, err.Error())
			}
		case m := <-messages:
			if m == "WPT:end" {
				return result.String(), log, nil
			}
			if piece, ok := strings.CutPrefix(m, "WPT:"); ok {
				if result.Len() > 1<<20 {
					return "", log, errors.New("report too large")
				}
				result.WriteString(piece)
			} else if len(log) < 4 {
				log = append(log, m)
			}
		}
	}
}

// write sends the body, in parts if the handler of the test does, so that a
// test sees them arrive one by one.
func (a *answer) write(w http.ResponseWriter, r *http.Request) {
	if a.parts == 0 {
		_, _ = w.Write(a.body)
		return
	}
	size := len(a.body) / a.parts
	for part := range slices.Chunk(a.body, size) {
		if _, err := w.Write(part); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-time.After(a.gap):
		case <-r.Context().Done():
			return
		}
	}
}
