package httpengine_test

// These tests run the same checks against Chrome and the http engine. The
// Chrome half is skipped when no Chrome is installed.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/httpengine"
)

const (
	timeout = 20 * time.Second
	settle  = 100 * time.Millisecond
)

func both(t *testing.T, f func(t *testing.T, open func(engine.Options) engine.Session)) {
	t.Helper()
	for _, name := range []string{"http", "chrome"} {
		t.Run(name, func(t *testing.T) {
			f(t, func(opts engine.Options) engine.Session {
				t.Helper()
				backend := httpengine.Backend()
				if name == "chrome" {
					backend = browser.Backend()
					opts.ExecPath = chrometest.RequirePath(t, browser.FindChrome)
					opts.NoSandbox = os.Getuid() == 0
				}
				s, err := backend.Open(opts)
				if name == "chrome" {
					chrometest.RequireStarted(t, err)
				} else if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(s.Close)
				return s
			})
		})
	}
}

// recorder serves pages by path and keeps what was sent.
type recorder struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func serve(t *testing.T, pages map[string]string) *recorder {
	t.Helper()
	r := &recorder{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body, _ := io.ReadAll(q.Body)
		if q.URL.Path != "/favicon.ico" {
			kind, _, _ := strings.Cut(q.Header.Get("Content-Type"), ";")
			sent := string(body)
			if kind == "multipart/form-data" {
				_, boundary, _ := strings.Cut(q.Header.Get("Content-Type"), "boundary=")
				sent = strings.ReplaceAll(sent, boundary, "BOUNDARY")
			}
			r.mu.Lock()
			r.seen = append(r.seen, strings.TrimSpace(q.Method+" "+q.URL.RequestURI()+" "+kind+" "+sent))
			r.mu.Unlock()
		}
		page, ok := pages[q.URL.Path]
		if !ok {
			page = "<title>done</title><p>done</p>"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *recorder) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.seen) == 0 {
		return ""
	}
	return r.seen[len(r.seen)-1]
}

func load(t *testing.T, s engine.Session, url string) *engine.Page {
	t.Helper()
	p, err := s.LoadWaitFor(context.Background(), url, timeout, settle, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fields(t *testing.T, s engine.Session) []engine.Field {
	t.Helper()
	f, err := s.(engine.Forms).FormFields(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func named(t *testing.T, list []engine.Field, name string) engine.Field {
	t.Helper()
	i := slices.IndexFunc(list, func(f engine.Field) bool { return f.Name == name })
	if i < 0 {
		t.Fatalf("no field %q", name)
	}
	return list[i]
}

const formBody = `<input type="hidden" name="h" value="a&amp;b=c">
<input name="q" value="x y">
<input type="password" name="pw">
<textarea name="t">line one
line two</textarea>
<select name="s"><option value="1">one</option><option value="2" selected>two</option></select>
<select name="m" multiple><option selected>red</option><option>green</option><option selected>blue</option></select>
<input type="checkbox" name="c" checked><input type="checkbox" name="off">
<input type="radio" name="r" value="a" checked><input type="radio" name="r" value="b">
<input name="gone" disabled value="no"><fieldset disabled><input name="set" value="no"></fieldset>
<input value="unnamed"><button type="button" name="plain">plain</button>
<input type="submit" name="first" value="Go">
<button name="second" value="2" formaction="/other" formmethod="post">Other</button>`

func TestSubmissionMatches(t *testing.T) {
	forms := map[string]string{
		"get":       `<form action="/target?old=1">`,
		"post":      `<form action="/target" method="post">`,
		"multipart": `<form action="/target" method="post" enctype="multipart/form-data">`,
		"plain":     `<form action="/target" method="post" enctype="text/plain">`,
		"base":      `<base href="/dir/"><form action="target" method="post">`,
		"latin1":    `<form action="/target" accept-charset="iso-8859-1">`,
	}
	want := map[string]map[string]string{}
	for name, open := range forms {
		for _, how := range []string{"submit", "other"} {
			t.Run(name+"/"+how, func(t *testing.T) {
				got := map[string]string{}
				both(t, func(t *testing.T, newSession func(engine.Options) engine.Session) {
					srv := serve(t, map[string]string{"/": open + formBody + "</form>"})
					s := newSession(engine.Options{})
					load(t, s, srv.URL+"/")
					f := s.(engine.Forms)
					ctx := context.Background()
					q := named(t, fields(t, s), "q")
					if err := f.FillField(ctx, q.Origin, q, "typed é ü *~"); err != nil {
						t.Fatal(err)
					}
					var err error
					if how == "submit" {
						err = f.Submit(ctx, q.Origin, q)
					} else {
						err = f.Activate(ctx, named(t, fields(t, s), "second"), nil)
					}
					if err != nil {
						t.Fatal(err)
					}
					p, err := s.Snapshot(ctx, timeout, settle)
					if err != nil {
						t.Fatal(err)
					}
					if p.Title != "done" || !p.CacheExcluded || !s.Private() {
						t.Errorf("title %q excluded %v", p.Title, p.CacheExcluded)
					}
					got[t.Name()[strings.LastIndexByte(t.Name(), '/')+1:]] = srv.last()
				})
				if got["chrome"] != "" && got["http"] != got["chrome"] {
					t.Errorf("sent\nhttp   %q\nchrome %q", got["http"], got["chrome"])
				}
				if got["http"] == "" {
					t.Error("nothing sent")
				}
				want[name] = got
			})
		}
	}
}

func TestFieldsMatch(t *testing.T) {
	page := `<form><label for="u">Email</label><input id="u" name="user" autocomplete="username" value="secret-user">
<input type="password" name="p" value="secret-pw"><label>Note <textarea name="n">hi</textarea></label>
<input name="token" value="secret-token"><input type="search" name="q" maxlength="12" placeholder="Find" value="v">
<select name="s" aria-label="Pick"><option value="a">A</option><optgroup disabled><option>B</option></optgroup></select>
<input type="file" name="f" accept=".txt" multiple value="x"><input type="hidden" name="h"><button>Send now</button>
<input type="checkbox" name="c" checked><input name="d" style="display: none"></form><input name="loose">`
	got := map[string][]engine.Field{}
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		srv := serve(t, map[string]string{"/": page})
		s := open(engine.Options{})
		p := load(t, s, srv.URL+"/")
		for _, secret := range []string{"secret-pw", "secret-token", "secret-user"} {
			if strings.Contains(p.HTML, secret) {
				t.Errorf("HTML holds %s", secret)
			}
		}
		if !strings.Contains(p.ServedSource, "secret-pw") || !p.ServedCaptured {
			t.Error("served source")
		}
		list := fields(t, s)
		for i := range list {
			list[i].Selector, list[i].Doc, list[i].Origin = "", "", ""
			if len(list[i].Options) == 0 {
				list[i].Options = nil
			}
		}
		got[t.Name()[strings.LastIndexByte(t.Name(), '/')+1:]] = list
	})
	if len(got["chrome"]) == 0 {
		return
	}
	if len(got["http"]) != len(got["chrome"]) {
		t.Fatalf("http %+v\nchrome %+v", got["http"], got["chrome"])
	}
	for i, h := range got["http"] {
		c := got["chrome"][i]
		if !slices.Equal(h.Options, c.Options) {
			t.Errorf("options %+v / %+v", h.Options, c.Options)
		}
		h.Options, c.Options = nil, nil
		if h.MaxLength != c.MaxLength || h.Form != c.Form || h.Type != c.Type || h.Name != c.Name || h.Label != c.Label || h.Value != c.Value ||
			h.Visible != c.Visible || h.Checked != c.Checked || h.Disabled != c.Disabled || h.Autocomplete != c.Autocomplete ||
			h.Accept != c.Accept || h.Multiple != c.Multiple || h.WebkitDirectory != c.WebkitDirectory {
			t.Errorf("field %d\nhttp   %+v\nchrome %+v", i, h, c)
		}
	}
}

func TestFillAborts(t *testing.T) {
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		srv := serve(t, map[string]string{"/": `<form method="post"><input name="q"></form>`, "/next": `<form method="post"><input name="q"></form>`})
		other := serve(t, map[string]string{"/": `<form method="post"><input name="q"></form>`})
		s := open(engine.Options{})
		ctx := context.Background()
		load(t, s, srv.URL+"/")
		old := named(t, fields(t, s), "q")
		f := s.(engine.Forms)
		const secret = "FILL-SECRET-41"
		check := func(err error) {
			t.Helper()
			if !errors.Is(err, engine.ErrFillAborted) || strings.Contains(err.Error(), secret) {
				t.Errorf("err = %v", err)
			}
		}
		check(f.FillField(ctx, other.URL, old, secret))
		for _, url := range []string{srv.URL + "/next", srv.URL + "/", other.URL + "/"} {
			load(t, s, url)
			fields(t, s)
			check(f.FillField(ctx, old.Origin, old, secret))
			check(f.Submit(ctx, old.Origin, old))
			check(f.Activate(ctx, old, nil))
		}
	})
}

func TestWaitForErrors(t *testing.T) {
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		srv := serve(t, map[string]string{"/": `<p class="a">x</p>`})
		s := open(engine.Options{})
		ctx := context.Background()
		if _, err := s.LoadWaitFor(ctx, srv.URL, timeout, settle, "p.a"); err != nil {
			t.Fatal(err)
		}
		var waited *engine.WaitForError
		if _, err := s.LoadFresh(ctx, srv.URL, time.Second, settle, "#none"); !errors.As(err, &waited) {
			t.Errorf("err = %v", err)
		}
		if _, err := s.LoadWaitFor(ctx, srv.URL, timeout, settle, "p["); !errors.Is(err, engine.ErrBadSelector) {
			t.Errorf("err = %v", err)
		}
	})
}

func authHandler(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "alice" || p != "right" {
			w.Header().Set("WWW-Authenticate", `Basic realm="vault"`)
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "<title>denied</title>")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>secret page</title>")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAuth(t *testing.T) {
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		srv := authHandler(t)
		var mu sync.Mutex
		var asked []engine.AuthChallenge
		s := open(engine.Options{Auth: func(_ context.Context, c engine.AuthChallenge) engine.AuthResponse {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, c)
			switch len(asked) {
			case 1:
				return engine.AuthResponse{Username: "alice", Password: "wrong"}
			case 2:
				return engine.AuthResponse{Username: "alice", Password: "right"}
			}
			return engine.AuthResponse{Cancel: true}
		}})
		if p := load(t, s, srv.URL+"/"); p.Title != "secret page" || p.HTTPStatus != 200 || !p.CacheExcluded || !s.Private() {
			t.Errorf("page %q %d", p.Title, p.HTTPStatus)
		}
		load(t, s, srv.URL+"/again") // kept for the origin
		if len(asked) != 2 || asked[0].Origin != srv.URL || asked[0].Realm != "vault" || asked[0].Scheme != "basic" || asked[0].Retry || !asked[1].Retry {
			t.Fatalf("asked %+v", asked)
		}
		// Another origin is asked for itself and gets nothing.
		other := authHandler(t)
		if p := load(t, s, other.URL+"/"); p.HTTPStatus != 401 || len(asked) != 3 || asked[2].Origin != other.URL {
			t.Errorf("other origin: %d %+v", p.HTTPStatus, asked)
		}
	})
}

// A user's development server: the page on one port talks to another.
func TestLocalDevelopment(t *testing.T) {
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		api := serve(t, nil)
		back := serve(t, nil)
		web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/go" {
				http.Redirect(w, r, back.URL+"/landed", http.StatusFound)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<form method="post" action="`+api.URL+`/api"><input name="q" value="1"></form>`)
		}))
		t.Cleanup(web.Close)
		s := open(engine.Options{})
		ctx := context.Background()
		load(t, s, web.URL+"/")
		q := named(t, fields(t, s), "q")
		if err := s.(engine.Forms).Submit(ctx, q.Origin, q); err != nil {
			t.Fatal(err)
		}
		if p, err := s.Snapshot(ctx, timeout, settle); err != nil || p.Title != "done" || !strings.HasPrefix(api.last(), "POST /api") {
			t.Fatal(p, err, api.last())
		}
		load(t, s, web.URL+"/go")
		if !strings.HasPrefix(back.last(), "GET /landed") {
			t.Fatal(back.last())
		}
	})
}

func TestTabsShareCookies(t *testing.T) {
	both(t, func(t *testing.T, open func(engine.Options) engine.Session) {
		var mu sync.Mutex
		var cookie string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			cookie = r.Header.Get("Cookie")
			mu.Unlock()
			if r.URL.Path == "/set" {
				http.SetCookie(w, &http.Cookie{Name: "id", Value: "1"})
			}
		}))
		t.Cleanup(srv.Close)
		s := open(engine.Options{})
		p := load(t, s, srv.URL+"/set")
		for k := range p.ResponseHeaders {
			if strings.EqualFold(k, "Set-Cookie") {
				t.Error("Set-Cookie exposed")
			}
		}
		tab, err := s.(engine.Tabs).NewTab(2)
		if err != nil {
			t.Fatal(err)
		}
		defer tab.Close()
		load(t, tab, srv.URL+"/read")
		mu.Lock()
		defer mu.Unlock()
		if cookie != "id=1" {
			t.Errorf("tab sent %q", cookie)
		}
	})
}
