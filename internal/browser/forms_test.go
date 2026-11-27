package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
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

func newTestBrowser(t *testing.T) *Browser {
	t.Helper()
	path := FindChrome()
	if path == "" {
		if p, err := exec.LookPath("google-chrome"); err == nil {
			path = p
		}
	}
	if path == "" {
		t.Skip("no Chrome/Chromium available")
	}
	b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0})
	if err != nil {
		t.Skipf("cannot start Chrome: %v", err)
	}
	t.Cleanup(b.Close)
	return b
}

func TestFormFieldsFillSubmit(t *testing.T) {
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

	b := newTestBrowser(t)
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

	if err := b.FillField(ctx, user.Selector, "first@example.test"); err != nil {
		t.Fatal(err)
	}
	// Refill replaces rather than appends.
	if err := b.FillField(ctx, user.Selector, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := b.FillField(ctx, pass.Selector, "fake-pw-123"); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, pass.Selector); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		title, _ := chromedp.Run(b.tab, chromedp.Title())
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
	if err := b.FillField(ctx, q.Selector, "hi"); err != nil {
		t.Fatal(err)
	}
	mu.Unlock()
	if err := b.Submit(ctx, q.Selector); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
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

func TestSnapshotAfterSubmitNavigation(t *testing.T) {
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

	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) != 2 {
		t.Fatalf("fields %+v err %v", fields, err)
	}
	if err := b.FillField(ctx, fields[0].Selector, "carol"); err != nil {
		t.Fatal(err)
	}
	if err := b.FillField(ctx, fields[1].Selector, "fake-pw"); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, fields[1].Selector); err != nil {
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
