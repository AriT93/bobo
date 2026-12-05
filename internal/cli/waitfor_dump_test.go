package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func waitForServer() *httptest.Server {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html><title>T</title><body>"+body+"</body></html>")
		}
	}
	mux.HandleFunc("/late", page(`<p>early text, long enough to count as content</p>
<script>setTimeout(()=>{const d=document.createElement("div");d.id="late";d.textContent="late arrival text";document.body.appendChild(d)},1500)</script>`))
	mux.HandleFunc("/plain", page(`<p>plain page with some body text</p>`))
	mux.HandleFunc("/busy", page(`<p>busy page with some body text</p>
<script>setInterval(()=>{const p=document.createElement("p");p.textContent="tick "+Math.random();document.body.appendChild(p)},40)</script>`))
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(404)
		io.WriteString(w, "<html><title>Gone</title><body><p>this page is not found but has text</p></body></html>")
	})
	return httptest.NewServer(mux)
}

// dumpArgs runs bobo with the given flags and returns stdout and the error.
func dumpArgs(t *testing.T, extra ...string) (string, error) {
	t.Helper()
	args := []string{"-dump", "-chrome", dumpChrome(t)}
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	if os.Getuid() == 0 {
		args = append(args, "-no-sandbox")
	}
	err := runTest(append(args, extra...))
	w.Close()
	return <-done, err
}

func TestDumpWaitForLateElement(t *testing.T) {
	srv := waitForServer()
	defer srv.Close()
	out, err := dumpArgs(t, "-settle", "100ms", "-wait-for", "#late", srv.URL+"/late")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "late arrival text") {
		t.Fatalf("late element missing from dump:\n%s", out)
	}
	// Without -wait-for the short settle window ends before the element exists.
	out, err = dumpArgs(t, "-settle", "100ms", srv.URL+"/late")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "late arrival text") {
		t.Fatalf("control run unexpectedly saw the late element:\n%s", out)
	}
}

func TestDumpWaitForMissingExits3NamingSelector(t *testing.T) {
	srv := waitForServer()
	defer srv.Close()
	_, err := dumpArgs(t, "-timeout", "2s", "-settle", "100ms", "-wait-for", "#never-there", srv.URL+"/plain")
	if err == nil || exitCode(err) != 3 || !strings.Contains(err.Error(), "#never-there") {
		t.Fatalf("err = %v (code %d), want exit 3 naming the selector", err, exitCode(err))
	}
}

func TestDumpWaitForInvalidSelectorExits2(t *testing.T) {
	srv := waitForServer()
	defer srv.Close()
	_, err := dumpArgs(t, "-settle", "100ms", "-wait-for", "div[", srv.URL+"/plain")
	if err == nil || exitCode(err) != 2 {
		t.Fatalf("err = %v (code %d), want exit 2", err, exitCode(err))
	}
}

func jsonDump(t *testing.T, extra ...string) dumpJSON {
	t.Helper()
	out, err := dumpArgs(t, append([]string{"-json"}, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.NewDecoder(bytes.NewReader([]byte(out))).Decode(&got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got
}

func TestDumpJSONStatusAndSettled(t *testing.T) {
	srv := waitForServer()
	defer srv.Close()
	got := jsonDump(t, "-settle", "3s", srv.URL+"/plain")
	if got.HTTPStatus != 200 || !got.Settled {
		t.Errorf("plain page: http_status=%d settled=%v, want 200 true", got.HTTPStatus, got.Settled)
	}
	got = jsonDump(t, "-settle", "3s", srv.URL+"/missing")
	if got.HTTPStatus != 404 {
		t.Errorf("404 route: http_status=%d, want 404", got.HTTPStatus)
	}
	got = jsonDump(t, "-settle", "700ms", srv.URL+"/busy")
	if got.Settled {
		t.Errorf("mutating page reported settled=true")
	}
	got = jsonDump(t, "-settle", "100ms", "-wait-for", "#late", srv.URL+"/late")
	if !got.Settled || got.HTTPStatus != 200 {
		t.Errorf("wait-for match: settled=%v status=%d", got.Settled, got.HTTPStatus)
	}
}
