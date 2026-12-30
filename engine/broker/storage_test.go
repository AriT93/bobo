package broker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

// A tab that is busy while another one writes misses events, but neither ends
// nor keeps an old value.
func TestStorageBusyPage(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "text/html") }))
	defer s.Close()
	p, q := open(t, b, s.URL), open(t, b, s.URL)
	want(t, q, `localStorage.n="start";window.last=new Promise(r=>onstorage=e=>{if(e.newValue==="2999")r(localStorage.n)});setTimeout(()=>{const t=Date.now();while(Date.now()-t<2000);},0);"busy"`, "busy")
	want(t, p, `for(let i=0;i<3000;i++)localStorage.n=i;localStorage.n`, "2999")
	want(t, q, `last`, "2999")
	want(t, q, `localStorage.n`, "2999")
}

func testStore(t *testing.T, dir string) *store {
	t.Helper()
	s, err := newStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// visit opens a page of an origin.
func visit(s *store, origin string) *Page {
	u, _ := url.Parse(origin, nil)
	p := &Page{origin: u.Origin(), url: u}
	p.changes.wake = make(chan struct{}, 1)
	s.mu.Lock()
	s.pages[p] = true
	s.mu.Unlock()
	return p
}

func set(t *testing.T, s *store, p *Page, value string) {
	t.Helper()
	if _, err := s.apply(p, areaID{origin: p.origin}, storage.Change{Key: []byte("a"), Value: []byte(value)}); err != nil {
		t.Fatal(p.origin, err)
	}
}

func get(t *testing.T, s *store, origin string) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.find(areaID{origin: origin})
	if err != nil {
		t.Fatal(origin, err)
	}
	if a == nil {
		return ""
	}
	return a.Values["a"]
}

func TestStorageProfile(t *testing.T) {
	dir := t.TempDir()
	s := testStore(t, dir)
	one, two := visit(s, "https://one.test"), visit(s, "https://two.test")
	set(t, s, one, "1")
	set(t, s, two, "2")
	s.close()
	file := func(origin string) string { return filepath.Join(dir, "storage", fileName(origin)) }
	info, err := os.Stat(file("https://one.test"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}

	// Damage stays with its origin, and so does the file of another one.
	data, err := os.ReadFile(file("https://one.test"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file("https://three.test"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file("https://one.test"), data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	for origin, want := range map[string]string{"https://one.test": "", "https://two.test": "2", "https://three.test": ""} {
		if got := get(t, s, origin); got != want {
			t.Errorf("%s: %q", origin, got)
		}
	}
	one = visit(s, "https://one.test")
	set(t, s, one, "new")
	two = visit(s, "https://two.test")
	if _, err := s.apply(two, areaID{origin: two.origin}, storage.Change{}); err != nil {
		t.Fatal(err)
	}
	s.close()
	if _, err := os.Stat(file("https://two.test")); !os.IsNotExist(err) {
		t.Error("a file of an empty area", err)
	}
	s = testStore(t, dir)
	if got := get(t, s, "https://one.test"); got != "new" {
		t.Error(got)
	}
	s.close()

	link := file("https://link.test")
	if err := os.Symlink(file("https://one.test"), link); err == nil {
		s = testStore(t, dir)
		s.files[fileName("https://link.test")] = fileInfo{}
		if _, err := s.find(areaID{origin: "https://link.test"}); err == nil {
			t.Error("followed a link")
		}
		s.close()
	}
}

func TestStorageLimits(t *testing.T) {
	for _, profile := range []bool{false, true} {
		dir := ""
		if profile {
			dir = t.TempDir()
		}
		s := testStore(t, dir)
		origin := func(i int) string { return fmt.Sprintf("https://s%d.test", i) }
		stay := visit(s, "https://stay.test")
		set(t, s, stay, "stay")
		for i := range maxAreas + 100 {
			p := visit(s, origin(i))
			set(t, s, p, "x")
			s.unregister(p)
			if profile && i%200 == 0 {
				s.save()
			}
		}
		if profile {
			s.save()
			s.save() // drops what is saved
			if len(s.areas) != 1 {
				t.Error("areas of closed pages are kept", len(s.areas))
			}
			if got := get(t, s, origin(0)); got != "x" {
				t.Error("lost the oldest", got)
			}
		} else if len(s.areas) != maxAreas {
			t.Error(len(s.areas))
		}
		if got := get(t, s, stay.origin); got != "stay" {
			t.Error("lost the area of an open page", got)
		}
		size := 0
		for _, a := range s.areas {
			size += a.Size
		}
		if size != s.size {
			t.Error("size", s.size, "is", size)
		}
		s.close()
	}
}

func TestStorageDiskLimit(t *testing.T) {
	old := maxFiles
	maxFiles = 3
	defer func() { maxFiles = old }()
	dir := t.TempDir()
	s := testStore(t, dir)
	for i := range 6 {
		p := visit(s, fmt.Sprintf("https://s%d.test", i))
		set(t, s, p, "x")
		s.unregister(p)
		s.save()
		s.save()
		get(t, s, "https://s0.test") // in use
	}
	s.close()
	files, err := os.ReadDir(filepath.Join(dir, "storage"))
	if err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	s = testStore(t, dir)
	defer s.close()
	if get(t, s, "https://s0.test") != "x" || get(t, s, "https://s5.test") != "x" || get(t, s, "https://s1.test") != "" {
		t.Error("deleted the wrong files")
	}
}

// A site can have any number of origins. Filling the profile with them must
// cost that site its files, not the others theirs.
func TestStorageDiskIsShared(t *testing.T) {
	old := maxFiles
	maxFiles = 16
	defer func() { maxFiles = old }()
	s := testStore(t, t.TempDir())
	defer s.close()
	write := func(origin string) {
		p := visit(s, origin)
		set(t, s, p, "x")
		s.unregister(p)
		s.save()
		s.save()
	}
	write("https://bank.test")
	write("https://www.mail.test")
	for i := range 40 {
		write(fmt.Sprintf("https://s%d.greedy.test", i))
	}
	if len(s.files) > maxFiles {
		t.Error(len(s.files), "files")
	}
	for _, origin := range []string{"https://bank.test", "https://www.mail.test", "https://s39.greedy.test"} {
		if get(t, s, origin) != "x" {
			t.Error("lost", origin)
		}
	}
}
