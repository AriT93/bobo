package boboengine

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

func TestSession(t *testing.T) {
	path := helper(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "saved", Value: "yes", MaxAge: 600})
			w.Write([]byte(`<form method="post" action="/send"><input name="q"><button>Send</button></form><script>document.title=navigator.userAgent</script><script type=" Application/LD+JSON ">{"@type":"NewsArticle"}</script>`))
		case "/plain":
			w.Write([]byte(`<title>plain</title><script>document.title="changed"</script><script type="application/ld+json">{"@type":"Article"}</script>`))
		case "/send":
			if r.FormValue("q") != "hello" || r.UserAgent() != "test agent" {
				t.Error("wrong form or agent")
			}
			w.Write([]byte("<title>sent</title>"))
		case "/cache":
			w.Header().Set("Cache-Control", "max-age=3600")
			w.Write([]byte("<title>" + strconv.Itoa(int(requests.Add(1))) + "</title>"))
		case "/idb":
			w.Write([]byte(`<body><script>
 const open=indexedDB.open("example")
 open.onupgradeneeded=()=>open.result.createObjectStore("s").put(location.search?0:42,"k")
 open.onsuccess=()=>{
 const read=open.result.transaction("s").objectStore("s").get("k")
 read.onsuccess=()=>{document.title=read.result;document.body.id="ready"}
 }
 </script>`))
		case "/storage":
			w.Write([]byte(`<script>document.title=(localStorage.k||"empty")+":"+(sessionStorage.k||"empty");localStorage.k="local";sessionStorage.k="tab"</script>`))
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("hello <world>"))
		case "/cookie":
			w.Write([]byte("<title>" + r.Header.Get("Cookie") + "</title>"))
		}
	}))
	defer server.Close()
	opts := engine.Options{ExecPath: path, NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1", UserAgent: "test agent", ProfileDir: t.TempDir()}
	start := func() *Session {
		s, err := open("test", opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	ctx := t.Context()
	load := func(s engine.Session, path string) *engine.Page {
		p, err := s.LoadWaitFor(ctx, server.URL+path, 30*time.Second, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := start()
	for range 2 {
		if p := load(s, "/cache"); p.Title != "1" {
			t.Fatal(p.Title)
		}
	}
	if p, err := s.LoadFresh(ctx, server.URL+"/cache", 30*time.Second, 0, ""); err != nil || p.Title != "2" {
		t.Fatal(p, err)
	}
	if p := load(s, "/"); p.Title != "test agent" || !strings.Contains(p.HTML, `"@type":"NewsArticle"`) || strings.Contains(p.HTML, `document.title=navigator.userAgent`) {
		t.Fatalf("form capture did not keep only JSON-LD: %s", p.HTML)
	}
	fields, err := s.FormFields(ctx)
	if err != nil || len(fields) != 2 {
		t.Fatal(fields, err)
	}
	if err = s.FillField(ctx, fields[0].Origin, fields[0], "hello"); err != nil {
		t.Fatal(err)
	}
	if err = s.Activate(ctx, fields[1], nil); err != nil {
		t.Fatal(err)
	}
	p, err := s.Snapshot(ctx, 30*time.Second, 0)
	if err != nil || p.Title != "sent" {
		t.Fatal(p, err)
	}
	if p := load(s, "/plain"); p.Title != "changed" || !strings.Contains(p.HTML, `"@type":"Article"`) || strings.Contains(p.HTML, `document.title="changed"`) {
		t.Fatalf("plain capture did not keep only JSON-LD: %s", p.HTML)
	}
	if p := load(s, "/storage"); p.Title != "empty:empty" {
		t.Fatal(p.Title)
	}
	if p := load(s, "/storage"); p.Title != "local:tab" {
		t.Fatal(p.Title)
	}
	tab, err := s.NewTab(2)
	if err != nil {
		t.Fatal(err)
	}
	if p := load(tab, "/cookie"); p.Title != "saved=yes" {
		t.Fatal(p.Title)
	}
	if p := load(tab, "/storage"); p.Title != "local:empty" {
		t.Fatal(p.Title)
	}
	tab.Close()
	if p := load(s, "/text"); !strings.Contains(p.HTML, "&lt;world&gt;") {
		t.Fatal(p.HTML)
	}
	p, err = s.LoadWaitFor(ctx, server.URL+"/idb", 30*time.Second, 0, "#ready")
	if err != nil || p.Title != "42" {
		t.Fatal(p, err)
	}
	s.Close()
	host, err := Backend().Start(engine.Options{Version: "test", ExecPath: path, NoSandbox: opts.NoSandbox})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	for _, want := range []string{"saved=yes", ""} {
		session, err := host.NewSession(engine.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if want != "" {
			load(session, "/")
		}
		if p := load(session, "/cookie"); p.Title != want {
			t.Fatal(p.Title)
		}
		session.Close()
	}
	reopened := start()
	p, err = reopened.LoadWaitFor(ctx, server.URL+"/idb?reopen", 30*time.Second, 0, "#ready")
	if err != nil || p.Title != "42" {
		t.Fatal(p, err)
	}
	if p := load(reopened, "/storage"); p.Title != "local:empty" {
		t.Fatal(p.Title)
	}
	if p := load(reopened, "/cookie"); p.Title != "saved=yes" {
		t.Fatal(p.Title)
	}
}
