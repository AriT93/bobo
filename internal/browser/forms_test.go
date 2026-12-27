package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/chrometest"
)

const loginPage = `<!doctype html><html><body>
<form id="f" method="post" action="/login">
  <label for="u">Email</label><input id="u" name="user" autocomplete="username" value="">
  <input id="p" name="pass" type="password" autocomplete="current-password">
  <input type="hidden" name="csrf" value="x">
  <input id="hid" name="ghost" style="display:none">
  <button type="submit">Sign in</button>
</form>
<form id="g" method="post" action="/enter"><input name="q" id="q"></form>
<script>
// React-style: state only changes through delegated input events at the
// document root; assigning .value without an event is invisible to it.
window.state = {};
document.addEventListener("input", e => { window.state[e.target.name] = e.target.value; });
document.getElementById("f").addEventListener("submit", e => {
  // Controlled form: send the state, not the DOM values.
  e.preventDefault();
  fetch("/login", {method: "POST", body: JSON.stringify(window.state)}).then(() => { document.title = "done"; });
});
</script></body></html>`

func testChrome(t *testing.T) string {
	t.Helper()
	return chrometest.RequirePath(t, FindChrome)
}

func newTestBrowser(t *testing.T) *Browser {
	t.Helper()
	b, err := New(Options{ExecPath: testChrome(t), NoSandbox: os.Getuid() == 0})
	chrometest.RequireStarted(t, err)
	t.Cleanup(b.Close)
	return b
}

func testFormFieldsFillSubmit(t *testing.T, open sessionFactory) {
	var mu sync.Mutex
	var got string
	var enter bool
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(loginPage))
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		buf := new(strings.Builder)
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		buf.Write(b[:n])
		mu.Lock()
		got = buf.String()
		mu.Unlock()
	})
	mux.HandleFunc("/enter", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		enter = true
		mu.Unlock()
		w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := open(t, Options{})
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}

	fields, err := b.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var user, pass, ghost *Field
	for i := range fields {
		switch fields[i].ID {
		case "u":
			user = &fields[i]
		case "p":
			pass = &fields[i]
		case "hid":
			ghost = &fields[i]
		}
		if fields[i].Type == "hidden" {
			t.Errorf("hidden input listed: %+v", fields[i])
		}
	}
	if user == nil || pass == nil || ghost == nil {
		t.Fatalf("missing fields: %+v", fields)
	}
	if !pass.IsPassword() || !pass.Visible || user.Label != "Email" || user.Autocomplete != "username" || ghost.Visible {
		t.Errorf("bad metadata: user=%+v pass=%+v ghost=%+v", user, pass, ghost)
	}
	// Listing twice yields the same selectors.
	again, _ := b.FormFields(ctx)
	if len(again) != len(fields) || again[0].Selector != fields[0].Selector {
		t.Errorf("selectors not stable: %+v vs %+v", fields, again)
	}

	if err := b.FillField(ctx, user.Origin, *user, "first@example.test"); err != nil {
		t.Fatal(err)
	}
	// Refill replaces rather than appends.
	if err := b.FillField(ctx, user.Origin, *user, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := b.FillField(ctx, pass.Origin, *pass, "fake-pw-123"); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, pass.Origin, *pass); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		page, err := b.Capture(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		title := page.Title
		if title == "done" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(got, `"user":"alice@example.test"`) || !strings.Contains(got, `"pass":"fake-pw-123"`) {
		t.Errorf("framework state did not see typed input; server got %q", got)
	}

	// A form with no submit button submits with Enter.
	fields, _ = b.FormFields(ctx)
	var q Field
	for _, f := range fields {
		if f.ID == "q" {
			q = f
		}
	}
	if err := b.FillField(ctx, q.Origin, q, "hi"); err != nil {
		t.Fatal(err)
	}
	mu.Unlock()
	if err := b.Submit(ctx, q.Origin, q); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	for deadline := time.Now().Add(10 * time.Second); !enter && time.Now().Before(deadline); {
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
	}
	if !enter {
		t.Error("Enter-submit did not reach the server")
	}
}

func TestRedact(t *testing.T) {
	err := redact(context.DeadlineExceeded, "")
	if err != context.DeadlineExceeded {
		t.Fatal("empty secret must leave error alone")
	}
	got := redact(errString("bad hunter2 value hunter2"), "hunter2").Error()
	if strings.Contains(got, "hunter2") {
		t.Errorf("secret survived: %s", got)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func testSnapshotAfterSubmitNavigation(t *testing.T, open sessionFactory) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form method="post" action="/welcome"><input name="user" id="u"><input type="password" name="pw" id="p"><button>Go</button></form>`))
	})
	mux.HandleFunc("/welcome", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Welcome</title></head><body><p>hello ` + r.Form.Get("user") + `</p></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := open(t, Options{})
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) < 2 {
		t.Fatalf("fields %+v err %v", fields, err)
	}
	if err := b.FillField(ctx, fields[0].Origin, fields[0], "carol"); err != nil {
		t.Fatal(err)
	}
	if err := b.FillField(ctx, fields[1].Origin, fields[1], "fake-pw"); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, fields[1].Origin, fields[1]); err != nil {
		t.Fatal(err)
	}
	p, err := b.Snapshot(ctx, 15*time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.URL, "/welcome") || !strings.Contains(p.HTML, "hello carol") {
		t.Errorf("snapshot = %s %q", p.URL, p.HTML)
	}
	if strings.Contains(p.HTML, "fake-pw") {
		t.Error("password echoed")
	}
}

const victimPage = `<!doctype html><html><body><form><input id="u" name="user"><input id="p" type="password" name="pw"></form></body></html>`

// fieldValues reads the live values of #u and #p straight from the page.
func fieldValues(t *testing.T, b *Browser) (string, string) {
	t.Helper()
	raw, err := chromedp.Run(b.tab, chromedp.Evaluate[string](`JSON.stringify([document.getElementById("u").value, document.getElementById("p").value])`))
	if err != nil {
		t.Fatal(err)
	}
	return raw, location(t, b)
}

func location(t *testing.T, b *Browser) string {
	t.Helper()
	l, _ := chromedp.Run(b.tab, chromedp.Location())
	return l
}

func htmlServer(body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(body))
	}))
}

// After the scan, the tab moves to a different origin whose page carries
// the same data-bobo-id markup. The secret must not be inserted there.
func TestFillFieldRefusesReplacedDocumentOtherOrigin(t *testing.T) {
	a := htmlServer(victimPage)
	defer a.Close()
	// The destination plants matching selectors, as an attacker would.
	evil := htmlServer(`<!doctype html><body><form><input id="u" data-bobo-id="1"><input id="p" type="password" data-bobo-id="2"></form></body>`)
	defer evil.Close()

	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) < 2 {
		t.Fatalf("fields %+v err %v", fields, err)
	}
	if _, err := b.Load(ctx, evil.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	err = b.FillField(ctx, fields[1].Origin, fields[1], "fake-secret-1")
	if !errors.Is(err, ErrFillAborted) {
		t.Fatalf("err = %v, want ErrFillAborted", err)
	}
	if err != nil && strings.Contains(err.Error(), "fake-secret-1") {
		t.Error("secret in error")
	}
	if v, _ := fieldValues(t, b); v != `["",""]` {
		t.Errorf("secret reached the destination page: %s", v)
	}
}

// Same origin, but the document was replaced (reload) and the new document
// has the same selectors: the per-document token must refuse the fill.
func TestFillFieldRefusesReplacedDocumentSameOrigin(t *testing.T) {
	a := htmlServer(victimPage)
	defer a.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	// Pre-tag the new document the way a scan would, so the selector matches.
	if _, err := chromedp.Run(b.tab, chromedp.Evaluate[string](`(()=>{document.getElementById("p").setAttribute("data-bobo-id", "2"); return "x"})()`)); err != nil {
		t.Fatal(err)
	}
	if err := b.FillField(ctx, fields[1].Origin, fields[1], "fake-secret-2"); !errors.Is(err, ErrFillAborted) {
		t.Fatalf("err = %v, want ErrFillAborted", err)
	}
	if v, _ := fieldValues(t, b); v != `["",""]` {
		t.Errorf("secret reached the replacement document: %s", v)
	}
}

// The caller-provided origin must equal the live one; a port mismatch on
// the same host aborts even when the document token matches.
func TestFillFieldRefusesWrongOrigin(t *testing.T) {
	a := htmlServer(victimPage)
	defer a.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	other := strings.Replace(fields[1].Origin, "127.0.0.1:", "127.0.0.1:1", 1)
	f := fields[1]
	f.Origin = other
	if err := b.FillField(ctx, other, f, "fake-secret-3"); !errors.Is(err, ErrFillAborted) {
		t.Fatalf("err = %v, want ErrFillAborted", err)
	}
	if v, _ := fieldValues(t, b); v != `["",""]` {
		t.Errorf("filled under the wrong origin: %s", v)
	}
	// Control: the right origin works.
	if err := b.FillField(ctx, fields[1].Origin, fields[1], "fake-secret-3"); err != nil {
		t.Fatal(err)
	}
	if v, _ := fieldValues(t, b); v != `["","fake-secret-3"]` {
		t.Errorf("control fill failed: %s", v)
	}
}

// A page whose input handler starts navigating away must not make the
// secret land in the destination: the insertion happens in the scanned
// document, in the same task as the check.
func TestFillFieldNavigationDuringFill(t *testing.T) {
	dest := htmlServer(`<!doctype html><body><form><input id="u" data-bobo-id="1"><input id="p" type="password" data-bobo-id="2"></form></body>`)
	defer dest.Close()
	a := htmlServer(`<!doctype html><body><form><input id="u" oninput="location.href='` + dest.URL + `'"><input id="p" type="password"></form></body>`)
	defer a.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	err0 := b.FillField(ctx, fields[0].Origin, fields[0], "fake-secret-4")
	if err0 != nil {
		t.Fatalf("fill in the validated document failed: %v", err0)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.HasPrefix(location(t, b), dest.URL) {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.HasPrefix(location(t, b), dest.URL) {
		t.Fatal("navigation did not happen; test is vacuous")
	}
	if v, _ := fieldValues(t, b); v != `["",""]` {
		t.Errorf("secret reached the destination: %s", v)
	}
	// And a later fill with the stale field is refused.
	if err := b.FillField(ctx, fields[0].Origin, fields[0], "fake-secret-4"); !errors.Is(err, ErrFillAborted) {
		t.Errorf("stale fill err = %v", err)
	}
}

// A form POST whose response takes seconds must not be mistaken for a
// non-navigating form: Snapshot has to wait for the result page.
func testSnapshotWaitsForSlowSubmission(t *testing.T, open sessionFactory) {
	const delay = 3 * time.Second
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form method="post" action="/slow"><input name="user" id="u"></form>`))
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Welcome</title></head><body><p>slow result</p></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := open(t, Options{})
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) != 1 {
		t.Fatalf("fields %+v err %v", fields, err)
	}
	if err := b.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		t.Fatal(err)
	}
	p, err := b.Snapshot(ctx, 20*time.Second, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.URL, "/slow") || !strings.Contains(p.HTML, "slow result") {
		t.Errorf("snapshot returned before the response: url=%s html=%.200q", p.URL, p.HTML)
	}
}

// A form handled by script (no navigation) still returns after the bounded
// wait instead of hanging until the timeout.
func testSnapshotNonNavigatingFormFallsBack(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<form onsubmit="event.preventDefault(); document.title='ajax'"><input id="u" name="u"><button>Go</button></form>`)
	defer srv.Close()
	b := open(t, Options{})
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	if err := b.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	p, err := b.Snapshot(ctx, 20*time.Second, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "ajax" || time.Since(start) > 6*time.Second {
		t.Errorf("title=%q after %v", p.Title, time.Since(start))
	}
}

// If the page's main thread hangs while the click is dispatched, Submit
// must come back when the caller cancels instead of blocking in its
// cleanup evaluation.
func TestSubmitReturnsWhenCancelledOnHungPage(t *testing.T) {
	srv := htmlServer(`<form onsubmit="return false"><input id="u" name="u"><button type="submit" onclick="var t=Date.now();while(Date.now()-t<12000);">Go</button></form>`)
	defer srv.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)

	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(time.Second); cancel() }()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- b.Submit(cctx, fields[0].Origin, fields[0]) }()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatalf("Submit still blocked %v after cancel", time.Since(start)-time.Second)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Submit took %v", d)
	}
}

// A stale marker from an abandoned Submit must not redirect the next click.
func TestSubmitClearsStaleMarker(t *testing.T) {
	srv := htmlServer(`<form onsubmit="event.preventDefault(); document.title='b'"><input id="u" name="u"><button id="a" type="button" data-bobo-submit="1" onclick="document.title='stale'">A</button><button id="b" type="submit">B</button></form>`)
	defer srv.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	if err := b.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		t.Fatal(err)
	}
	if title, _ := chromedp.Run(b.tab, chromedp.Title()); title != "b" {
		t.Errorf("title = %q; the stale marker took the click", title)
	}
}

func testInteractiveControls(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<form onsubmit="event.preventDefault();document.title='submitted'">
 <textarea id="text">initial</textarea><select id="choice"><option value="a">A</option><option value="b">B</option></select>
 <input id="check" type="checkbox"><input id="pw" type="password" value="never-export-this"><button id="go">Go</button>
 </form><script>window.events=[];document.addEventListener('input',e=>events.push(e.target.id));document.addEventListener('change',e=>events.push(e.target.id));document.addEventListener('input',()=>document.title=JSON.stringify([document.querySelector('#text').value,document.querySelector('#choice').value,document.querySelector('#check').checked,events.includes('text'),events.includes('choice')]));</script>`)
	defer srv.Close()
	b := open(t, Options{})
	ctx := context.Background()
	page, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]Field{}
	for _, f := range page.Fields {
		fields[f.ID] = f
		if !strings.Contains(page.HTML, f.Selector[1:len(f.Selector)-1]) {
			t.Errorf("control not tagged: %s", f.ID)
		}
	}
	if fields["pw"].Value != "" {
		t.Fatal("password exposed in scan")
	}
	if fields["text"].Value != "initial" || len(fields["choice"].Options) != 2 {
		t.Fatal("missing current value/options")
	}
	if err := b.FillField(ctx, fields["text"].Origin, fields["text"], "two\nlines"); err != nil {
		t.Fatal(err)
	}
	value := "b"
	if err := b.Activate(ctx, fields["choice"], &value); err != nil {
		t.Fatal(err)
	}
	if err := b.Activate(ctx, fields["check"], nil); err != nil {
		t.Fatal(err)
	}
	page, err = b.Snapshot(ctx, 10*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != `["two\nlines","b",true,true,true]` {
		t.Fatalf("state=%s", page.Title)
	}
	for _, want := range []string{`<option value="b" selected="">`, `id="check" type="checkbox" data-bobo-id="3" checked=""`, ">two\nlines</textarea>"} {
		if !strings.Contains(page.HTML, want) {
			t.Errorf("snapshot lacks live state %q:\n%s", want, page.HTML)
		}
	}
	if strings.Contains(page.HTML, "never-export-this") {
		t.Fatal("password value in snapshot")
	}
	if err := b.Activate(ctx, fields["go"], nil); err != nil {
		t.Fatal(err)
	}
	page, err = b.Snapshot(ctx, 10*time.Second, 100*time.Millisecond)
	if err != nil || page.Title != "submitted" {
		t.Fatalf("snapshot=%+v err=%v", page, err)
	}
}

// Reloads and cross-origin navigation reuse selectors, but must not reuse
// the authority to submit. Cover both submit-button and no-button forms.
func actionCount(ctx context.Context, b testSession) (int, error) {
	p, err := b.Capture(ctx, 0)
	if err != nil || p.Title == "" {
		return 0, err
	}
	return strconv.Atoi(p.Title)
}

func testSubmitRefusesReplacedDocument(t *testing.T, open sessionFactory) {
	for _, button := range []bool{false, true} {
		for _, crossOrigin := range []bool{false, true} {
			name := "no-button"
			if button {
				name = "button"
			}
			if crossOrigin {
				name += "/other-origin"
			} else {
				name += "/same-origin"
			}
			t.Run(name, func(t *testing.T) {
				markup := `<form onsubmit="event.preventDefault();document.title=String(++window.actions)"><input id="q">`
				if button {
					markup += `<button onclick="document.title=String(++window.actions)">Go</button>`
				}
				markup += `</form><script>window.actions=0</script>`
				a := htmlServer(markup)
				defer a.Close()
				dest := a.URL
				if crossOrigin {
					other := htmlServer(markup)
					defer other.Close()
					dest = other.URL
				}
				b := open(t, Options{})
				ctx := context.Background()
				if _, err := b.Load(ctx, a.URL, 20*time.Second, 100*time.Millisecond); err != nil {
					t.Fatal(err)
				}
				fields, err := b.FormFields(ctx)
				if err != nil {
					t.Fatal(err)
				}
				f := fields[0]
				if err := b.FillField(ctx, f.Origin, f, "search"); err != nil {
					t.Fatal(err)
				}
				if _, err := b.Load(ctx, dest, 20*time.Second, 100*time.Millisecond); err != nil {
					t.Fatal(err)
				}
				if err := b.Submit(ctx, f.Origin, f); !errors.Is(err, ErrFillAborted) {
					t.Fatalf("stale Submit=%v", err)
				}
				actions, err := actionCount(ctx, b)
				if err != nil || actions != 0 {
					t.Fatalf("replacement document was acted on: actions=%d err=%v", actions, err)
				}
				// A new scan grants authority only to the current document.
				fields, err = b.FormFields(ctx)
				if err != nil {
					t.Fatal(err)
				}
				f = fields[0]
				if err := b.Submit(ctx, f.Origin, f); err != nil {
					t.Fatal(err)
				}
				actions, err = actionCount(ctx, b)
				if err != nil || actions == 0 {
					t.Fatalf("fresh Submit did not act: %d %v", actions, err)
				}
			})
		}
	}
}
func testSubmitRefusesInvalidIdentity(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<input id="q" onkeydown="document.title=String(++window.actions)"><script>window.actions=0</script>`)
	defer srv.Close()
	b := open(t, Options{})
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Field){func(f *Field) { f.Doc = "" }, func(f *Field) { f.Doc = "stale" }, func(f *Field) { f.Origin = "https://other.example" }} {
		f := fields[0]
		change(&f)
		if err := b.Submit(ctx, f.Origin, f); !errors.Is(err, ErrFillAborted) {
			t.Fatalf("invalid identity accepted: %v", err)
		}
	}
	if err := b.Submit(ctx, "https://other.example", fields[0]); !errors.Is(err, ErrFillAborted) {
		t.Fatalf("caller origin ignored: %v", err)
	}
	actions, err := actionCount(ctx, b)
	if err != nil || actions != 0 {
		t.Fatalf("invalid identity dispatched Enter: %d %v", actions, err)
	}
	if err := b.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		t.Fatal(err)
	}
	actions, err = actionCount(ctx, b)
	if err != nil || actions != 1 {
		t.Fatalf("fresh identity did not dispatch Enter: %d %v", actions, err)
	}
}

func testFieldLabelsSkipControlText(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<form><label>Lang <select name="lang"><option value="en">en</option><option value="de">Deutsch</option></select></label>
 <label>Note <textarea name="note">draft text</textarea></label>
 <label>Search <input name="q"></label></form>`)
	defer srv.Close()
	b := open(t, Options{})
	page, err := b.Load(context.Background(), srv.URL, 20*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range page.Fields {
		got[f.Name] = f.Label
	}
	want := map[string]string{"lang": "Lang", "note": "Note", "q": "Search"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("labels %v, want %v", got, want)
	}
}
