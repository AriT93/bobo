package cli

import (
	"archive/zip"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/browser"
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
	if got["doc_type"] != "markdown" || got["title"] != "Read Me" || got["mode"] != "reader" || !strings.Contains(got["text"].(string), "Install\n──") {
		t.Fatalf("json = %v", got)
	}
	links := got["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["url"] != "file://"+filepath.ToSlash(filepath.Join(dir, "install.md")) {
		t.Fatalf("links = %v", links)
	}
}

func TestDumpLocalGitURLsThroughNormalize(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Test Author")
	run("config", "user.email", "test@example.org")
	run("config", "commit.gpgsign", "false")
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("first line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "file.txt")
	run("commit", "-m", "first commit")
	if err := os.WriteFile(path, []byte("first line\nsecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "file.txt")
	run("commit", "-m", "second commit")
	if err := os.WriteFile(path, []byte("first line\nworking change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ url, want string }{{"git:HEAD", "second line"}, {"git:HEAD~1..HEAD", "second commit"}, {"git:log/file.txt", "first commit"}, {"git:diff", "working change"}} {
		t.Run(tc.url, func(t *testing.T) {
			out, _, err := runCapture(t, "-dump", "-json", "-no-serve", "-chrome", "/missing/chrome", tc.url)
			if err != nil {
				t.Fatalf("dump %s: %v", tc.url, err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("invalid JSON: %v: %s", err, out)
			}
			if got["doc_type"] != "diff" && got["doc_type"] != "markdown" {
				t.Fatalf("unexpected document type %v for %s", got["doc_type"], tc.url)
			}
			if !strings.Contains(got["text"].(string), tc.want) {
				t.Fatalf("%s dump missing %q:\n%s", tc.url, tc.want, got["text"])
			}
		})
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
	src := "---\ntitle: X\n---\n# Head\n\n* item [link](y.md)"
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

func TestEPUBDump(t *testing.T) {
	t.Setenv("BOBO_EXPORT_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "book.epub")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, data := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf":               `<package><metadata><title>Waves</title><language>en</language></metadata><manifest><item id="a" href="a.xhtml"/></manifest><spine><itemref idref="a"/></spine></package>`,
		"a.xhtml":                `<html><body><h2>Beach</h2><p>Blue water</p></body></html>`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-json"}, {"-format", "md"}, {"-format", "html"}, {"-format", "plain"}, {"-format", "org"}, {"-format", "obsidian", "-vault", t.TempDir()}} {
		flags := append([]string{"-dump", "-no-serve", "-chrome", "/missing/chrome"}, args...)
		out, _, err := runCapture(t, append(flags, path)...)
		if err != nil || !strings.Contains(out, "Blue water") {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		if args[0] == "-json" {
			row := jsonLines(t, out)[0]
			if row["doc_type"] != "epub" || row["chapters"] != float64(1) || row["language"] != "en" || row["title"] != "Waves" {
				t.Fatal(row)
			}
		}
	}
}
