package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/archive"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

const archiveTestTimestamp = "20190403100405"

func archiveFixture(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var liveHits, lookups atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/wayback/available":
			lookups.Add(1)
			target := r.URL.Query().Get("url")
			if strings.HasSuffix(target, "/empty") || strings.HasSuffix(target, "/missing") {
				fmt.Fprint(w, "{}")
				return
			}
			snapshot := "http://" + r.Host + "/web/" + archiveTestTimestamp + "/" + target
			fmt.Fprintf(w, `{"archived_snapshots":{"closest":{"available":true,"url":%q,"timestamp":%q,"status":"200"}}}`, snapshot, archiveTestTimestamp)
		case strings.HasPrefix(r.URL.Path, "/web/"+archiveTestTimestamp+"id_/"):
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>Archived title</title><p>Archived paragraph from the old page.</p>")
		case r.URL.Path == "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
		default:
			liveHits.Add(1)
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/live":
				fmt.Fprint(w, "<p>Live paragraph.</p>")
			case "/empty":
				fmt.Fprint(w, "<title>Empty live page</title>")
			default:
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, "<p>Live page returned a 404.</p>")
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &liveHits, &lookups
}

func checkArchivedDump(t *testing.T, raw, target string) {
	t.Helper()
	var got dumpJSON
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.URL != target || got.ArchivedFrom != target || got.ArchiveTimestamp != archiveTestTimestamp ||
		!strings.Contains(got.FinalURL, archiveTestTimestamp+"id_/") || !strings.Contains(got.Text, "Archived paragraph") || got.HTTPStatus != 200 {
		t.Fatalf("unexpected archive dump: %s", raw)
	}
}

func TestArchiveDump(t *testing.T) {
	srv, liveHits, lookups := archiveFixture(t)
	chrome := dumpChrome(t)
	var stdout, stderr bytes.Buffer
	env := dumpIO{out: &stdout, errw: &stderr, archive: archive.Client{BaseURL: srv.URL, Version: "test"}, open: func() (*browser.Browser, error) {
		return browser.New(browser.Options{ExecPath: chrome, NoSandbox: os.Getuid() == 0})
	}}
	dump := func(path, archiveMode, format string) error {
		stdout.Reset()
		stderr.Reset()
		target := srv.URL + path
		return runDump(env, target, reader.Page, 80, dumpOpts{archiveMode: archiveMode, format: format}, format == "plain",
			10*time.Second, 100*time.Millisecond, "", newDumpAuth(target))
	}
	if err := dump("/gone", "off", "plain"); err != nil || lookups.Load() != 0 ||
		!strings.Contains(stdout.String(), "Live page returned") || strings.Contains(stdout.String(), "archived_from") {
		t.Fatalf("archive off: %v, %s", err, &stdout)
	}
	if err := dump("/live", "auto", "plain"); err != nil || lookups.Load() != 0 || !strings.Contains(stdout.String(), "Live paragraph") {
		t.Fatalf("available live page: %v, %s", err, &stdout)
	}
	if err := dump("/gone", "auto", "plain"); err != nil {
		t.Fatal(err)
	}
	checkArchivedDump(t, stdout.String(), srv.URL+"/gone")
	if err := dump("/missing", "auto", "plain"); err != nil || !strings.Contains(stderr.String(), "no archived copy") ||
		!strings.Contains(stdout.String(), "Live page returned") || strings.Contains(stdout.String(), "archived_from") {
		t.Fatalf("missing 404 snapshot: %v, %s, %s", err, &stdout, &stderr)
	}
	if err := dump("/empty", "auto", "plain"); exitCode(err) != 4 || err.Error() != "no content" ||
		!strings.Contains(stderr.String(), "no archived copy") || stdout.Len() != 0 {
		t.Fatalf("missing empty snapshot: %v, %s, %s", err, &stdout, &stderr)
	}
	t.Setenv("BOBO_EXPORT_DIR", t.TempDir())
	before := liveHits.Load()
	if err := dump("/gone", "always", "org"); err != nil {
		t.Fatal(err)
	}
	if liveHits.Load() != before {
		t.Fatal("archive always loaded the live URL")
	}
	for _, want := range []string{":ROAM_REFS: " + srv.URL + "/gone", "#+source: " + srv.URL + "/gone",
		"#+archived: " + srv.URL + "/web/" + archiveTestTimestamp + "id_/" + srv.URL + "/gone", "Archived paragraph from the old page."} {
		if !strings.Contains(stdout.String(), want+"\n") {
			t.Errorf("Org output missing %q:\n%s", want, &stdout)
		}
	}
}

func TestArchiveFlagThroughWarmDaemon(t *testing.T) {
	srv, liveHits, _ := archiveFixture(t)
	defer startDaemonWithArchive(t, archive.Client{BaseURL: srv.URL})()
	for _, mode := range []string{"auto", "always"} {
		out, _, err := dumpBoth(t, "-chrome", "/nonexistent/chrome", "-json", "-archive", mode, srv.URL+"/gone")
		if err != nil {
			t.Fatal(err)
		}
		checkArchivedDump(t, out, srv.URL+"/gone")
	}
	if got := liveHits.Load(); got != 1 {
		t.Fatalf("got %d live navigations, want one (auto only)", got)
	}
}

func TestArchiveFlagUsage(t *testing.T) {
	for _, args := range [][]string{{"-archive", "off"}, {"-dump", "-archive", "other", "example.org"}} {
		if err := runTest(args); exitCode(err) != 2 {
			t.Errorf("runTest(%v) = %v, want usage error", args, err)
		}
	}
}
