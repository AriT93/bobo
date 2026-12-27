package firefox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

func TestVisibleLogin(t *testing.T) {
	if os.Getenv("BOBO_TEST_VISIBLE_LOGIN") != "1" {
		t.Skip("requires a desktop or virtual display")
	}
	dir, err := os.MkdirTemp(".", "firefox-login-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("signed"); err == nil {
			w.Write([]byte("<p>signed in</p>"))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "signed", Value: "yes", MaxAge: 3600})
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<script>setTimeout(()=>window.close(),300)</script>`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := Backend().VisibleLogin(ctx, engine.Options{ProfileDir: dir}, srv.URL); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, engine.Options{ProfileDir: dir})
	if p := loadTest(t, s, srv.URL); !strings.Contains(p.HTML, "signed in") {
		t.Fatal("lost sign-in cookie")
	}
}
