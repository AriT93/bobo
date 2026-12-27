// Package idptest is a mock identity provider for tests. It serves the
// sign-in pages that break in a headless browser: a popup that posts a
// token to its opener, a push page that waits for approval, a number
// challenge, and a FastPass page that opens an app link.
package idptest

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
)

// Token is what the popup posts to its opener. Tests check it never shows
// up in output.
const Token = "tok-5ecret-8812"

// AppLink is where the FastPass page navigates.
const AppLink = "com-okta-authenticator:/deviceChallenge?x=1"

// IdP is a running mock identity provider.
type IdP struct {
	*httptest.Server
	approved        atomic.Bool
	revealed        atomic.Bool
	pollsToApproval atomic.Int32
}

// New starts the server. Close it when done.
func New() *IdP {
	idp := &IdP{}
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, body)
		}
	}
	// The login page opens the popup from a button, as "Sign in with ..."
	// widgets do, and signs in when the popup posts the token back.
	mux.HandleFunc("/login", page(`<!doctype html><html><head><title>Sign in</title></head><body>
<h1>Sign in to Example</h1>
<p>Use your company account.</p>
<button id="sso" onclick="window.open('/popup', 'idp', 'width=500,height=600')">Sign in with SSO</button>
<script>
window.addEventListener("message", e => {
  if (e.origin !== location.origin) return;
  location.href = e.data === "`+Token+`" ? "/done" : "/denied";
});
</script></body></html>`))
	mux.HandleFunc("/popup", page(`<!doctype html><html><head><title>IdP sign-in</title></head><body>
<h1>Identity provider</h1>
<form id="f"><label for="u">Username</label> <input id="u" name="username" type="text">
<button type="submit">Continue</button></form>
<script>
document.getElementById("f").addEventListener("submit", e => {
  e.preventDefault();
  window.opener.postMessage("`+Token+`", location.origin);
  window.close();
});
</script></body></html>`))
	// A popup that opens another popup. bobo follows one level only.
	mux.HandleFunc("/nest", page(`<!doctype html><html><head><title>Nest</title></head><body>
<h1>Nested popups</h1>
<button onclick="window.open('/nest-popup', 'one')">Open</button></body></html>`))
	mux.HandleFunc("/nest-popup", page(`<!doctype html><html><head><title>First popup</title></head><body>
<h1>First popup</h1>
<button onclick="window.open('/done', 'two')">Open another</button></body></html>`))
	// The push page polls until the test approves, then navigates.
	mux.HandleFunc("/push", page(`<!doctype html><html><head><title>Okta Verify</title></head><body>
<h1>Push notification sent</h1>
<p>Approve the sign-in on your phone.</p>
<script>
setInterval(async () => {
  const r = await fetch("/status");
  if ((await r.text()) === "yes") location.href = "/done";
}, 150);
</script></body></html>`))
	// The number challenge shows its number in place once the test calls
	// Reveal, then navigates on approval like the push page.
	mux.HandleFunc("/number", page(`<!doctype html><html><head><title>Okta Verify</title></head><body>
<h1>Number challenge</h1>
<p id="n">Loading the challenge.</p>
<script>
const reveal = setInterval(async () => {
  const r = await fetch("/revealed");
  if ((await r.text()) === "yes") {
    clearInterval(reveal);
    document.getElementById("n").textContent = "Tap 42 in Okta Verify.";
  }
}, 100);
setInterval(async () => {
  const r = await fetch("/status");
  if ((await r.text()) === "yes") location.href = "/done";
}, 150);
</script></body></html>`))
	mux.HandleFunc("/revealed", func(w http.ResponseWriter, r *http.Request) {
		if idp.revealed.Load() {
			fmt.Fprint(w, "yes")
		} else {
			fmt.Fprint(w, "no")
		}
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if idp.pollsToApproval.Load() > 0 && idp.pollsToApproval.Add(-1) == 0 {
			idp.Approve()
		}
		if idp.approved.Load() {
			fmt.Fprint(w, "yes")
		} else {
			fmt.Fprint(w, "no")
		}
	})
	mux.HandleFunc("/fastpass", page(`<!doctype html><html><head><title>FastPass</title></head><body>
<h1>Signing in with FastPass</h1>
<p>Opening Okta Verify.</p>
<script>setTimeout(() => { location.href = "`+AppLink+`"; }, 100);</script></body></html>`))
	mux.HandleFunc("/done", page(`<!doctype html><html><head><title>Welcome</title></head><body>
<h1>Signed in</h1><p>Welcome back to Example.</p></body></html>`))
	mux.HandleFunc("/denied", page(`<!doctype html><html><head><title>Denied</title></head><body>
<h1>Access denied</h1></body></html>`))
	// A page that opens a popup on load, with no user action.
	mux.HandleFunc("/ad", page(`<!doctype html><html><head><title>Article</title></head><body>
<h1>An article</h1><p>Some text to read.</p>
<script>window.open('/done', 'ad');</script></body></html>`))
	idp.Server = httptest.NewServer(mux)
	return idp
}

// Approve lets the push and number pages go on.
func (i *IdP) Approve() { i.approved.Store(true) }

// Reveal makes the number page show its number.
func (i *IdP) Reveal() { i.revealed.Store(true) }

// Verify is a fake Okta Verify: a loopback server that answers the
// FastPass probe.
func Verify() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		fmt.Fprint(w, "OK")
	}))
}

// ProbePage serves a sign-in page that fetches verifyURL, as the Okta
// sign-in widget does for FastPass, and shows "probe OK" or "probe failed".
func ProbePage(verifyURL string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html><head><title>FastPass probe</title></head><body>
<h1>Okta sign-in</h1><p id="r">probe pending</p>
<script>
fetch(%q).then(r => r.text()).then(
  t => { document.getElementById("r").textContent = "probe " + t; document.body.id="done"; },
  () => { document.getElementById("r").textContent = "probe failed"; document.body.id="done"; });
</script></body></html>`, verifyURL+"/probe")
	}))
}

// Headers serves a page that shows the User-Agent and Sec-CH-UA request
// headers.
func Headers() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><title>h</title><pre id=ua>%s</pre><pre id=ch>%s</pre>",
			html.EscapeString(r.Header.Get("User-Agent")), html.EscapeString(r.Header.Get("Sec-CH-UA")))
	}))
}

// ApproveOnPoll resets approval and grants it after the given number of polls.
func (i *IdP) ApproveOnPoll(polls int32) {
	i.approved.Store(false)
	i.pollsToApproval.Store(polls)
}
