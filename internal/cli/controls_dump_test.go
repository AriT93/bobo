package cli

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

const formPage = `<html><head><title>Form</title></head><body>
<h1>Search the docs</h1>
<p>Use the form below. <a href="/about">About this site</a></p>
<form action="/result" method="get">
<label for="q">Search</label> <input id="q" name="q" value="old">
<label for="lang">Lang</label> <select id="lang" name="lang"><option value="en">English</option><option value="de">Deutsch</option></select>
<label><input type="checkbox" name="agree"> Agree</label>
<label for="pw">Secret</label> <input id="pw" type="password" name="pw">
<button type="submit">Go</button>
</form>
<button id="late" type="button" onclick="setTimeout(() => { const p = document.createElement('p'); p.id = 'done'; p.textContent = 'late content arrived'; document.body.appendChild(p) }, 300)">Later</button>
</body></html>`

// formServer serves a page with a form, a result page that echoes the
// query, and a plain page behind a link.
func formServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/form", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, formPage)
	})
	mux.HandleFunc("/result", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		var keys []string
		for k := range r.URL.Query() {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sb strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&sb, "<li>%s=%s</li>", html.EscapeString(k), html.EscapeString(r.URL.Query().Get(k)))
		}
		fmt.Fprintf(w, "<html><title>Result</title><body><h1>Result</h1><p>Results for your query are listed here.</p><ul>%s</ul></body></html>", sb.String())
	})
	mux.HandleFunc("/about", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><title>About</title><body><p>About page text that is long enough to read.</p></body></html>")
	})
	return httptest.NewServer(mux)
}

// noServe runs a dump in a private browser.
func noServe(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	return dumpBoth(t, append([]string{"-no-serve"}, args...)...)
}

func TestControlsListsNumberedLinksAndControls(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	out, _, err := noServe(t, "-controls", srv.URL+"/form")
	if err != nil {
		t.Fatal(err)
	}
	want := `[1] link "About this site" ` + srv.URL + `/about
[2] text "Search" value="old"
[3] select "Lang" value="en" options=en,de
[4] checkbox "Agree" unchecked
[5] password "Secret"
[6] submit "Go"
[7] button "Later"
`
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	// The numbers are those of page view.
	links, _, err := noServe(t, "-page", "-links-only", srv.URL+"/form")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(links, "\n6  Go\n") || !strings.HasPrefix(links, "1 "+srv.URL+"/about") {
		t.Errorf("page view numbers differ:\n%s", links)
	}
}

func TestControlsJSON(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	out, _, err := noServe(t, "-json", "-controls", srv.URL+"/form")
	if err != nil {
		t.Fatal(err)
	}
	row := jsonLines(t, out)[0]
	cs, ok := row["controls"].([]any)
	if !ok || len(cs) != 7 || row["mode"] != "page" {
		t.Fatalf("controls = %v, mode %v", row["controls"], row["mode"])
	}
	sel := cs[2].(map[string]any)
	if sel["type"] != "select" || sel["value"] != "en" || len(sel["options"].([]any)) != 2 {
		t.Errorf("select = %v", sel)
	}
	if pw := cs[4].(map[string]any); pw["type"] != "password" || pw["value"] != nil {
		t.Errorf("password = %v", pw)
	}
	plain, _, err := noServe(t, "-json", "-page", srv.URL+"/form")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, `"controls"`) {
		t.Errorf("controls without -controls: %s", plain)
	}
}

func TestDoFillsAndSubmitsForm(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	_, _, err := noServe(t, "-do", "fill 2=rust; lang; select 3=Deutsch; check 4; submit 2", srv.URL+"/form")
	if err == nil || exitCode(err) != 2 || !strings.Contains(err.Error(), `"lang"`) {
		t.Fatalf("bad action: %v", err)
	}
	out, _, err := noServe(t, "-json", "-do", `fill 2=rust\; go; select 3=de; check 4; uncheck 4; check 4; submit 2`, srv.URL+"/form")
	if err != nil {
		t.Fatal(err)
	}
	row := jsonLines(t, out)[0]
	text, _ := row["text"].(string)
	for _, want := range []string{"agree=on", "lang=de", "q=rust; go"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if !strings.Contains(row["final_url"].(string), "/result?") {
		t.Errorf("final_url = %v", row["final_url"])
	}
}

func TestDoClickLinkAndWait(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	out, _, err := noServe(t, "-do", "click 1", srv.URL+"/form")
	if err != nil || !strings.Contains(out, "About page text") {
		t.Fatalf("click link: %v %q", err, out)
	}
	out, _, err = noServe(t, "-page", "-do", "click 7; wait #done", srv.URL+"/form")
	if err != nil || !strings.Contains(out, "late content arrived") {
		t.Fatalf("click and wait: %v %q", err, out)
	}
	_, _, err = noServe(t, "-timeout", "2s", "-do", "wait #never", srv.URL+"/form")
	if exitCode(err) != 3 || !strings.Contains(err.Error(), `"wait #never"`) {
		t.Fatalf("wait timeout: %v", err)
	}
}

func TestDoRefusesPasswordsAndUnknownNumbers(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	cases := []struct{ do, want string }{
		{"fill 5=hunter2", "password"},
		{"fill 2=x; click 99", `"click 99"`},
		{"select 3=fr", `no option "fr"`},
		{"fill 6=x", "not a text field"},
		{"fill 1=x", "link"},
		{"wait p[", "invalid CSS"},
	}
	for _, c := range cases {
		_, _, err := noServe(t, "-do", c.do, srv.URL+"/form")
		if exitCode(err) != 2 || !strings.Contains(err.Error(), c.want) {
			t.Errorf("-do %q: %v, want exit 2 with %q", c.do, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") && !strings.Contains(c.do, "hunter2") {
			t.Errorf("leak: %v", err)
		}
	}
}

func TestControlsAndDoUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-controls", "http://x"},
		{"-do", "click 1", "http://x"},
		{"-dump", "-controls", "-links-only", "http://x"},
		{"-dump", "-controls", "-format", "md", "http://x"},
		{"-dump", "-do", "click 1", "-offline", "http://x"},
		{"-dump", "-do", "click 1", "http://x", "http://y"},
		{"-dump", "-do", " ; ", "http://x"},
		{"-dump", "-do", "click one", "http://x"},
		{"-dump", "-do", "press 1", "http://x"},
	} {
		_, _, err := runCapture(t, append([]string{"-config", "none"}, args...)...)
		if exitCode(err) != 2 {
			t.Errorf("%v: %v, want exit 2", args, err)
		}
	}
}

func TestParseActions(t *testing.T) {
	acts, err := parseActions(`fill 12=a\;b = c; select 3=de;check 4 ;uncheck 4; click 1; submit 2; wait main p; waitnav; waitnav 90s;`)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(acts)
	want := `[{fill 12=a;b = c fill 12 a;b = c 0} {select 3=de select 3 de 0} {check 4 check 4  0} {uncheck 4 uncheck 4  0} {click 1 click 1  0} {submit 2 submit 2  0} {wait main p wait 0 main p 0} {waitnav waitnav 0  0} {waitnav 90s waitnav 0  90000000000}]`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestWarmControlsMatchPrivate(t *testing.T) {
	srv := formServer()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()
	for _, c := range [][]string{
		{"-controls", srv.URL + "/form"},
		{"-json", "-controls", srv.URL + "/form"},
		{"-do", "fill 2=rust; select 3=de; submit 2", srv.URL + "/form"},
		{"-json", "-controls", "-do", "click 1", srv.URL + "/form"},
		{"-do", "fill 5=x", srv.URL + "/form"},
	} {
		// A missing Chrome makes a fallback to a private browser fail.
		// A busy machine can miss the default 100ms settle time in one run
		// and not the other, which changes the settled field.
		wOut, wErr, wE := dumpBoth(t, append([]string{"-settle", "2s", "-chrome", "/missing/chrome"}, c...)...)
		pOut, pErr, pE := dumpBoth(t, append([]string{"-settle", "2s", "-no-serve"}, c...)...)
		if norm(wOut) != norm(pOut) || norm(wErr) != norm(pErr) || exitCode(wE) != exitCode(pE) {
			t.Errorf("%v differs\nwarm: %q %q %v\nprivate: %q %q %v", c, wOut, wErr, wE, pOut, pErr, pE)
		}
	}
}
