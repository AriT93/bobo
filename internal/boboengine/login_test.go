package boboengine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// The fetch and XMLHttpRequest of a page use the login that the user gave for
// it, without a prompt. Those to another origin never get it.
func TestScriptLogin(t *testing.T) {
	var leaked, crossed atomic.Int32
	locked := func(w http.ResponseWriter, r *http.Request) bool {
		if u, p, _ := r.BasicAuth(); u == "user" && p == "password" {
			return false
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossed.Add(1)
		if r.Header.Get("Authorization") != "" {
			leaked.Add(1)
		}
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		locked(w, r)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if locked(w, r) {
			return
		}
		if r.URL.Path != "/" {
			fmt.Fprint(w, "in")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, strings.ReplaceAll(`<body><script>
const xhr = (url, sync) => new Promise(done => {
	const x = new XMLHttpRequest()
	x.open("GET", url, !sync)
	x.withCredentials = true
	x.onloadend = () => done(x.status)
	x.send()
	if (sync) done(x.status)
})
const get = url => fetch(url, {credentials: "include"}).then(r => r.status, e => e.name)
;(async () => {
	const out = [await get("/private"), await xhr("/private"), await xhr("/private", true),
		await get("OTHER/private"), await xhr("OTHER/private"), await xhr("OTHER/private", true)]
	document.title = out.join(" ")
	document.body.id = "done"
})()
</script>`, "OTHER", other.URL))
	}))
	defer srv.Close()
	var prompts atomic.Int32
	s, err := open("test", engine.Options{ExecPath: helper(t), NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1",
		Auth: func(context.Context, engine.AuthChallenge) engine.AuthResponse {
			prompts.Add(1)
			return engine.AuthResponse{Username: "user", Password: "password"}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.LoadWaitFor(t.Context(), srv.URL+"/", time.Minute, 0, "#done")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "200 200 200 401 401 401" || prompts.Load() != 1 || leaked.Load() != 0 || crossed.Load() == 0 {
		t.Error(p.Title, "prompts", prompts.Load(), "leaked", leaked.Load(), "of", crossed.Load())
	}
}
