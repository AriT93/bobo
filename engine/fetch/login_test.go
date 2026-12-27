package fetch

import (
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

func TestLoginCookies(t *testing.T) {
	store := &snapshot{}
	jar, err := NewJar(store, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := CookieContext{}
	u := parse(t, "https://app.example.com/")
	other := parse(t, "https://other.test/")
	jar.SetCookies(other, []string{"keep=1; Max-Age=3600"}, ctx)
	jar.SetCookies(u, []string{"old=1; Max-Age=3600"}, ctx)
	cookies, result := jar.LoginSnapshot(ipc.Login{Cookies: []ipc.LoginCookie{
		{Name: "old", Value: "2", Domain: "app.example.com", HostOnly: true, Path: "/", HTTPOnly: true},
		{Name: "good", Value: "1", Domain: "example.com", Path: "/", Expiry: time.Now().Add(time.Hour).Unix()},
		{Name: "part", Value: "1", Domain: "example.com", Path: "/", Secure: true, Partition: "https://other.test"},
		{Name: "bad", Value: "1", Domain: "com", Path: "/"},
		{Name: "__Host-bad", Value: "1", Domain: "example.com", Path: "/", Secure: true},
		{Name: "__Secure-bad", Value: "1", Domain: "example.com", Path: "/"},
		{Name: "bad", Value: "1", Domain: "example.com", Path: "/", SameSite: "None"},
		{Name: "bad", Value: strings.Repeat("x", 4096), Domain: "example.com", Path: "/"},
		{Name: "bad", Value: "1", Domain: "example.com", Path: "/", Expiry: 1},
		{Name: "bad", Value: "1", Domain: "example.com", Path: "/", Secure: true, Partition: "https://other.test/path"},
	}})
	if result != (ipc.LoginResult{Cookies: 3, Sites: 1, Skipped: 7}) {
		t.Fatal(result)
	}
	if err := jar.RestoreLogin(cookies); err != nil {
		t.Fatal(err)
	}
	if jar.CookieHeader(u, ctx) != "old=2; good=1" || jar.DocumentCookie(u, ctx) != "good=1" || jar.CookieHeader(other, ctx) != "keep=1" {
		t.Fatal("wrong import")
	}
	if jar.CookieHeader(u, CookieContext{TopLevelSite: "https://other.test", Navigation: true, Method: "GET"}) != "old=2; good=1; part=1" {
		t.Fatal("lost partition")
	}
	jar, err = NewJar(store, false)
	if err != nil || jar.CookieHeader(u, ctx) != "good=1" {
		t.Fatal("session persisted or permanent cookie lost")
	}
}
