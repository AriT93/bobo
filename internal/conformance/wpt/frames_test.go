package wpt

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/internal/conformance"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "content" {
		os.Exit(content.Main("", os.Args[2:]))
	}
	os.Exit(m.Run())
}

func TestFrames(t *testing.T) {
	dir := t.TempDir()
	for _, suite := range frameDirs {
		if err := os.MkdirAll(filepath.Join(dir, suite), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, src string) {
		t.Helper()
		p := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("resources/testharness.js", `
 function setup(){}
 function add_completion_callback(f){window.finish=f}
 `)
	write("webmessaging/child.sub.html", `<script>parent.postMessage(location.origin,"*")</script>`)
	write("webmessaging/child.sub.html.headers", "Content-Type: text/html")
	write("webmessaging/page.sub.html", `<script src=/resources/testharness.js></script>
 <script src=/resources/testharnessreport.js></script>
 <script>
 onmessage=e=> {
  const pass=e.data==="http://www1.web-platform.test:{{ports[http][1]}}" && e.origin===e.data &&
   document.querySelector("iframe").contentDocument===null;
  finish([{name:"remote",status:pass?0:1,PASS:0}],{status:0})
 }
 </script><iframe src="http://{{domains[www1]}}:{{ports[http][1]}}/webmessaging/child.sub.html"></iframe>`)
	write("webmessaging/skip.window.js", `// iframe needs /common/handler.py`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reports, err := runFrames(ctx, dir, conformance.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reports {
		if r.Suite == "wpt-webmessaging/engine-broker" {
			if len(r.Cases) != 2 || r.Passed() != 2 {
				t.Fatal(r.Cases)
			}
			return
		}
	}
	t.Fatal("missing webmessaging report")
}

func TestFetchAPIFileRunsInOneSuite(t *testing.T) {
	files := []string{
		"fetch/api/basic.any.js",
		"fetch/api/cors/preflight.https.any.js",
		"fetch/api/request.h2.window.js",
		"fetch/api/response.html",
	}
	for _, file := range files {
		page, broker := fetchPageFile(file), fetchBrokerFile(file)
		if page == broker {
			t.Errorf("%s selected by page=%t broker=%t; want exactly one suite", file, page, broker)
		}
	}
	if !fetchPageFile(files[1]) || !fetchPageFile(files[2]) || fetchBrokerFile(files[1]) || fetchBrokerFile(files[2]) {
		t.Fatal("HTTPS and HTTP/2 cases must stay in the page suite")
	}
	if !fetchBrokerFile(files[0]) || !fetchBrokerFile(files[3]) || fetchPageFile(files[0]) || fetchPageFile(files[3]) {
		t.Fatal("HTTP window cases must run with the broker")
	}
}

func TestFrameLimitHonorsLongWPTTimeout(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "fetch", "api", "keepalive.any.js")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("// META: timeout=long\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := frameLimit(dir, "fetch/api/keepalive.any.js"); got != 4*time.Minute {
		t.Fatalf("long WPT timeout = %s", got)
	}
	if got := frameLimit(dir, "fetch/api/ordinary.any.js"); got != 30*time.Second {
		t.Fatalf("default WPT timeout = %s", got)
	}
}
