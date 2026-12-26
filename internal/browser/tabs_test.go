package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSeparateTargetsKeepIndependentPagesAndLiveChanges(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/root", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<p>root page</p>") })
	mux.HandleFunc("/child", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<p id="state">waiting</p><script>let i=0;setInterval(()=>document.querySelector('#state').textContent='background changed '+(++i),300)</script>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	root := newTestBrowser(t)
	child, err := root.newTab(2)
	if err != nil {
		t.Fatal(err)
	}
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
