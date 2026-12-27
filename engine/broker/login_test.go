package broker

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/privatedir"
)

func TestLoginRecovery(t *testing.T) {
	dir := t.TempDir()
	const origin = "https://example.test"
	u, _ := url.Parse(origin, nil)
	jar, unlock, err := httpengine.OpenCookieProfile(dir, privatedir.BoboMarker)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := jar.SetCookies(u, []string{"old=1; Max-Age=3600"}, fetch.CookieContext{}); err != nil {
		t.Fatal(err)
	}
	store := testStore(t, dir)
	set(t, store, visit(store, origin), "old")
	store.close()
	s := server{loginOnly: true, b: &Broker{config: Config{profile: dir, Client: fetch.New(fetch.Config{Jar: jar})}}}
	login := ipc.Login{Origin: origin, Storage: [][2]string{{"a", "new"}}, Cookies: []ipc.LoginCookie{{Name: "old", Value: "2", Domain: "example.test", HostOnly: true, Path: "/"}}}
	data, _ := json.Marshal(login)
	// A torn write before the rename must leave the previous state intact.
	if err := os.WriteFile(filepath.Join(dir, ".bobo-write-crash"), data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if err := recoverLogin(dir, jar); err != nil {
		t.Fatal(err)
	}
	store = testStore(t, dir)
	if get(t, store, origin) != "old" || jar.CookieHeader(u, fetch.CookieContext{}) != "old=1" {
		t.Fatal("partial import")
	}
	store.close()
	if _, err := s.importLogin(t.Context(), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	// Simulate an interruption after local storage was written.
	path := filepath.Join(dir, "cookies.json")
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := recoverLogin(dir, jar); err == nil {
		t.Fatal("expected interrupted recovery")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".old", path); err != nil {
		t.Fatal(err)
	}
	if err := recoverLogin(dir, jar); err != nil {
		t.Fatal(err)
	}
	store = testStore(t, dir)
	defer store.close()
	if get(t, store, origin) != "new" || jar.CookieHeader(u, fetch.CookieContext{}) != "old=2" {
		t.Fatal("incomplete recovery")
	}
}
