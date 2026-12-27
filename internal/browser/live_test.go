package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// These offline pages cover the update styles used by polling dashboards,
// Actions logs and client-rendered applications.
func testWaitChangeLivePageFixtures(t *testing.T, open sessionFactory) {
	var reloads int
	mux := http.NewServeMux()
	mux.HandleFunc("/reload", func(w http.ResponseWriter, r *http.Request) {
		reloads++
		fmt.Fprintf(w, `<p>reload %d</p><script>setTimeout(()=>location.reload(),1000)</script>`, reloads)
	})
	var swaps atomic.Int64
	mux.HandleFunc("/swap", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fragment") == "1" {
			fmt.Fprintf(w, `<span>body swap updated %d</span>`, swaps.Add(1))
			return
		}
		fmt.Fprint(w, `<div id="root">waiting</div><script>setInterval(async()=>{let h=await(await fetch('/swap?fragment=1')).text();document.querySelector('#root').innerHTML=h},1000)</script>`)
	})
	mux.HandleFunc("/log", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div id="log"></div><div id="step">running</div><script>let n=0;setInterval(()=>{document.querySelector('#log').innerHTML+='<p>line '+(++n)+'</p>';if(n===4)document.querySelector('#step').textContent='success'},200)</script>`)
	})
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div id="n">0</div><script>let n=0;setInterval(()=>document.querySelector('#n').textContent=++n,200)</script>`)
	})
	mux.HandleFunc("/route", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<p>route</p><script>let i=0;setInterval(()=>history.pushState({},'', '/route/next'+(++i)),300)</script>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	b := open(t, Options{})
	for _, tc := range []struct {
		path string
		want Change
		text string
	}{
		{"/reload", Navigated, "reload"}, {"/swap", TextChanged, "body swap updated"},
		{"/log", TextChanged, "line"}, {"/state", TextChanged, "1"}, {"/route", ClientNavigated, "/route/next"},
	} {
		t.Run(strings.TrimPrefix(tc.path, "/"), func(t *testing.T) {
			if _, err := b.Load(context.Background(), srv.URL+tc.path, 10*time.Second, 0); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			change, err := b.WaitChange(ctx, time.Time{})
			if err != nil || change != tc.want {
				t.Fatalf("WaitChange = %v, %v; want %v", change, err, tc.want)
			}
			page, err := b.Capture(context.Background(), 0)
			if err != nil || !strings.Contains(page.HTML+page.URL, tc.text) {
				t.Fatalf("capture did not show %q: %v", tc.text, err)
			}
		})
	}
}
