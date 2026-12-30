package broker

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
)

// A form that is too long for an event arrives whole. One above the limit
// fails when it is opened.
func TestLargeForm(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "text/plain")
			if len(b) > 1<<20 {
				io.WriteString(w, "whole")
			}
			return
		}
		io.WriteString(w, `<!doctype html><form method=post enctype=text/plain action=/target><textarea name=x></textarea></form>`)
	}))
	defer s.Close()
	b, _ := newBroker(t, "content", Limits{})
	nav := make(chan ipc.Navigation, 2)
	b.config.OnNavigate = func(_, _ *Page, n ipc.Navigation) { nav <- n }
	p := open(t, b, s.URL)
	settle(t, p, time.Minute)
	submit := `document.querySelector("textarea").value = "x".repeat(SIZE); document.querySelector("form").requestSubmit(); 1`
	want(t, p, "const size = 1 << 20; "+replaceSize(submit, "size"), "1")
	next := func() ipc.Navigation {
		select {
		case n := <-nav:
			return n
		default: // it comes before the answer of the script
			t.Fatal("no navigation")
			return ipc.Navigation{}
		}
	}
	n := next()
	if len(n.Body) != 1<<20+4 || n.TooLarge {
		t.Fatal(len(n.Body), n.TooLarge)
	}
	if _, err := b.open(t.Context(), p, n); err != nil {
		t.Fatal(err)
	}
	want(t, p, replaceSize(submit, "17 << 20"), "1")
	n = next()
	if len(n.Body) != 0 || !n.TooLarge {
		t.Fatal(len(n.Body), n.TooLarge)
	}
	if _, err := b.open(t.Context(), p, n); code(err) != ipc.CodeTooLarge {
		t.Fatal(err)
	}
}

func replaceSize(src, size string) string {
	return string(bytes.Replace([]byte(src), []byte("SIZE"), []byte(size), 1))
}

func TestHostileForm(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer s.Close()
	for _, mode := range []string{"h-files-claim", "h-files-ask", "h-form-inline", "h-form-two", "h-form-toolarge", "h-form-get"} {
		t.Run(mode, func(t *testing.T) {
			b, _ := newBroker(t, mode, Limits{})
			b.config.OnNavigate = func(_, _ *Page, _ ipc.Navigation) { t.Error("a navigation arrived") }
			p, err := b.Open(t.Context(), s.URL)
			if err != nil {
				if code(err) != ipc.CodeProtocol {
					t.Fatal(err)
				}
				return
			}
			gone(t, p, ipc.CodeProtocol)
		})
	}
}

func formPage(t testing.TB, got *ipc.Navigation) *Page {
	u, err := url.Parse("https://page.example/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &Broker{config: Config{OnNavigate: func(_, _ *Page, n ipc.Navigation) { *got = n }}}
	p := &Page{b: b, url: u, origin: u.Origin()}
	p.frame = b.newGroup().add(nil, nil)
	p.frame.doc = p
	return p
}

func TestPostNavigationSize(t *testing.T) {
	const params = `{"url":"/t","method":"POST","content_type":"text/plain"}`
	var got ipc.Navigation
	p := formPage(t, &got)
	if err := p.postNavigation(json.RawMessage(params), bytes.NewReader(make([]byte, ipc.MaxFormBody))); err != nil {
		t.Fatal(err)
	}
	if len(got.Body) != ipc.MaxFormBody || got.URL != "https://page.example/t" {
		t.Fatal(len(got.Body), got.URL)
	}
	got = ipc.Navigation{}
	if p.postNavigation(json.RawMessage(params), bytes.NewReader(make([]byte, ipc.MaxFormBody+1))) == nil || got.URL != "" {
		t.Fatal("a body above the limit")
	}
}

// FuzzPostNavigation decodes what a content process says about a large form.
func FuzzPostNavigation(f *testing.F) {
	f.Add([]byte(`{"url":"/x","method":"POST","content_type":"text/plain"}`), []byte("a=1"))
	f.Add([]byte(`{"url":"file:///etc/passwd","method":"POST","content_type":"text/plain","body":"eA=="}`), []byte{})
	f.Add([]byte(`{"url":"/x","method":"GET","too_large":true}`), []byte{})
	f.Fuzz(func(t *testing.T, params, body []byte) {
		var got ipc.Navigation
		p := formPage(t, &got)
		if p.postNavigation(params, bytes.NewReader(body)) != nil || got.URL == "" {
			return
		}
		if got.Method != "POST" || got.TooLarge || !bytes.Equal(got.Body, body) || !formType.MatchString(got.ContentType) {
			t.Errorf("%+v", got)
		}
		if u, err := url.Parse(got.URL, nil); err != nil || u.Protocol() != "http:" && u.Protocol() != "https:" {
			t.Errorf("address %q", got.URL)
		}
	})
}
