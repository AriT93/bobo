package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/browser"
)

func batchServer() *httptest.Server {
	mux := http.NewServeMux()
	for _, n := range []string{"one", "two", "three"} {
		mux.HandleFunc("/"+n, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html><title>Page "+n+"</title><body><p>body text of page "+n+" long enough to count</p></body></html>")
		})
	}
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><title>x</title><body></body></html>")
	})
	return httptest.NewServer(mux)
}

// deadURL returns a URL whose port refuses connections.
func deadURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return "http://" + addr + "/"
}

func jsonLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON %q: %v", l, err)
		}
		rows = append(rows, m)
	}
	return rows
}

func TestBatchThreeURLsInOrder(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	out, err := dumpArgs(t, "-json", "-settle", "100ms", srv.URL+"/three", srv.URL+"/one", srv.URL+"/two")
	if err != nil {
		t.Fatal(err)
	}
	rows := jsonLines(t, out)
	if len(rows) != 3 {
		t.Fatalf("got %d lines:\n%s", len(rows), out)
	}
	for i, n := range []string{"three", "one", "two"} {
		if rows[i]["url"] != srv.URL+"/"+n || rows[i]["title"] != "Page "+n {
			t.Fatalf("line %d = %v, want page %s", i, rows[i], n)
		}
	}
}

func TestBatchBadURLContinuesAndExits3(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	dead := deadURL(t)
	out, err := dumpArgs(t, "-json", "-settle", "100ms", "-timeout", "10s", srv.URL+"/one", dead, srv.URL+"/two")
	if exitCode(err) != 3 {
		t.Fatalf("err = %v, want exit 3", err)
	}
	rows := jsonLines(t, out)
	if len(rows) != 3 || rows[0]["title"] != "Page one" || rows[2]["title"] != "Page two" {
		t.Fatalf("lines:\n%s", out)
	}
	if rows[1]["url"] != dead || rows[1]["error"] == nil || rows[1]["error"] == "" {
		t.Fatalf("error line = %v", rows[1])
	}
}

func TestBatchEmptyPageExits4(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	out, err := dumpArgs(t, "-json", "-settle", "100ms", srv.URL+"/empty", srv.URL+"/one")
	if exitCode(err) != 4 {
		t.Fatalf("err = %v, want exit 4", err)
	}
	rows := jsonLines(t, out)
	if len(rows) != 2 || rows[0]["error"] != "no content" || rows[1]["title"] != "Page one" {
		t.Fatalf("lines:\n%s", out)
	}
}

func TestBatchPlainHeaders(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	out, err := dumpArgs(t, "-settle", "100ms", srv.URL+"/one", srv.URL+"/two")
	if err != nil {
		t.Fatal(err)
	}
	h1, h2 := "=== "+srv.URL+"/one ===\n", "\n=== "+srv.URL+"/two ===\n"
	i, j := strings.Index(out, h1), strings.Index(out, h2)
	if i != 0 || j < 0 || !strings.Contains(out[i:j], "page one") || !strings.Contains(out[j:], "page two") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestBatchUrlsFromFileWithSelect(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	f := filepath.Join(t.TempDir(), "urls.txt")
	os.WriteFile(f, []byte("\n"+srv.URL+"/one\n\n  "+srv.URL+"/two  \n"), 0o600)
	out, err := dumpArgs(t, "-json", "-select", "p", "-settle", "100ms", "-urls-from", f)
	if err != nil {
		t.Fatal(err)
	}
	rows := jsonLines(t, out)
	if len(rows) != 2 || rows[0]["mode"] != "page" || !strings.Contains(rows[1]["text"].(string), "page two") {
		t.Fatalf("lines:\n%s", out)
	}
}

func TestBatchAuthNeverCrossesOrigins(t *testing.T) {
	a := authPage()
	defer a.Close()
	var leaked atomic.Int32
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Add(1)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="b"`)
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	defer b.Close()
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, b.URL, http.StatusFound)
	}))
	defer c.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	out, err := dumpArgs(t, "-json", "-settle", "100ms", a.URL, c.URL)
	if exitCode(err) != 3 {
		t.Fatalf("err = %v, want exit 3", err)
	}
	rows := jsonLines(t, out)
	if len(rows) != 2 || !strings.Contains(rows[0]["text"].(string), "secret paragraph") || rows[1]["error"] == nil {
		t.Fatalf("lines:\n%s", out)
	}
	if leaked.Load() != 0 {
		t.Fatalf("credentials for origin A reached origin B %d times", leaked.Load())
	}
	if strings.Contains(out, dumpPass) {
		t.Fatal("password in output")
	}
}

func TestDumpAuthBeginSwitchesOrigin(t *testing.T) {
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	d := newDumpAuth("https://a.test/x")
	d.begin("https://a.test/x")
	if r := d.handle(context.Background(), browser.AuthChallenge{Origin: "https://a.test"}); r.Cancel || r.Password != dumpPass {
		t.Fatalf("origin A: %+v", r)
	}
	d.begin("https://b.test/y")
	if d.err() != nil {
		t.Fatal("begin kept the old failure")
	}
	if r := d.handle(context.Background(), browser.AuthChallenge{Origin: "https://b.test"}); !r.Cancel || r.Password != "" {
		t.Fatalf("B's challenge answered without separate approval: %+v", r)
	}
	if exitCode(d.err()) != 3 {
		t.Fatalf("err = %v", d.err())
	}
}

func TestBatchOrgWithSeveralURLsIsUsageError(t *testing.T) {
	err := runTest([]string{"-dump", "-format", "org", "https://example.com/a", "https://example.com/b"})
	if exitCode(err) != 2 {
		t.Fatalf("err = %v, want exit 2", err)
	}
	f := filepath.Join(t.TempDir(), "u")
	os.WriteFile(f, []byte("https://example.com/a\nhttps://example.com/b\n"), 0o600)
	if err := runTest([]string{"-dump", "-format", "org", "-urls-from", f}); exitCode(err) != 2 {
		t.Fatalf("urls-from: err = %v, want exit 2", err)
	}
}

func TestUrlsFromUsage(t *testing.T) {
	if err := runTest([]string{"-urls-from", "x"}); exitCode(err) != 2 {
		t.Fatalf("without -dump: %v", err)
	}
	if err := runTest([]string{"-dump", "-urls-from", "x", "https://example.com"}); exitCode(err) != 2 {
		t.Fatalf("with args: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "e")
	os.WriteFile(empty, []byte("\n \n"), 0o600)
	if err := runTest([]string{"-dump", "-urls-from", empty}); exitCode(err) != 2 {
		t.Fatalf("empty list: %v", err)
	}
}

func TestDumpTargets(t *testing.T) {
	got, err := dumpTargets(nil, "-", strings.NewReader("https://a.test/1\n\n https://b.test/2 \n"))
	if err != nil || len(got) != 2 || got[1] != "https://b.test/2" {
		t.Fatalf("stdin: %v %v", got, err)
	}
	// Several words that are not URLs stay one search, as before.
	if got, _ := dumpTargets([]string{"go", "tutorials"}, "", nil); got != nil {
		t.Fatalf("search words became a batch: %v", got)
	}
	if got, _ := dumpTargets([]string{"https://a.test"}, "", nil); got != nil {
		t.Fatalf("single URL became a batch: %v", got)
	}
	got, _ = dumpTargets([]string{"https://a.test/1", "b.test/2"}, "", nil)
	if len(got) != 2 || got[1] != "https://b.test/2" {
		t.Fatalf("two URLs: %v", got)
	}
}
