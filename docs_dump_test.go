package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/browser"
)

func TestDumpJSONMarkdownFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	os.WriteFile(path, []byte("---\ntitle: Read Me\n---\n# Install\n\nRun [the script](install.md). Mentions a captcha, not a bot check.\n"), 0o644)
	// No Chromium: a local Markdown dump must not open a browser.
	opened := false
	env := dumpIO{out: new(strings.Builder), errw: new(strings.Builder), open: func() (*browser.Browser, error) {
		opened = true
		return nil, os.ErrNotExist
	}}
	out := env.out.(*strings.Builder)
	target := "file://" + filepath.ToSlash(path)
	if err := runDump(env, target, 0, 80, dumpOpts{}, true, 0, 0, "", newDumpAuth(target)); err != nil {
		t.Fatal(err)
	}
	if opened {
		t.Error("browser opened for a local Markdown file")
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got["doc_type"] != "markdown" || got["title"] != "Read Me" || got["mode"] != "reader" || !strings.Contains(got["text"].(string), "# Install") {
		t.Fatalf("json = %v", got)
	}
	links := got["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["url"] != "file://"+filepath.ToSlash(filepath.Join(dir, "install.md")) {
		t.Fatalf("links = %v", links)
	}
}

func TestDumpJSONHTMLOmitsDocType(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	out, err := dumpArgs(t, "-json", "-settle", "100ms", "-no-serve", srv.URL+"/one")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "doc_type") {
		t.Fatalf("HTML dump has doc_type: %s", out)
	}
}

func TestDumpOrgFileSourceWithPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.org")
	os.WriteFile(path, []byte("#+title: N\n* Head\n:PROPERTIES:\n:ID: x\n:END:\n"), 0o644)
	out, _, err := runCapture(t, "-dump", "-chrome", "/missing/chrome", "-json", "-no-serve", "-page", path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	json.Unmarshal([]byte(out), &got)
	if got["doc_type"] != "org" || got["mode"] != "page" || !strings.Contains(got["text"].(string), ":PROPERTIES:") {
		t.Fatalf("json = %v", got)
	}
}

func TestDumpFormatMdReturnsMarkdownSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.md")
	src := "---\ntitle: X\n---\n# Head\n\n* item [link](y.md)\n"
	os.WriteFile(path, []byte(src), 0o644)
	out, _, err := runCapture(t, "-dump", "-chrome", "/missing/chrome", "-format", "md", "-no-serve", path)
	if err != nil {
		t.Fatal(err)
	}
	if out != src {
		t.Fatalf("got %q, want the source", out)
	}
	out, _, err = runCapture(t, "-dump", "-chrome", "/missing/chrome", "-json", "-no-serve", path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	json.Unmarshal([]byte(out), &got)
	if got["markdown"] != src || got["doc_type"] != "markdown" {
		t.Fatalf("json = %v", got)
	}
}
