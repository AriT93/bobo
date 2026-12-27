package broker

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/AriT93/bobo/engine/storage"
	"github.com/AriT93/bobo/engine/url"
)

func TestStorage(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "text/html") }))
	defer s.Close()
	p, q := open(t, b, s.URL), open(t, b, s.URL)
	want(t, q, `window.received=new Promise(resolve=>onstorage=e=>resolve([e.key,e.oldValue,e.newValue,e.url,e.storageArea===localStorage,e.isTrusted])); "ready"`, "ready")
	want(t, p, `localStorage.a="value";localStorage.a`, "value")
	want(t, q, `received`, `["a",null,"value","`+s.URL+`/",true,true]`)
	want(t, q, `localStorage.a`, "value")
	want(t, p, `localStorage.clear();localStorage.a="new";localStorage.a`, "new")
	want(t, open(t, b, "about:blank"), `try{localStorage}catch(e){e.name}`, "SecurityError")
}

func TestStorageProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.json")
	s, err := newStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://example.test", nil)
	p := &Page{origin: u.Origin(), url: u}
	s.pages[p] = true
	id := areaID{origin: p.origin}
	if _, err := s.apply(p, id, storage.Change{Key: []byte("a"), Value: []byte("b")}); err != nil {
		t.Fatal(err)
	}
	s.close()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	s, err = newStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.areas[id].Values["a"] != "b" {
		t.Fatal("lost storage")
	}
	s.close()
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newStore(dir); err != errStorage {
		t.Fatal(err)
	}
	linkDir := t.TempDir()
	if err := os.Symlink(path, filepath.Join(linkDir, "storage.json")); err == nil {
		if _, err := newStore(linkDir); err != errStorage {
			t.Fatal(err)
		}
	}
}
