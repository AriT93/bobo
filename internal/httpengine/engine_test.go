package httpengine

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

const wait = 10 * time.Second

// site serves handlers by path; other paths are a short page.
type site struct {
	*httptest.Server
	mu   sync.Mutex
	hits []string
}

func newSite(t *testing.T, routes map[string]http.HandlerFunc) *site {
	t.Helper()
	s := &site{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits = append(s.hits, r.Method+" "+r.URL.RequestURI())
		s.mu.Unlock()
		if h := routes[r.URL.Path]; h != nil {
			h(w, r)
			return
		}
		body(w, "<title>done</title>")
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.hits)
}

func body(w http.ResponseWriter, markup string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, markup)
}

func page(markup string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { body(w, markup) }
}

func redirect(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }
}

func open(t *testing.T, opts engine.Options) *Session {
	t.Helper()
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, s *Session, url string) *engine.Page {
	t.Helper()
	p, err := s.LoadWaitFor(context.Background(), url, wait, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// publicInternet sends requests for the public address 8.8.8.8 to handler,
// through a proxy, so that its pages count as public.
func publicInternet(t *testing.T, s *Session, routes map[string]http.HandlerFunc) {
	t.Helper()
	proxy := newSite(t, routes)
	u, err := neturl.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.sh.proxy = func(r *http.Request) (*neturl.URL, error) {
		if r.URL.Hostname() == "8.8.8.8" {
			return u, nil
		}
		return nil, nil
	}
}

func send(t *testing.T, s *Session) (*engine.Page, error) {
	t.Helper()
	ctx := context.Background()
	fields, err := s.FormFields(ctx)
	if err != nil || len(fields) == 0 {
		t.Fatal(fields, err)
	}
	if err := s.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		return nil, err
	}
	return s.Snapshot(ctx, wait, 0)
}

func TestPublicPagesDoNotReachThisComputer(t *testing.T) {
	local := newSite(t, nil)
	var events []engine.Event
	s := open(t, engine.Options{OnEvent: func(e engine.Event) { events = append(events, e) }})
	publicInternet(t, s, map[string]http.HandlerFunc{
		"/form":    page(`<form method="post" action="` + local.URL + `/x"><input name="q" value="FORM-TEXT"></form>`),
		"/get":     page(`<form action="` + local.URL + `/x"><input name="q" value="FORM-TEXT"></form>`),
		"/refresh": page(`<title>stay</title><meta http-equiv="refresh" content="0; url=` + local.URL + `/x">`),
		"/go":      redirect(local.URL + "/x"),
	})
	ctx := context.Background()
	for _, path := range []string{"/form", "/get"} {
		get(t, s, "http://8.8.8.8"+path)
		if _, err := send(t, s); err == nil || !strings.Contains(err.Error(), "may not reach") || strings.Contains(err.Error(), "FORM-TEXT") {
			t.Errorf("%s: err = %v", path, err)
		}
	}
	if p := get(t, s, "http://8.8.8.8/refresh"); p.Title != "stay" {
		t.Error("refresh reached", p.Title)
	}
	if _, err := s.LoadWaitFor(ctx, "http://8.8.8.8/go", wait, 0, ""); err == nil {
		t.Error("redirect reached")
	}
	if local.count() != 0 {
		t.Fatal("local server hit", local.hits)
	}
	if len(events) != 1 || events[0].Kind != engine.EventLocalAccess || events[0].URL != "http://8.8.8.8" || events[0].TabID != 1 {
		t.Errorf("events %+v", events)
	}
	// The user can open it, and can grant the origin.
	get(t, s, local.URL+"/typed")
	if err := s.AllowLocalAccess("http://8.8.8.8"); err != nil {
		t.Fatal(err)
	}
	if p := get(t, s, "http://8.8.8.8/go"); p.Title != "done" {
		t.Error("grant", p.Title)
	}
}

func TestAllowlist(t *testing.T) {
	local := newSite(t, nil)
	s := open(t, engine.Options{LocalAccess: []string{"http://8.8.8.8"}})
	publicInternet(t, s, map[string]http.HandlerFunc{"/go": redirect(local.URL)})
	get(t, s, "http://8.8.8.8/go")
	if local.count() != 1 {
		t.Fatal("allowlisted origin blocked")
	}
}

func TestPagesDoNotOpenFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret.html")
	if err := os.WriteFile(file, []byte("<title>file</title><p>FILE-SECRET</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := (&neturl.URL{Scheme: "file", Path: filepath.ToSlash(file)}).String()
	srv := newSite(t, map[string]http.HandlerFunc{
		"/go":      redirect(fileURL),
		"/refresh": page(`<title>stay</title><meta http-equiv="refresh" content="0;url=` + fileURL + `">`),
		"/form":    page(`<title>stay</title><base href="` + fileURL + `"><form action="` + fileURL + `"><input name="q"></form>`),
	})
	s := open(t, engine.Options{})
	if p := get(t, s, fileURL); p.Title != "file" || p.HTTPStatus != 0 {
		t.Fatal("typed file", p.Title)
	}
	if _, err := s.LoadWaitFor(context.Background(), srv.URL+"/go", wait, 0, ""); err == nil {
		t.Error("redirect to a file")
	}
	if p := get(t, s, srv.URL+"/refresh"); p.Title != "stay" {
		t.Error("refresh", p.Title)
	}
	get(t, s, srv.URL+"/form")
	if p, err := send(t, s); err != nil || p.Title != "stay" {
		t.Error("form to a file", p, err)
	}
}

func TestMetaRefreshAndBase(t *testing.T) {
	srv := newSite(t, map[string]http.HandlerFunc{
		"/a":          page(`<meta http-equiv="Refresh" content="0; URL='/b'">`),
		"/b":          page(`<base href="/dir/"><noscript><meta http-equiv="refresh" content="1;url=c"></noscript>`),
		"/dir/c":      page(`<title>end</title>`),
		"/later":      page(`<title>later</title><meta http-equiv="refresh" content="600;url=/dir/c">`),
		"/self":       page(`<title>self</title><meta http-equiv="refresh" content="1">`),
		"/loop":       page(`<title>loop</title><meta http-equiv="refresh" content="0;url=/loop2">`),
		"/loop2":      page(`<title>loop2</title><meta http-equiv="refresh" content="0;url=/loop">`),
		"/script-url": page(`<title>js</title><meta http-equiv="refresh" content="0;url=javascript:alert(1)">`),
		"/header": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Refresh", "0; url=/dir/c")
			body(w, "header")
		},
	})
	s := open(t, engine.Options{})
	for path, want := range map[string]string{"/a": "end", "/later": "later", "/self": "self", "/script-url": "js", "/header": "end"} {
		if p := get(t, s, srv.URL+path); p.Title != want {
			t.Errorf("%s: %q", path, p.Title)
		}
	}
	before := srv.count()
	get(t, s, srv.URL+"/loop")
	if n := srv.count() - before; n != maxRefresh+1 {
		t.Errorf("loop made %d requests", n)
	}
}

func TestNoscriptAndCharset(t *testing.T) {
	latin := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<meta charset=iso-8859-1><title>caf\xe9</title><form accept-charset=\"\"><input name=q></form>")
	}
	srv := newSite(t, map[string]http.HandlerFunc{
		"/":      page(`<head><noscript><link rel="x"></noscript></head><noscript><p>shown <a href="/n">link</a></p></noscript>`),
		"/latin": latin,
	})
	s := open(t, engine.Options{})
	p := get(t, s, srv.URL)
	if strings.Contains(p.HTML, "<noscript") || !strings.Contains(p.HTML, `<p>shown <a href="/n">link</a></p>`) || !p.Settled {
		t.Error(p.HTML)
	}
	if _, err := s.LoadWaitFor(context.Background(), srv.URL, wait, 0, "p a"); err != nil {
		t.Error(err)
	}
	if p := get(t, s, srv.URL+"/latin"); p.Title != "café" || !strings.Contains(p.ServedSource, "café") {
		t.Error("charset", p.Title)
	}
	ctx := context.Background()
	f, _ := s.FormFields(ctx)
	if err := s.FillField(ctx, f[0].Origin, f[0], "é€☃"); err != nil {
		t.Fatal(err)
	}
	if _, err := send(t, s); err != nil {
		t.Fatal(err)
	}
	if got := srv.hits[len(srv.hits)-1]; got != "GET /latin?q=%E9%80%26%239731%3B" {
		t.Error("form charset", got)
	}
}

func TestContentTypes(t *testing.T) {
	as := func(media, text string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", media)
			io.WriteString(w, text)
		}
	}
	srv := newSite(t, map[string]http.HandlerFunc{
		"/j":    as("application/json", `{"a":"<b>"}`),
		"/r.md": as("text/plain", "# Heading\n"),
		"/bin":  as("application/octet-stream", "\x00\x01"),
	})
	s := open(t, engine.Options{})
	if p := get(t, s, srv.URL+"/j"); !strings.Contains(p.HTML, "{&#34;a&#34;:&#34;&lt;b&gt;&#34;}") {
		t.Error(p.HTML)
	}
	if p := get(t, s, srv.URL+"/r.md"); !strings.Contains(p.HTML, "Heading</h1>") || p.Doc.Source == "" || !p.ServedCaptured {
		t.Error(p.HTML)
	}
	if _, err := s.LoadWaitFor(context.Background(), srv.URL+"/bin", wait, 0, ""); err == nil {
		t.Error("binary shown")
	}
}

func TestScriptBuilt(t *testing.T) {
	long := strings.Repeat("words ", 200)
	for markup, want := range map[string]bool{
		`<div id="root"></div><script src="a.js"></script>`:                     true,
		`<body><noscript>Please enable JavaScript.</noscript><script></script>`: true,
		`<p>A short page.</p>`:                                                            false,
		`<p>A short page.</p><script></script>`:                                           false,
		`<div id="app"><p>` + long + `</p></div><script></script>`:                        false,
		`<article>` + long + `</article><noscript>JavaScript</noscript><script></script>`: false,
	} {
		srv := newSite(t, map[string]http.HandlerFunc{"/": page(markup)})
		if p := get(t, open(t, engine.Options{}), srv.URL); p.NeedsScript != want {
			t.Errorf("%.60s: %v", markup, p.NeedsScript)
		}
	}
}

func TestControls(t *testing.T) {
	srv := newSite(t, map[string]http.HandlerFunc{"/": page(`<form>
<input type="checkbox" name="c"><input type="radio" name="r" value="1" checked><input type="radio" name="r" value="2">
<select name="s"><option>a</option><option>b</option></select><input name="q" value="start" maxlength="4">
<input type="reset"><input name="need" required></form>
<input name="x" data-bobo-id="1">`)})
	s := open(t, engine.Options{})
	get(t, s, srv.URL)
	ctx := context.Background()
	field := func(sel func(engine.Field) bool) engine.Field {
		list, _ := s.FormFields(ctx)
		return list[slices.IndexFunc(list, sel)]
	}
	named := func(name string) engine.Field { return field(func(f engine.Field) bool { return f.Name == name }) }
	second := func() engine.Field {
		return field(func(f engine.Field) bool { return f.Type == "radio" && !f.Checked })
	}
	b := "b"
	for _, err := range []error{
		s.Activate(ctx, named("c"), nil),
		s.Activate(ctx, second(), nil),
		s.Activate(ctx, named("s"), &b),
		s.FillField(ctx, named("q").Origin, named("q"), "longer"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	p, _ := s.Capture(ctx, 0)
	if !named("c").Checked || named("s").Value != "b" || named("q").Value != "long" || second().Selector != p.Fields[1].Selector ||
		!strings.Contains(p.HTML, `value="long"`) || !strings.Contains(p.HTML, `<option selected="">b`) {
		t.Errorf("%+v\n%s", p.Fields, p.HTML)
	}
	// A page's own data-bobo-id cannot redirect a fill.
	x := named("x")
	if x.Selector == named("c").Selector || s.FillField(ctx, x.Origin, x, "y") != nil || named("x").Value != "y" {
		t.Error("selector", x.Selector)
	}
	// A required field left empty stops the submission.
	before := srv.count()
	if _, err := send(t, s); err != nil || srv.count() != before {
		t.Error("sent without a required value", err)
	}
	if err := s.Activate(ctx, field(func(f engine.Field) bool { return f.Type == "reset" }), nil); err != nil {
		t.Fatal(err)
	}
	if named("c").Checked || named("s").Value != "a" || named("q").Value != "start" {
		t.Error("reset")
	}
}

func TestAuthStaysWithItsOrigin(t *testing.T) {
	var mu sync.Mutex
	var leaked string
	other := newSite(t, map[string]http.HandlerFunc{"/": func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		leaked += r.Header.Get("Authorization")
		mu.Unlock()
	}})
	srv := newSite(t, map[string]http.HandlerFunc{"/": func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := r.BasicAuth(); !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
			w.WriteHeader(401)
			return
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}})
	s := open(t, engine.Options{})
	withInfo := strings.Replace(srv.URL, "://", "://alice:p%40ss@", 1)
	p := get(t, s, withInfo)
	if leaked != "" || strings.Contains(p.URL, "alice") || !s.Private() || !p.CacheExcluded {
		t.Error("leaked", leaked, p.URL)
	}
}

func TestProfile(t *testing.T) {
	srv := newSite(t, map[string]http.HandlerFunc{
		"/set": func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "keep", Value: "1", MaxAge: 3600})
		},
		"/read": func(w http.ResponseWriter, r *http.Request) { body(w, "<title>"+r.Header.Get("Cookie")+"</title>") },
	})
	dir := filepath.Join(t.TempDir(), "p")
	got, err := ResolveProfile(dir)
	if err != nil || got != dir {
		t.Fatal(got, err)
	}
	s := open(t, engine.Options{ProfileDir: dir})
	get(t, s, srv.URL+"/set")
	if !s.Private() {
		t.Error("profile session is not private")
	}
	for _, name := range []string{"", marker, cookieFile, lockFile} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o600)
		if name == "" {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: mode %v", name, info.Mode().Perm())
		}
	}
	if owner, err := CheckProfileInUse(dir); err != nil || owner == nil || owner.PID != os.Getpid() {
		t.Error("owner", owner, err)
	}
	if _, err := New(engine.Options{ProfileDir: dir}); err == nil {
		t.Error("opened twice")
	}
	s.Close()
	if owner, err := CheckProfileInUse(dir); err != nil || owner != nil {
		t.Error("still locked", owner, err)
	}
	again := open(t, engine.Options{ProfileDir: dir})
	if p := get(t, again, srv.URL+"/read"); p.Title != "keep=1" {
		t.Error("cookie", p.Title)
	}

	chrome := t.TempDir()
	if err := os.WriteFile(filepath.Join(chrome, "Local State"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveProfile(chrome); err == nil {
		t.Error("took another engine's directory")
	}
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	if dir, err := ResolveProfile("default"); err != nil || dir != filepath.Join(state, "bobo", "http-profile") {
		t.Error("default", dir, err)
	}
}

func TestCancelAndTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := newSite(t, map[string]http.HandlerFunc{"/slow": func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}})
	defer close(release)
	s := open(t, engine.Options{})
	get(t, s, srv.URL+"/before")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := s.LoadWaitFor(ctx, srv.URL+"/slow", wait, 0, ""); err != context.DeadlineExceeded {
		t.Error(err)
	}
	if u, _ := s.CurrentURL(context.Background()); u != srv.URL+"/before" {
		t.Error("a cancelled load replaced the page", u)
	}
	if _, err := s.LoadWaitFor(context.Background(), srv.URL+"/slow?q=QUERY", 100*time.Millisecond, 0, ""); err == nil || strings.Contains(err.Error(), "QUERY") {
		t.Error(err)
	}
}

func TestHostile(t *testing.T) {
	srv := newSite(t, map[string]http.HandlerFunc{
		"/deep": page(strings.Repeat("<div><noscript>", 20000) + "x"),
		"/loop": redirect("/loop"),
	})
	s := open(t, engine.Options{})
	ctx := context.Background()
	// Deep nesting may be refused by the parser, but must not crash.
	_, _ = s.LoadWaitFor(ctx, srv.URL+"/deep", wait, 0, "")
	for _, url := range []string{srv.URL + "/loop", "javascript:alert(1)", "chrome://settings", "http://[", "file:///"} {
		if _, err := s.LoadWaitFor(ctx, url, wait, 0, ""); err == nil {
			t.Error("loaded", url)
		}
	}
}
