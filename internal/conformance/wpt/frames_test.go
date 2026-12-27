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
