package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestResourceBlocking(t *testing.T) {
	for _, allow := range []bool{false, true} {
		for _, auth := range []bool{false, true} {
			t.Run(fmt.Sprintf("allow=%t/auth=%t", allow, auth), func(t *testing.T) {
				path := FindChrome()
				if path == "" {
					t.Skip("no Chrome/Chromium available")
				}
				var mu sync.Mutex
				hits := map[string]int{}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					hits[r.URL.Path]++
					mu.Unlock()
					w.Header().Set("Cache-Control", "no-store")
					switch r.URL.Path {
					case "/":
						w.Header().Set("Content-Type", "text/html")
						fmt.Fprint(w, `<!doctype html><link rel="stylesheet" href="/style"><body><p id="text">before</p><img src="/picture"><video preload="auto" src="/movie"></video><script src="/script"></script></body>`)
					case "/style":
						w.Header().Set("Content-Type", "text/css")
						fmt.Fprint(w, `@font-face {font-family:fixture;src:url('/font')} #text {font-family:fixture;color:rgb(1, 2, 3)}`)
					case "/script":
						w.Header().Set("Content-Type", "application/javascript")
						fmt.Fprint(w, `Promise.all([fetch('/data').then(r=>r.text()), new Promise(resolve=>{const x=new XMLHttpRequest();x.open('GET','/xhr');x.onload=()=>resolve(x.responseText);x.send()})]).then(v=>{document.getElementById('text').textContent=v.join(' ');document.title='ready'})`)
					case "/data":
						fmt.Fprint(w, "script")
					case "/xhr":
						fmt.Fprint(w, "content")
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer srv.Close()
				opts := Options{ExecPath: path, NoSandbox: os.Getuid() == 0, AllowHeavyResources: allow}
				if auth {
					opts.Auth = func(context.Context, AuthChallenge) AuthResponse { return AuthResponse{Cancel: true} }
				}
				b, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer b.Close()
				p, err := b.Load(context.Background(), srv.URL, 10*time.Second, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				if p.Title != "ready" || !strings.Contains(p.HTML, ">script content</p>") {
					t.Fatalf("script content missing: %s", p.HTML)
				}
				color, err := chromedp.Run(b.tab, chromedp.Evaluate[string](`getComputedStyle(document.getElementById('text')).color`))
				if err != nil || color != "rgb(1, 2, 3)" {
					t.Fatalf("CSS color=%q err=%v", color, err)
				}
				mu.Lock()
				defer mu.Unlock()
				for _, path := range []string{"/picture", "/movie", "/font"} {
					if allow && hits[path] == 0 || !allow && hits[path] != 0 {
						t.Errorf("%s: hits=%d, allow=%t", path, hits[path], allow)
					}
				}
				for _, path := range []string{"/", "/style", "/script", "/data", "/xhr"} {
					if hits[path] == 0 {
						t.Errorf("required request %s missing", path)
					}
				}
			})
		}
	}
}

func TestAuthWithoutHandler(t *testing.T) {
	b := newTestBrowser(t)
	srv := authServer()
	defer srv.Close()
	p, err := b.Load(context.Background(), srv.URL, 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "denied" {
		t.Fatalf("title=%q", p.Title)
	}
}
