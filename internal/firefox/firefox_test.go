package firefox

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/idptest"
	_ "github.com/AriT93/bobo/internal/pdf"
)

func openTest(t *testing.T, opts engine.Options) engine.Session {
	t.Helper()
	s, err := Backend().Open(opts)
	if errors.Is(err, bidi.ErrFirefoxMissing) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func loadTest(t *testing.T, s engine.Session, url string) *engine.Page {
	t.Helper()
	p, err := s.LoadWaitFor(t.Context(), url, 15*time.Second, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProfile(t *testing.T) {
	// The snap needs a non-hidden directory under the home directory.
	dir, err := os.MkdirTemp(".", "firefox-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "test", MaxAge: 3600, Path: "/"})
		}
		if _, err := r.Cookie("sid"); err == nil {
			w.Write([]byte("<p>signed in</p>"))
		}
	}))
	defer srv.Close()
	opts := engine.Options{ProfileDir: dir}
	s := openTest(t, opts)
	if !s.Private() {
		t.Fatal("profile should be private")
	}
	loadTest(t, s, srv.URL+"/set")
	owner, err := Backend().CheckProfileInUse(dir)
	if err != nil || owner == nil {
		t.Fatalf("lock: %v %v", owner, err)
	}
	s.Close()
	owner, err = Backend().CheckProfileInUse(dir)
	if err != nil || owner != nil {
		t.Fatalf("after close: %v %v", owner, err)
	}
	s = openTest(t, opts)
	if p := loadTest(t, s, srv.URL); !strings.Contains(p.HTML, "signed in") {
		t.Fatal("lost cookie")
	}
}

func TestLocalAccess(t *testing.T) {
	verify := idptest.Verify()
	defer verify.Close()
	page := idptest.ProbePage(verify.URL)
	defer page.Close()
	events := make(chan engine.Event, 4)
	s := openTest(t, engine.Options{OnEvent: func(e engine.Event) { events <- e }})
	probe := func(want string) {
		t.Helper()
		loadTest(t, s, page.URL)
		if err := s.(engine.Waiter).WaitFor(t.Context(), "#r:not(:empty)", 5*time.Second); err != nil {
			t.Fatal(err)
		}
		p, err := s.Capture(t.Context(), time.Second)
		if err != nil || !strings.Contains(p.HTML, ">"+want+"<") {
			t.Fatalf("probe: %v %v", p, err)
		}
	}
	probe("probe failed")
	select {
	case e := <-events:
		if e.Kind != engine.EventLocalAccess || e.URL != page.URL {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("no local access event")
	}
	if err := s.(engine.LocalAccess).AllowLocalAccess(page.URL); err != nil {
		t.Fatal(err)
	}
	probe("probe OK")
}

func TestDocuments(t *testing.T) {
	var book, picture bytes.Buffer
	z := zip.NewWriter(&book)
	for name, data := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf":               `<package><metadata><title>Waves</title></metadata><manifest><item id="a" href="a.xhtml"/></manifest><spine><itemref idref="a"/></spine></package>`,
		"a.xhtml":                `<html><body><p>Blue water</p></body></html>`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile(filepath.Join("..", "pdf", "testdata", "sample.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/book.epub":
			w.Header().Set("Content-Type", "application/epub+zip")
			w.Header().Set("Content-Disposition", "attachment")
			w.Write(book.Bytes())
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture.Bytes())
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			w.Write(pdf)
		case "/unknown":
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("unknown"))
		}
	}))
	defer srv.Close()
	s := openTest(t, engine.Options{})
	for _, tc := range []struct {
		path string
		kind docs.Kind
	}{{"/book.epub", docs.EPUB}, {"/image", docs.Image}, {"/pdf", docs.PDF}} {
		t.Run(tc.path, func(t *testing.T) {
			p := loadTest(t, s, srv.URL+tc.path)
			if p.Doc.Kind != tc.kind || p.HTTPStatus != 200 || p.HTML == "" {
				t.Errorf("kind=%v status=%d", p.Doc.Kind, p.HTTPStatus)
			}
		})
	}
	if _, err := s.LoadWaitFor(context.Background(), srv.URL+"/unknown", 10*time.Second, 0, ""); !errors.Is(err, errDownload) {
		t.Fatalf("download: %v", err)
	}
}
