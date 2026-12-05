package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const pdfFixture = repoRoot + "/internal/pdf/testdata/sample.pdf"

func requirePoppler(t *testing.T) {
	t.Helper()
	for _, name := range []string{"pdfinfo", "pdftotext"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is unavailable", name)
		}
	}
	t.Setenv("BOBO_PDFTOTEXT", "")
}

func TestPDFDumpRemote(t *testing.T) {
	requirePoppler(t)
	data, err := os.ReadFile(pdfFixture)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "pdf_session", Value: "active"})
		http.Redirect(w, r, "/download", http.StatusFound)
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		if ck, err := r.Cookie("pdf_session"); err != nil || ck.Value != "active" {
			http.Error(w, "cookie missing", http.StatusForbidden)
			return
		}
		u, p, ok := r.BasicAuth()
		if !ok || u != dumpUser || p != dumpPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="pdf"`)
			http.Error(w, "login required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="book.pdf"`)
		w.Write(data)
	})
	mux.HandleFunc("/path.PDF", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(data)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	out, _, err := dumpBoth(t, "-config", "none", "-no-serve", "-json", "-pages", "2-3", "-wait-for", "main h2", srv.URL+"/start", srv.URL+"/path.PDF?query=yes")
	if err != nil {
		t.Fatalf("dump: %v\n%s", err, out)
	}
	rows := jsonLines(t, out)
	if len(rows) != 2 || rows[0]["final_url"] != srv.URL+"/download" {
		t.Fatalf("unexpected URLs: %s", out)
	}
	for _, row := range rows {
		body, _ := row["text"].(string)
		if row["doc_type"] != "pdf" || row["pages"] != float64(3) ||
			row["title"] != "Fixture <PDF>" || row["byline"] != "A & B" ||
			row["http_status"] != float64(200) || !strings.Contains(body, "Page 2") ||
			!strings.Contains(body, "Page 3") || strings.Contains(body, "Page 1") {
			t.Fatalf("unexpected PDF: %v", row)
		}
	}
}

func TestPDFDumpWarmOptions(t *testing.T) {
	requirePoppler(t)
	defer startDaemon(t)()
	config := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(config, []byte("[general]\npdf_layout = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-chrome", "/nonexistent/chrome", "-config", config, "-json", "-pages", "1"}
	for _, tc := range []struct {
		env  string
		flag []string
		want string
	}{
		{"", nil, "exam-\n"},
		{"false", nil, "An example"},
		{"false", []string{"-pdf-layout"}, "exam-\n"},
		{"true", []string{"-pdf-layout=false"}, "An example"},
	} {
		t.Setenv("BOBO_PDF_LAYOUT", tc.env)
		call := append(append(append([]string{}, args...), tc.flag...), pdfFixture)
		out, _, err := dumpBoth(t, call...)
		if err != nil {
			t.Fatal(err)
		}
		row := jsonLines(t, out)[0]
		body, _ := row["text"].(string)
		links, _ := row["links"].([]any)
		if !strings.Contains(body, tc.want) || strings.Contains(body, "Page 2") || len(links) != 1 {
			t.Fatalf("unexpected PDF dump for env %q and flag %v: %s", tc.env, tc.flag, out)
		}
	}
	t.Setenv("BOBO_PDFTOTEXT", filepath.Join(t.TempDir(), "missing"))
	_, _, err := dumpBoth(t, append(args, pdfFixture)...)
	if exitCode(err) != 3 || !strings.Contains(err.Error(), "PDF conversion requires Poppler") {
		t.Fatalf("expected missing Poppler via daemon, got %v", err)
	}
}

func TestPDFDumpPageRangeUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-config", "none", "-pages", "1", pdfFixture},
		{"-config", "none", "-dump", "-pages", "3-2", pdfFixture},
	} {
		if err := runTest(args); exitCode(err) != 2 {
			t.Fatalf("%v: expected exit 2, got %v", args, err)
		}
	}
	t.Run("HTML", func(t *testing.T) {
		_, _, err := dumpBoth(t, "-config", "none", "-no-serve", "-pages", "4", "data:text/html,<p>ordinary document</p>")
		if exitCode(err) != 2 {
			t.Fatalf("HTML: expected exit 2, got %v", err)
		}
	})
	t.Run("PDF", func(t *testing.T) {
		requirePoppler(t)
		_, _, err := runCapture(t, "-dump", "-chrome", "/missing/chrome", "-config", "none", "-no-serve", "-pages", "4", pdfFixture)
		if exitCode(err) != 2 {
			t.Fatalf("PDF: expected exit 2, got %v", err)
		}
	})
}

func TestPDFPagesRejectsSearchBeforeLoading(t *testing.T) {
	// A missing Chrome makes any load fail with exit 3.
	err := runTest([]string{"-config", "none", "-dump", "-no-serve", "-chrome", "/nonexistent/chrome", "-pages", "2", "some/rel/path/doc.pdf"})
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "-pages requires a PDF") {
		t.Fatalf("expected exit 2 before loading, got %v", err)
	}
}
