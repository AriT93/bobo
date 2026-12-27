package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/boboengine"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/firefox"
)

func testBorrowLogin(t *testing.T, helper string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "yes", HttpOnly: true, Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "saved", Value: "yes", MaxAge: 3600, Path: "/"})
			fmt.Fprint(w, `<script>localStorage.setItem("ready","yes")</script>`)
			return
		}
		_, session := r.Cookie("session")
		_, saved := r.Cookie("saved")
		fmt.Fprintf(w, `<script>document.title=[%t,%t,localStorage.getItem("ready")||"empty",document.cookie.includes("session")].join(" ")</script>`, session == nil, saved == nil)
	}))
	defer srv.Close()
	for _, browser := range []engine.Backend{Backend(), firefox.Backend()} {
		t.Run(browser.Name, func(t *testing.T) {
			var path string
			if browser.Name == "firefox" {
				var err error
				path, err = bidi.FindFirefox()
				if err != nil {
					t.Skip(err)
				}
			} else {
				path = testChrome(t)
			}
			base, err := os.MkdirTemp(".", "login-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			base, err = filepath.Abs(base)
			if err != nil {
				t.Fatal(err)
			}
			opts := Options{Version: "test", ExecPath: helper, LoginBrowser: path, ProfileDir: filepath.Join(base, "bobo-profile"), NoSandbox: currentUID() == 0}
			var report string
			opts.LoginReport = func(s string) { report = s }
			for _, abort := range []bool{true, false} {
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				opts.LoginCapture = &engine.LoginCapture{Headless: true, Finish: func(login ipc.Login) bool {
					if len(login.Cookies) < 2 || len(login.Storage) == 0 {
						return false
					}
					if abort {
						cancel()
					}
					return true
				}}
				err := boboengine.BorrowLogin(ctx, opts, srv.URL+"/login", browser, base)
				if abort && !errors.Is(err, context.Canceled) || !abort && err != nil {
					t.Fatalf("sign-in: %v", err)
				}
				entries, err := os.ReadDir(filepath.Join(base, "sign-in"))
				if err != nil || len(entries) != 1 || entries[0].Name() != "lock" {
					t.Fatal("temporary profile left behind")
				}
				s, err := boboengine.Backend().Open(opts)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := s.LoadWaitFor(t.Context(), srv.URL, loginTimeout, 0, "")
				s.Close()
				want := "true true yes false"
				if abort {
					want = "false false empty false"
				}
				if err != nil || doc.Title != want {
					t.Fatalf("sign-in result on cancel=%v: %v", abort, err)
				}
			}
			if report != "signed in: 2 cookies for 1 site" {
				t.Fatal(report)
			}
			s, err := boboengine.Backend().Open(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			doc, err := s.LoadWaitFor(t.Context(), srv.URL, loginTimeout, 0, "")
			if err != nil || doc.Title != "false true yes false" {
				t.Fatal("wrong session lifetime")
			}
		})
	}
}
