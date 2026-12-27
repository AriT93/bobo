package fetch

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/url"
)

func parse(t testing.TB, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

type snapshot struct {
	cookies []StoredCookie
	calls   int
}

func (s *snapshot) Load() ([]StoredCookie, error) { s.calls++; return s.cookies, nil }
func (s *snapshot) Save(c []StoredCookie) error   { s.calls++; s.cookies = c; return nil }

func TestCookies(t *testing.T) {
	// RFC 6265 section 3.1
	u := parse(t, "https://www.example.com/account/page")
	store := new(snapshot)
	j, _ := NewJar(store, false)
	ctx := CookieContext{TopLevelSite: Site(u), Method: "GET"}
	now := time.Now()
	j.now = func() time.Time { return now }
	if err := j.SetCookies(u, []string{"SID=31d4d96e407aad42; Path=/; Secure; HttpOnly", "lang=en-US; Path=/; Domain=example.com", "deep=1; Max-Age=10", "__Host-id=1; Secure; Path=/", "__Secure-id=1; Secure", "strict=yes; SameSite=Strict; Path=/", "part=1; Secure; SameSite=None; Partitioned; Path=/"}, ctx); err != nil {
		t.Fatal(err)
	}
	j.SetDocumentCookie(u, "SID=bad; Path=/", ctx)
	j.SetDocumentCookie(u, "bad=1; HttpOnly", ctx)
	if got := j.DocumentCookie(u, ctx); got != "deep=1; __Secure-id=1; lang=en-US; __Host-id=1; strict=yes; part=1" {
		t.Fatal(got)
	}
	if got := j.CookieHeader(parse(t, "https://sub.example.com/"), ctx); got != "lang=en-US" {
		t.Fatal(got)
	}
	if got := j.CookieHeader(parse(t, "https://www.example.com/accounting"), ctx); strings.Contains(got, "deep=") {
		t.Fatal(got)
	}
	foreign := CookieContext{TopLevelSite: "https://other.test", CrossSite: true, Method: "GET"}
	if got := j.CookieHeader(u, foreign); got != "" {
		t.Fatal(got)
	}
	foreign.Navigation = true
	if got := j.CookieHeader(u, foreign); !strings.Contains(got, "SID=") || strings.Contains(got, "strict=") {
		t.Fatal(got)
	}
	foreign.Method = "POST"
	if got := j.CookieHeader(u, foreign); got != "" {
		t.Fatal(got)
	}
	if len(store.cookies) != 1 {
		t.Fatal("session persisted")
	}
	saved, _ := NewJar(store, false)
	if saved.CookieHeader(u, ctx) != "deep=1" {
		t.Fatal("reload")
	}
	now = now.Add(11 * time.Second)
	if strings.Contains(j.CookieHeader(u, ctx), "deep=") {
		t.Fatal("expiry")
	}
	j.SetCookies(u, []string{"lang=; Max-Age=0; Path=/; Domain=example.com"}, ctx)
	if strings.Contains(j.CookieHeader(u, ctx), "lang=") {
		t.Fatal("delete")
	}
}

func TestCookieLimits(t *testing.T) {
	store := new(snapshot)
	j, _ := NewJar(store, true)
	u := parse(t, "https://www.example.co.uk/")
	ctx := CookieContext{TopLevelSite: Site(u)}
	j.SetCookies(u, []string{"a=1; Domain=co.uk", "b=2; Domain=example.com", "__Host-a=1; Secure; Domain=www.example.co.uk; Path=/", "__host-b=2; Secure", "__Secure-a=1", "p=1; Partitioned", "n=1; SameSite=None", "z=" + strings.Repeat("x", 4096)}, ctx)
	if got := j.CookieHeader(u, ctx); got != "" {
		t.Fatal(got)
	}
	j.SetCookies(u, []string{"a=1; Secure"}, ctx)
	plain := parse(t, "http://www.example.co.uk/")
	j.SetCookies(plain, []string{"a=2", "b=1; Secure"}, CookieContext{})
	if j.CookieHeader(plain, CookieContext{}) != "" || j.CookieHeader(u, ctx) != "a=1" {
		t.Fatal("secure overwrite")
	}
	for i := range 190 {
		j.SetDocumentCookie(u, fmt.Sprintf("c%d=1", i), ctx)
	}
	if len(j.cookies) != 180 || store.calls != 0 {
		t.Fatal("limits or private storage")
	}
}

func TestCookieAttributes(t *testing.T) {
	u := parse(t, "https://example.com/")
	j, _ := NewJar(nil, true)
	ctx := CookieContext{TopLevelSite: Site(u)}
	j.SetCookies(u, []string{"a=1; Expires=Wed, 09 Jun 2021 10:18:14 GMT", "b=2; Expires=09-Jun-21 10:18:14 GMT", "c=3; Max-Age=999999999999999999999", "hidden=1; HttpOnly = yes", "__Host-bad=1; Domain = example.com; Secure; Path=/", "token", "__Secure-bad"}, ctx)
	if got := j.DocumentCookie(u, ctx); got != "c=3; token" {
		t.Fatal(got)
	}
	if got := j.CookieHeader(u, ctx); got != "c=3; hidden=1; token" {
		t.Fatal(got)
	}
}

func FuzzSetCookie(f *testing.F) {
	f.Add("sid=123; Secure; HttpOnly; Path=/")
	f.Fuzz(func(t *testing.T, s string) {
		j, _ := NewJar(nil, false)
		u := parse(t, "https://example.org/a")
		j.SetCookies(u, []string{s}, CookieContext{})
		j.DocumentCookie(u, CookieContext{})
	})
}
