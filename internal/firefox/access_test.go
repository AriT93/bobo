package firefox

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

// Both names resolve to the test listener. Only the public server's port
// is public to Firefox. No external DNS or desktop profile is needed.
func publicProfile(t *testing.T, server string) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "firefox-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, ".bobo-firefox"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	prefs := fmt.Sprintf(`user_pref("network.dns.localDomains", "public.example,local.example");
user_pref("network.lna.address_space.public.override", %q);
`, strings.TrimPrefix(server, "http://"))
	if err := os.WriteFile(filepath.Join(dir, "prefs.js"), []byte(prefs), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDocumentAccess(t *testing.T) {
	var hits, starts atomic.Int32
	var local string
	poll := func(w http.ResponseWriter) {
		fmt.Fprintf(w, `<p>Polling</p><script>
 addEventListener("pageshow",()=>fetch("/start"));
 setInterval(()=>{fetch("%s/hit",{mode:"no-cors"}).catch(()=>{}); new Image().src="%s/hit"},100)
 </script>`, local, local)
	}
	loc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		u := r.URL.Query().Get("u")
		switch r.URL.Path {
		case "/hit", "/fetch", "/image", "/iframe", "/ws":
			hits.Add(1)
		case "/204":
			w.WriteHeader(http.StatusNoContent)
		case "/205":
			w.WriteHeader(http.StatusResetContent)
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", "attachment; filename=a.zip")
			w.Write([]byte("PK"))
		case "/bounce":
			http.Redirect(w, r, u, http.StatusFound)
		case "/plain":
			fmt.Fprint(w, "<p>local</p>")
		case "/poll":
			poll(w)
		case "/frame":
			fmt.Fprintf(w, `<iframe src="%s"></iframe>`, u)
		case "/embed":
			fmt.Fprintf(w, `<iframe src="%s"></iframe><script>setTimeout(()=>location="%s/hit",1500)</script>`, u, local)
		case "/clicked":
			fmt.Fprintf(w, `<button onclick="frames[0].postMessage('go','*')">Go</button><iframe src="%s"></iframe>`, u)
		case "/go":
			fmt.Fprintf(w, `<script>setTimeout(()=>location=%q,100)</script>`, u)
		case "/open":
			fmt.Fprintf(w, `<button onclick="window.open('%s')">Open</button>`, u)
		case "/blank":
			fmt.Fprintf(w, `<iframe></iframe><iframe srcdoc="x"></iframe><script>setTimeout(()=>location="%s/hit",300)</script>`, local)
		case "/blankfetch":
			fmt.Fprintf(w, `<iframe></iframe><script>setTimeout(()=>frames[0].eval('fetch("%s/hit")'),300)</script>`, local)
		case "/sibling":
			fmt.Fprintf(w, `<iframe></iframe><iframe src="%s"></iframe>`, u)
		case "/back":
			fmt.Fprint(w, `<script>setTimeout(()=>history.back(),200)</script>`)
		}
	}))
	defer loc.Close()
	local = loc.URL
	pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/start":
			starts.Add(1)
		case "/poll":
			poll(w)
		case "/redir":
			starts.Add(1)
			http.Redirect(w, r, local+"/hit", http.StatusFound)
		case "/self", "/top":
			target := "location"
			if r.URL.Path == "/top" {
				target = "top.location"
			}
			fmt.Fprintf(w, `<script>fetch("/start");setTimeout(()=>%s="%s/hit",100)</script>`, target, local)
		case "/quiet":
			fmt.Fprint(w, `<script>fetch("/start")</script>`)
		case "/wait":
			fmt.Fprintf(w, `<script>fetch("/start");onmessage=()=>top.location="%s/hit"</script>`, local)
		case "/form":
			fmt.Fprintf(w, `<form target="_top" action="%s/hit"></form><script>fetch("/start");setTimeout(()=>document.forms[0].submit(),100)</script>`, local)
		case "/opentop":
			fmt.Fprintf(w, `<a target="_top" href="%s/hit">x</a><script>fetch("/start");setTimeout(()=>{open("%s/hit","_top");document.links[0].click()},100)</script>`, local, local)
		case "/datatop":
			fmt.Fprintf(w, `<script>fetch("/start");setTimeout(()=>location="data:text/html,"+encodeURIComponent('<script>top.location="%s/hit"<\/script>'),100)</script>`, local)
		case "/blank":
			fmt.Fprintf(w, `<iframe></iframe><script>fetch("/start");setInterval(()=>frames[0].eval('fetch("%s/hit",{mode:"no-cors"})'),100)</script>`, local)
		case "/data", "/write":
			// The frame makes itself, or its sibling, a document with no origin in its URL.
			target := "location"
			if r.URL.Query().Has("sibling") {
				target = "parent.frames[0].location"
			}
			script := fmt.Sprintf(`<script>setInterval(()=>fetch("%s/hit",{mode:"no-cors"}),100)</script>`, local)
			// The inner closing tag must not end the outer script.
			quoted := strings.ReplaceAll(fmt.Sprintf("%q", script), "</", `<\/`)
			if r.URL.Path == "/data" {
				fmt.Fprintf(w, `<script>fetch("/start");setTimeout(()=>%s="data:text/html,"+encodeURIComponent(%s),100)</script>`, target, quoted)
			} else {
				fmt.Fprintf(w, `<script>fetch("/start");%s="about:blank";setTimeout(()=>parent.frames[0].document.write(%s),300)</script>`, target, quoted)
			}
		case "/dns":
			alias := strings.Replace(local, "127.0.0.1", "local.example", 1)
			fmt.Fprintf(w, `<button onclick="probe()">Probe</button><script>
 function probe(){
 fetch("%s/fetch",{mode:"no-cors"}).catch(()=>{});
 new WebSocket("%s/ws");
 const img=document.createElement("img");img.src="%s/image";document.body.append(img);
 const f=document.createElement("iframe");f.src="%s/iframe";document.body.append(f);
 }
 </script>`, alias, strings.Replace(alias, "http", "ws", 1), alias, alias)
		}
	}))
	defer pub.Close()
	public := strings.Replace(pub.URL, "127.0.0.1", "public.example", 1)
	root := openTest(t, engine.Options{AllowHeavyResources: true, ProfileDir: publicProfile(t, pub.URL)})
	for _, tc := range []struct {
		name         string
		urls         []string
		starts       int32
		allow, click bool
	}{
		{"local poll", []string{local + "/poll"}, 0, true, false},
		{"public poll", []string{public + "/poll"}, 1, false, false},
		{"local then public", []string{local + "/plain", public + "/poll"}, 1, false, false},
		{"no content", []string{public + "/poll", local + "/204"}, 1, false, false},
		{"reset content", []string{public + "/poll", local + "/205"}, 1, false, false},
		{"download", []string{public + "/poll", local + "/zip"}, 1, false, false},
		{"typed loopback redirect", []string{local + "/bounce?u=" + local + "/hit"}, 0, true, false},
		{"public then typed loopback redirect", []string{public + "/poll", local + "/bounce?u=" + local + "/hit"}, 1, true, false},
		{"typed loopback through public", []string{local + "/bounce?u=" + public + "/redir"}, 1, false, false},
		{"typed redirect", []string{local + "/plain", public + "/redir"}, 1, false, false},
		{"fresh redirect", []string{public + "/redir"}, 1, false, false},
		{"page redirect", []string{local + "/go?u=" + public + "/redir"}, 1, false, false},
		{"frame poll", []string{local + "/frame?u=" + public + "/poll"}, 1, false, false},
		{"frame navigation", []string{local + "/frame?u=" + public + "/self"}, 1, false, false},
		{"frame navigates top", []string{local + "/frame?u=" + public + "/top"}, 1, false, false},
		{"frame form navigates top", []string{local + "/frame?u=" + public + "/form"}, 1, false, false},
		{"frame opens top", []string{local + "/frame?u=" + public + "/opentop"}, 1, false, false},
		{"data frame navigates top", []string{local + "/frame?u=" + public + "/datatop"}, 1, false, false},
		{"frame navigates top after a click beside it", []string{local + "/clicked?u=" + public + "/wait"}, 1, false, true},
		{"page with public frame", []string{local + "/embed?u=" + public + "/quiet"}, 1, true, false},
		{"frame redirect", []string{local + "/frame?u=" + public + "/redir"}, 1, false, false},
		{"page navigation", []string{local + "/go?u=" + public + "/poll"}, 1, false, false},
		{"popup", []string{local + "/open?u=" + public + "/poll"}, 1, false, true},
		{"blank frames beside navigation", []string{local + "/blank"}, 0, true, false},
		{"blank frame fetch", []string{local + "/blankfetch"}, 0, true, false},
		{"public blank frame", []string{public + "/blank"}, 1, false, false},
		{"frame turns into data", []string{local + "/frame?u=" + public + "/data"}, 1, false, false},
		{"frame makes sibling data", []string{local + "/sibling?u=" + public + "/data?sibling"}, 1, false, false},
		{"frame writes blank sibling", []string{local + "/sibling?u=" + public + "/write?sibling"}, 1, false, false},
		{"history back", []string{public + "/poll", local + "/back"}, 2, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := root.(engine.Tabs).NewTab(2)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			hits.Store(0)
			starts.Store(0)
			for _, address := range tc.urls {
				_, err := s.LoadWaitFor(t.Context(), address, 30*time.Second, 300*time.Millisecond, "")
				if err != nil {
					switch strings.TrimPrefix(address, local) {
					case "/204", "/205", "/zip":
						continue
					}
					if address != public+"/redir" && address != local+"/bounce?u="+public+"/redir" {
						t.Fatal(err)
					}
				}
			}
			if tc.click {
				clickProbe(t, s)
			}
			deadline := time.Now().Add(20 * time.Second)
			for (starts.Load() < tc.starts || tc.allow && hits.Load() == 0) && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if starts.Load() < tc.starts {
				t.Fatalf("public page started %d times, want %d", starts.Load(), tc.starts)
			}
			time.Sleep(500 * time.Millisecond)
			if n := hits.Load(); (n > 0) != tc.allow {
				t.Fatalf("loopback hits %d, allowed %v", n, tc.allow)
			}
		})
	}
	t.Run("DNS aliases", func(t *testing.T) {
		hits.Store(0)
		loadTest(t, root, public+"/dns")
		q := root.(interface {
			Listen(int, ...string) *bidi.Queue
		}).Listen(64, bidi.FetchError, bidi.ResponseStarted)
		defer q.Close()
		clickProbe(t, root)
		pending := map[string]bool{"/fetch": true, "/image": true, "/iframe": true, "/ws": true}
		timeout := time.After(30 * time.Second)
		for len(pending) > 0 {
			select {
			case ev := <-q.Events:
				var n bidi.NetworkEvent
				if err := ev.Decode(&n); err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(n.Request.URL)
				if err != nil || u.Hostname() != "local.example" || !pending[u.Path] {
					continue
				}
				if ev.Method != bidi.FetchError || n.ErrorText != "NS_ERROR_LOCAL_NETWORK_ACCESS_DENIED" {
					t.Fatalf("%s: %s %s", u.Path, ev.Method, n.ErrorText)
				}
				delete(pending, u.Path)
			case <-timeout:
				t.Fatalf("no denial for %v, hits %d", pending, hits.Load())
			}
		}
		if hits.Load() != 0 {
			t.Fatal("loopback alias reached")
		}
		alias := strings.Replace(local, "127.0.0.1", "local.example", 1)
		if p := loadTest(t, root, alias+"/plain"); !strings.Contains(p.HTML, "<p>local</p>") {
			t.Fatal("direct navigation to the alias failed")
		}
	})
}

func clickProbe(t *testing.T, s engine.Session) {
	t.Helper()
	form := s.(engine.Forms)
	fields, err := form.FormFields(t.Context())
	if err != nil || len(fields) != 1 {
		t.Fatalf("probe button: %v, %d fields", err, len(fields))
	}
	if err := form.Activate(t.Context(), fields[0], nil); err != nil {
		t.Fatal(err)
	}
}
