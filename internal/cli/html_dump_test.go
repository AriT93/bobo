package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// scriptFixture serves a page whose content exists only after scripts run.
// The static text never reaches the DOM dump.
func scriptFixture() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><html><head><title>Scripted</title></head><body>
<div id="root">STATIC PLACEHOLDER</div>
<script>document.getElementById("root").innerHTML = '<article class="post"><h1>Made by script</h1><p class="lede">café text</p></article>';</script>
</body></html>`)
	})
	mux.HandleFunc("/blank", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><title>blank</title><script>var app = 1;</script></head><body><div id="app"></div></body></html>`)
	})
	return httptest.NewServer(mux)
}

func TestHTMLDumpHasScriptContent(t *testing.T) {
	srv := scriptFixture()
	defer srv.Close()
	out, errOut, err := dumpBoth(t, "-no-serve", "-format", "html", srv.URL+"/js")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, `<article class="post"><h1>Made by script</h1><p class="lede">café text</p></article>`) {
		t.Errorf("script output missing:\n%s", out)
	}
	if strings.Contains(out, "STATIC PLACEHOLDER") || strings.Contains(out, "data-bobo-link-label") {
		t.Errorf("dump is not the post-script DOM:\n%s", out)
	}
	if !strings.HasPrefix(out, "<html>") || !strings.HasSuffix(out, "</html>\n") {
		t.Errorf("not a whole document:\n%s", out)
	}
}

func TestHTMLDumpSelect(t *testing.T) {
	srv := scriptFixture()
	defer srv.Close()
	out, _, err := dumpBoth(t, "-no-serve", "-format", "html", "-select", "h1, .lede", srv.URL+"/js")
	if err != nil {
		t.Fatal(err)
	}
	if want := "<h1>Made by script</h1>\n<p class=\"lede\">café text</p>\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	_, _, err = dumpBoth(t, "-no-serve", "-format", "html", "-select", "h9", srv.URL+"/js")
	if exitCode(err) != 4 {
		t.Errorf("no match: exit %d (%v), want 4", exitCode(err), err)
	}
}

// A page with no visible text has no plain dump, but its source is what
// someone needs to write a selector.
func TestHTMLDumpOfEmptyPage(t *testing.T) {
	srv := scriptFixture()
	defer srv.Close()
	if _, _, err := dumpBoth(t, "-no-serve", srv.URL+"/blank"); exitCode(err) != 4 {
		t.Fatalf("plain dump: exit %d, want 4", exitCode(err))
	}
	out, _, err := dumpBoth(t, "-no-serve", "-format", "html", srv.URL+"/blank")
	if err != nil || !strings.Contains(out, `<div id="app"></div>`) {
		t.Fatalf("html dump: %v\n%s", err, out)
	}
}

func TestHTMLDumpBatchAndDaemon(t *testing.T) {
	srv := scriptFixture()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()
	cases := [][]string{
		{"-format", "html", srv.URL + "/js"},
		{"-format", "html", srv.URL + "/js", srv.URL + "/blank"},
		{"-format", "html", "-select", "p", srv.URL + "/js"},
		{"-format", "html", "-select", "h9", srv.URL + "/js"},
		{"-format", "html", "-max-chars", "40", "-offset", "10", srv.URL + "/js"},
	}
	for _, c := range cases {
		wOut, wErr, wE := dumpBoth(t, c...)
		pOut, pErr, pE := dumpBoth(t, append([]string{"-no-serve"}, c...)...)
		if norm(wOut) != norm(pOut) || norm(wErr) != norm(pErr) || exitCode(wE) != exitCode(pE) {
			t.Errorf("%v differs\nwarm: %q %q %v\nprivate: %q %q %v", c, wOut, wErr, wE, pOut, pErr, pE)
		}
	}
	out, _, err := dumpBoth(t, "-format", "html", srv.URL+"/js", srv.URL+"/blank")
	if err != nil {
		t.Fatal(err)
	}
	first, second := "=== "+srv.URL+"/js ===\n<html>", "</html>\n\n=== "+srv.URL+"/blank ===\n<html>"
	if !strings.HasPrefix(out, first) || !strings.Contains(out, second) || !strings.Contains(out, "Made by script") {
		t.Errorf("batch separators:\n%s", out)
	}
}

func TestHTMLFormatFlagErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-dump", "-format", "html", "-json", "http://x"},
		{"-dump", "-format", "html", "-links", "http://x"},
		{"-dump", "-format", "html", "-links-only", "http://x"},
		{"-format", "html", "http://x"},
	} {
		if err := runTest(args); exitCode(err) != 2 {
			t.Errorf("%v: exit %d (%v), want 2", args, exitCode(err), err)
		}
	}
}
