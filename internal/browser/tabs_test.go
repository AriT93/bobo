package browser

import (
	"context"
	"fmt"
	"github.com/AriT93/bobo/internal/engine"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testSeparateTargetsKeepIndependentPagesAndLiveChanges(t *testing.T, open sessionFactory) {
	mux := http.NewServeMux()
	mux.HandleFunc("/root", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<p>root page</p>") })
	mux.HandleFunc("/child", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<p id="state">waiting</p><script>let i=0;setInterval(()=>document.querySelector('#state').textContent='background changed '+(++i),300)</script>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	root := open(t, Options{})
	session, err := root.NewTab(2)
	if err != nil {
		t.Fatal(err)
	}
	child := testSession{Session: session, Waiter: session.(engine.Waiter)}
	t.Cleanup(child.Close)
	ctx := context.Background()
	if _, err := root.Load(ctx, srv.URL+"/root", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := child.Load(ctx, srv.URL+"/child", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := root.CurrentURL(ctx); !strings.HasSuffix(got, "/root") {
		t.Fatalf("root target navigated to %q", got)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	change, err := child.WaitChange(waitCtx, time.Time{})
	if err != nil || change != TextChanged {
		t.Fatalf("background WaitChange = %v, %v", change, err)
	}
	page, err := child.Capture(ctx, 0)
	if err != nil || !strings.Contains(page.HTML, "background changed") {
		t.Fatalf("background capture: %v, %q", err, page.HTML)
	}
	page, err = root.Capture(ctx, 0)
	if err != nil || !strings.Contains(page.HTML, "root page") {
		t.Fatalf("root capture: %v, %q", err, page.HTML)
	}
}

func testSessionIsolation(t *testing.T, open sessionFactory) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "present", Path: "/"})
			fmt.Fprint(w, `<script>localStorage.setItem("state","present")</script>`)
			return
		}
		if _, err := r.Cookie("sid"); err == nil {
			fmt.Fprint(w, "<p>cookie present</p>")
		}
		fmt.Fprint(w, `<p id="state"></p><script>state.textContent=localStorage.getItem("state")</script>`)
	}))
	defer srv.Close()
	first := open(t, Options{})
	ctx := t.Context()
	if _, err := first.Load(ctx, srv.URL+"/set", 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	child, err := first.NewTab(2)
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	second := open(t, Options{})
	for _, tc := range []struct {
		s      engine.Session
		shared bool
	}{{child, true}, {second, false}} {
		p, err := tc.s.LoadWaitFor(ctx, srv.URL, 10*time.Second, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(p.HTML, "cookie present") != tc.shared || strings.Contains(p.HTML, ">present</p>") != tc.shared {
			t.Errorf("shared = %v, page %s", tc.shared, p.HTML)
		}
	}
}
