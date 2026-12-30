package corpus

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/AriT93/bobo/internal/boboengine"
	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/reader"
)

var update = flag.Bool("update", false, "write corpus snapshots using Chrome")

var pages = []string{"news", "docs", "forum", "shop", "search", "wiki", "blog", "spa", "form", "consent", "custom", "modules", "rtl", "storefront", "editorial", "virtual", "hydrate", "community", "handbook", "elements", "metrics", "results", "imports", "messy", "world"}

type snapshot struct {
	URL    string   `json:"url"`
	Title  string   `json:"title"`
	HTML   string   `json:"html"`
	Reader []string `json:"reader"`
	Page   []string `json:"page"`
}

type corpusPage struct{ name, file, expected string }

func TestCorpus(t *testing.T) {
	cases, files := corpusPages(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		if strings.HasPrefix(name, "assets/") {
			file := filepath.Join("testdata/pages", filepath.FromSlash(name))
			body, err := os.ReadFile(file)
			if err != nil {
				if name != "assets/favicon.ico" {
					t.Errorf("requested missing corpus asset %q", name)
				}
				http.NotFound(w, r)
				return
			}
			contentType := map[string]string{
				".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
				".json": "application/json; charset=utf-8", ".svg": "image/svg+xml",
			}[filepath.Ext(file)]
			if contentType == "" {
				contentType = mime.TypeByExtension(filepath.Ext(file))
			}
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			w.Header().Set("Content-Type", contentType)
			_, _ = w.Write(body)
			return
		}
		if name == "planner" || strings.HasPrefix(name, "planner/") {
			name = "spa"
		}
		if name == "." || name == "" {
			name = "news"
		}
		file, ok := files[name]
		if !ok {
			if name != "favicon.ico" {
				t.Errorf("requested missing corpus page %q", name)
			}
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	if *update {
		updateSnapshots(t, server.URL, cases)
		return
	}
	enginePath := helper(t)
	for _, page := range cases {
		t.Run(page.name, func(t *testing.T) {
			want := readSnapshot(t, page.expected)
			got := load(t, boboengine.Backend(), server.URL+"/"+page.name, engine.Options{Version: "test", ExecPath: enginePath, NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"})
			got.URL = normalize(got.URL, server.URL)
			got.HTML = normalize(got.HTML, server.URL)
			if got.URL != want.URL {
				t.Errorf("URL = %q, want %q", got.URL, want.URL)
			}
			if got.Title != want.Title {
				t.Errorf("title = %q, want %q", got.Title, want.Title)
			}
			gotDOM, gotErr := normalizeDOM(got.HTML)
			wantDOM, wantErr := normalizeDOM(want.HTML)
			if gotErr != nil || wantErr != nil {
				t.Fatalf("normalize serialized DOM: bobo: %v, Chrome: %v", gotErr, wantErr)
			}
			if gotDOM != wantDOM {
				t.Errorf("serialized DOM differs after removing doctypes and scripts\n%s", firstDifference(gotDOM, wantDOM))
			}
			checkText(t, "reader", normalizeLines(text(got.HTML, got.URL, got.Title, reader.Reader), server.URL), want.Reader)
			checkText(t, "page", normalizeLines(text(got.HTML, got.URL, got.Title, reader.Page), server.URL), want.Page)
		})
	}
}

func corpusPages(t *testing.T) ([]corpusPage, map[string]string) {
	t.Helper()
	var cases []corpusPage
	files := make(map[string]string)
	for _, name := range pages {
		cases = append(cases, corpusPage{name: name, file: filepath.Join("testdata/pages", name+".html"), expected: filepath.Join("testdata/expected", name+".json")})
		files[name] = cases[len(cases)-1].file
	}
	root := os.Getenv("BOBO_CORPUS")
	if root == "" {
		return cases, files
	}
	if err := filepath.WalkDir(root, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(file) != ".html" {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		name := "private/" + strings.TrimSuffix(filepath.ToSlash(rel), ".html")
		cases = append(cases, corpusPage{name: name, file: file, expected: file + ".json"})
		files[name] = file
		return nil
	}); err != nil {
		t.Fatalf("read BOBO_CORPUS: %v", err)
	}
	return cases, files
}

func updateSnapshots(t *testing.T, base string, cases []corpusPage) {
	chrome := browser.Backend()
	for _, page := range cases {
		t.Run(page.name, func(t *testing.T) {
			path := chrometest.RequirePath(t, browser.FindChrome)
			p := load(t, chrome, base+"/"+page.name, engine.Options{ExecPath: path, NoSandbox: os.Getuid() == 0})
			got := snapshot{URL: normalize(p.URL, base), Title: p.Title, HTML: normalize(p.HTML, base),
				Reader: normalizeLines(text(p.HTML, p.URL, p.Title, reader.Reader), base), Page: normalizeLines(text(p.HTML, p.URL, p.Title, reader.Page), base)}
			data, err := json.MarshalIndent(got, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, '\n')
			if page.name != filepath.Base(page.name) {
				if err := os.MkdirAll(filepath.Dir(page.expected), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(page.expected, data, 0o644); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// normalizeDOM removes the document type and executable script elements from
// both engine captures before comparing their remaining page structure.
func normalizeDOM(raw string) (string, error) {
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "", err
	}
	var removeScripts func(*html.Node)
	removeScripts = func(parent *html.Node) {
		for n := parent.FirstChild; n != nil; {
			next := n.NextSibling
			if n.Type == html.DoctypeNode || n.Type == html.ElementNode && n.Data == "script" && !jsonLD(n) {
				parent.RemoveChild(n)
			} else {
				removeScripts(n)
			}
			n = next
		}
	}
	removeScripts(doc)
	var out strings.Builder
	if err := html.Render(&out, doc); err != nil {
		return "", err
	}
	return out.String(), nil
}

func jsonLD(n *html.Node) bool {
	if n.Type != html.ElementNode || n.Data != "script" {
		return false
	}
	for _, attr := range n.Attr {
		if attr.Key == "type" && strings.EqualFold(strings.TrimSpace(attr.Val), "application/ld+json") {
			return true
		}
	}
	return false
}

func firstDifference(got, want string) string {
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	limit := min(len(gotLines), len(wantLines))
	line := 0
	for line < limit && gotLines[line] == wantLines[line] {
		line++
	}
	start, end := max(line-2, 0), min(line+3, max(len(gotLines), len(wantLines)))
	var out strings.Builder
	for i := start; i < end; i++ {
		if i < len(gotLines) {
			fmt.Fprintf(&out, " got %3d: %s\n", i+1, gotLines[i])
		}
		if i < len(wantLines) {
			fmt.Fprintf(&out, "want %3d: %s\n", i+1, wantLines[i])
		}
	}
	return out.String()
}

func helper(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bobo-engine")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version=test", "-o", path, "../../cmd/bobo-engine")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return path
}

func load(t *testing.T, backend engine.Backend, address string, options ...engine.Options) *engine.Page {
	t.Helper()
	var opts engine.Options
	if len(options) != 0 {
		opts = options[0]
	}
	s, err := backend.Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p, err := s.LoadWaitFor(ctx, address, 15*time.Second, 1500*time.Millisecond, "") // a limit, for slow machines
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func text(raw, address, title string, mode reader.Mode) []string {
	p, err := reader.Parse(raw, address, title)
	if err != nil {
		return []string{fmt.Sprintf("parse error: %v", err)}
	}
	return p.Render(mode, 80, false).Plain
}

func readSnapshot(t *testing.T, file string) snapshot {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got snapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func checkText(t *testing.T, label string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s text differs from Chrome snapshot\n got: %q\nwant: %q", label, got, want)
	}
}

func normalize(value, origin string) string {
	return strings.ReplaceAll(value, origin, "http://corpus.test")
}

func normalizeLines(lines []string, origin string) []string {
	for i := range lines {
		lines[i] = normalize(lines[i], origin)
	}
	return lines
}
