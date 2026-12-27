package browser

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/idptest"
	"github.com/chromedp/chromedp"
)

const loginTimeout = 30 * time.Second

func testSSO(t *testing.T, open sessionFactory) {
	app, provider := http.NewServeMux(), http.NewServeMux()
	a, p := httptest.NewServer(app), httptest.NewServer(provider)
	defer a.Close()
	defer p.Close()
	// Some browsers prefer IPv6 for localhost.
	port := p.Listener.Addr().(*net.TCPAddr).Port
	if listener, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port)); err == nil {
		v6 := &http.Server{Handler: provider}
		defer v6.Close()
		go v6.Serve(listener)
	}
	idp := strings.Replace(p.URL, "127.0.0.1", "localhost", 1)
	page := func(m *http.ServeMux, path, html string) {
		m.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<!doctype html><body>", html)
		})
	}
	page(app, "/code", fmt.Sprintf(`<script>
	(async()=>{
		const verifier = "a".repeat(43);
		sessionStorage.verifier = verifier;
		sessionStorage.state = "state1";
		sessionStorage.nonce = "nonce1";
		const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(verifier));
		const challenge = btoa(String.fromCharCode(...new Uint8Array(digest))).replaceAll("+","-").replaceAll("/","_").replaceAll("=","");
		location.href = %q+"?response_type=code&state="+sessionStorage.state+"&nonce="+sessionStorage.nonce+"&code_challenge_method=S256&code_challenge="+challenge;
	})()
	</script>`, idp+"/authorize"))
	provider.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		hash := sha256.Sum256([]byte(strings.Repeat("a", 43)))
		if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) || q.Get("code_challenge_method") != "S256" || q.Get("state") != "state1" || q.Get("nonce") != "nonce1" {
			http.Error(w, "bad authorization", 400)
			return
		}
		http.Redirect(w, r, a.URL+"/callback?code=abc&state=state1", http.StatusFound)
	})
	page(app, "/callback", `<script>
	const q = new URLSearchParams(location.search)
	if(q.get("state")===sessionStorage.state && q.get("code")==="abc" && sessionStorage.nonce==="nonce1" && sessionStorage.verifier==="a".repeat(43)) document.title="code ok"
	</script>`)
	app.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "lax", Value: "1", SameSite: http.SameSiteLaxMode, Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "cross", Value: "1", SameSite: http.SameSiteNoneMode, Secure: true, Path: "/"})
		http.Redirect(w, r, idp+"/"+r.URL.Query().Get("flow"), http.StatusFound)
	})
	for _, flow := range []string{"saml", "form_post"} {
		name := "SAMLResponse"
		if flow == "form_post" {
			name = "code"
		}
		page(provider, "/"+flow, fmt.Sprintf(`<form method=post action="%s/receive"><input type=hidden name="%s" value="abc"><input type=hidden name=state value=state1></form>
		<script>onload=()=>document.forms[0].submit()</script>`, a.URL, name))
	}
	app.HandleFunc("/receive", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, lax := r.Cookie("lax")
		_, cross := r.Cookie("cross")
		if r.Method == "POST" && lax == http.ErrNoCookie && cross == nil && r.PostFormValue("state") == "state1" {
			if r.PostFormValue("SAMLResponse") == "abc" {
				fmt.Fprint(w, "<title>saml ok</title>")
			}
			if r.PostFormValue("code") == "abc" {
				fmt.Fprint(w, "<title>form_post ok</title>")
			}
		}
	})
	page(app, "/silent", fmt.Sprintf(`<iframe hidden src="%s/seed"></iframe>
	<script>onmessage=e=>{if(e.origin===%q && e.data==="renewed")document.body.id="renewed"}</script>`, idp, idp))
	provider.HandleFunc("/seed", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "renew=1; Path=/; HttpOnly; SameSite=None; Secure; Partitioned")
		fmt.Fprint(w, `<script>location.href="/renew?prompt=none"</script>`)
	})
	provider.HandleFunc("/renew", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if _, err := r.Cookie("renew"); err == nil && r.URL.Query().Get("prompt") == "none" {
			fmt.Fprintf(w, `<script>parent.postMessage("renewed",%q)</script>`, a.URL)
		}
	})
	for _, flow := range []string{"message", "closed"} {
		page(app, "/"+flow, fmt.Sprintf(`<button onclick="start()">Continue</button><script>
			onmessage=e=>{if(e.origin===%q && e.data==="approved")location.href="/done"}
			function start(){
				const popup=window.open(%q)
				if(%q==="closed")setInterval(()=>{if(popup.closed)location.href="/done"},100)
			}
		</script>`, idp, idp+"/"+flow, flow))
	}
	page(provider, "/message", fmt.Sprintf(`<button onclick="opener.postMessage('approved','%s');window.close()">Approve</button>`, a.URL))
	page(provider, "/closed", fmt.Sprintf(`<button onclick="location.href='%s/return'">Approve</button>`, a.URL))
	page(app, "/return", `<script>window.close()</script>`)
	page(app, "/done", "<title>approved</title>")
	b := open(t, Options{})
	load := func(t *testing.T, path string) *Page {
		t.Helper()
		doc, err := b.Load(t.Context(), a.URL+path, loginTimeout, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	for _, flow := range []string{"code", "saml", "form_post"} {
		t.Run(flow, func(t *testing.T) {
			path := "/start?flow=" + flow
			if flow == "code" {
				path = "/code"
			}
			doc := load(t, path)
			if doc.Title != flow+" ok" {
				t.Errorf("got %s at %s", doc.Title, doc.URL)
			}
		})
	}
	t.Run("silent", func(t *testing.T) {
		if _, err := b.LoadWaitFor(t.Context(), a.URL+"/silent", loginTimeout, 0, "#renewed"); err != nil {
			t.Fatal(err)
		}
	})
	for _, flow := range []string{"message", "closed"} {
		t.Run(flow, func(t *testing.T) {
			load(t, "/"+flow)
			clickButton(t, b, "Continue")
			if _, err := b.Snapshot(t.Context(), loginTimeout, time.Second); err != nil {
				t.Fatal(err)
			}
			clickButton(t, b, "Approve")
			doc, err := b.Snapshot(t.Context(), loginTimeout, time.Second)
			if err != nil || doc.Title != "approved" || b.HasPopup() {
				t.Fatalf("popup result: %v %v", doc, err)
			}
		})
	}
}

func testLoginSteps(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<form></form><script>
	const form=document.forms[0]
	let step=0
	const steps=['<input autocomplete="username">','<input type="password">','<input maxlength=1 autocomplete="one-time-code">'.repeat(6)]
	form.innerHTML=steps[0]
	form.onsubmit=e=>{
		e.preventDefault()
		const value=Array.from(form.elements,x=>x.value).join("")
		if(value!==["ada","example","123456"][step])return
		step++
		if(step===3)document.title="approved"
		else form.innerHTML=steps[step]
	}
	</script>`)
	defer srv.Close()
	b := open(t, Options{})
	if _, err := b.Load(t.Context(), srv.URL, loginTimeout, 0); err != nil {
		t.Fatal(err)
	}
	for _, values := range [][]string{{"ada"}, {"example"}, {"1", "2", "3", "4", "5", "6"}} {
		fields, err := b.FormFields(t.Context())
		if err != nil || len(fields) != len(values) {
			t.Fatalf("fields: %d, %v", len(fields), err)
		}
		for i, f := range fields {
			if err := b.FillField(t.Context(), f.Origin, f, values[i]); err != nil {
				t.Fatal(err)
			}
		}
		if err := b.Submit(t.Context(), fields[0].Origin, fields[0]); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := b.Capture(t.Context(), time.Second)
	if err != nil || doc.Title != "approved" {
		t.Fatalf("steps: %v %v", doc, err)
	}
}

// Give the sign-in page a public address without contacting a public server.
// Chrome overrides the address space, Firefox resolves a test name locally,
// and bobo sees an unknown address through a local HTTP proxy.
func testSSOProbe(t *testing.T, backend engine.Backend, helper string) {
	verify := idptest.Verify()
	defer verify.Close()
	page := idptest.ProbePage(verify.URL)
	defer page.Close()
	address := page.URL
	var host engine.Engine
	switch backend.Name {
	case "firefox":
		if _, err := bidi.FindFirefox(); err != nil {
			t.Skip(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".bobo-firefox"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		prefs := fmt.Sprintf(`user_pref("network.lna.address_space.public.override", %q);`, strings.TrimPrefix(page.URL, "http://"))
		if err := os.WriteFile(filepath.Join(dir, "prefs.js"), []byte(prefs), 0600); err != nil {
			t.Fatal(err)
		}
		var err error
		host, err = backend.Start(Options{ProfileDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer host.Close()

	case "bobo":
		t.Setenv("HTTP_PROXY", page.URL)
		t.Setenv("NO_PROXY", "127.0.0.1")
		address = "http://app.test"
	}
	for _, allow := range []bool{false, true} {
		log := &eventLog{}
		opts := Options{OnEvent: log.add}
		want := "probe failed"
		if allow {
			opts.LocalAccess = []string{address}
			want = "probe OK"
		}
		var session engine.Session
		var err error
		switch backend.Name {
		case "chrome":
			port := strings.TrimPrefix(page.URL, "http://")
			opts.ExecPath = testChrome(t)
			opts.NoSandbox = currentUID() == 0
			session, err = newBrowser(opts, chromedp.Flag("ip-address-space-overrides", port+"=public"))
			chrometest.RequireStarted(t, err)
		case "firefox":
			session, err = host.NewSession(opts)
		case "bobo":
			opts.ExecPath, opts.Version = helper, "test"
			session, err = backend.Open(opts)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(session.Close)
		doc, err := session.LoadWaitFor(t.Context(), address, loginTimeout, 0, "#done")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(doc.HTML, want) {
			t.Fatalf("allow=%v: %s", allow, doc.HTML)
		}
		if !allow && backend.Name != "firefox" && log.wait(t, EventLocalAccess).URL != address {
			t.Fatal("wrong origin")
		}
	}
}
