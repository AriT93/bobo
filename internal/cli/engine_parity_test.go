package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/chrometest"
)

var staticFixtures = map[string]struct{ media, body string }{
	"/article": {"text/html; charset=utf-8", `<!doctype html><html><head><title>An article</title></head><body>
<nav><a href="/">Home</a></nav><article><h1>An article</h1><p>The first paragraph has <a href="/one">a link</a> and <em>some emphasis</em>, with enough words to count as prose for the reader view, which wants a few sentences.</p>
<p>The second paragraph continues the story at some length, so that extraction has something to choose over the navigation links around it.</p>
<ul><li>one</li><li>two</li></ul><pre>code  block</pre></article></body></html>`},
	"/table": {"text/html; charset=utf-8", `<title>Table</title><h1>Table</h1><table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table>`},
	"/form": {"text/html; charset=utf-8", `<title>Form</title><h1>Sign in</h1><form method="post"><label>User <input name="user"></label><br><label>Password <input type="password" name="pass"></label><br>
<select name="s"><option>one</option></select> <input type="checkbox" name="c" checked> <textarea name="t">text</textarea> <button>Go</button></form>`},
	"/base":   {"text/html; charset=utf-8", `<base href="/sub/"><title>Base</title><p><a href="page">relative</a> <a href="#frag">fragment</a></p>`},
	"/latin":  {"text/html; charset=iso-8859-1", "<title>caf\xe9</title><p>na\xefve r\xe9sum\xe9</p>"},
	"/readme": {"text/markdown", "# Title\n\nSome *text* and [a link](x).\n"},
	"/plain":  {"text/plain; charset=utf-8", "plain <text>\n  kept\n"},
	"/data":   {"application/json", `{"a": [1, 2]}`},
}

// The two engines print static pages alike. Skipped without Chrome.
func TestStaticDumpsMatchChrome(t *testing.T) {
	path := chrometest.RequirePath(t, browser.FindChrome)
	resetUI(t)
	t.Setenv("BOBO_CONFIG", "none")
	t.Setenv("BOBO_PROFILE", "")
	t.Setenv("BOBO_CHROME", path)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := staticFixtures[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", f.media)
		io.WriteString(w, f.body)
	}))
	defer srv.Close()
	for name := range staticFixtures {
		for _, view := range [][]string{nil, {"-page"}, {"-controls"}} {
			args := append([]string{"-no-serve", "-no-cache", "-dump"}, view...)
			if os.Getuid() == 0 {
				args = append(args, "-no-sandbox")
			}
			run := func(engine string) (string, error) {
				out, _, err := runCapture(t, append(append([]string{"-engine", engine}, args...), srv.URL+name)...)
				return out, err
			}
			chrome, chromeErr := run("chrome")
			plain, err := run("http")
			if (err == nil) != (chromeErr == nil) || plain != chrome {
				t.Errorf("%s %v:\nhttp (%v):\n%s\nchrome (%v):\n%s", name, view, err, plain, chromeErr, chrome)
			}
		}
	}
}
