package feeds

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		n           int
	}{{"rss.xml", "Example", 1}, {"rdf.xml", "RDF sample", 1}, {"atom.xml", "Atom sample", 1}, {"json.json", "JSON sample", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			b, e := os.ReadFile(filepath.Join("testdata", tc.name))
			if e != nil {
				t.Fatal(e)
			}
			f, e := Parse(b, "https://example.test/feed/", time.Unix(100, 0))
			if e != nil {
				t.Fatal(e)
			}
			if f.Title != tc.title || len(f.Entries) != tc.n {
				t.Fatalf("%+v", f)
			}
			if !strings.HasPrefix(f.Entries[0].URL, "https://example.test/") {
				t.Fatalf("relative URL not resolved: %s", f.Entries[0].URL)
			}
			if tc.name == "atom.xml" && f.Entries[0].URL != "https://example.test/atom/sub/article" {
				t.Fatalf("xml:base not applied: %s", f.Entries[0].URL)
			}
		})
	}
	b, _ := os.ReadFile("testdata/broken.xml")
	if _, e := Parse(b, "https://example.test/", time.Now()); e == nil {
		t.Fatal("broken feed accepted")
	}
}

func TestMergeRefreshKeepsConcurrentFeedChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feeds.json")
	initial := State{Feeds: []Feed{{Title: "One", URL: "https://one.test/feed", Entries: []Entry{{ID: "item", URL: "https://one.test/item"}}}}}
	if err := Save(path, initial); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, func(s *State) error {
		s.Feeds[0].Entries[0].Read = true
		s.Feeds = append(s.Feeds, Feed{Title: "Added", URL: "https://added.test/feed"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fetched := []Feed{{Title: "Updated", URL: initial.Feeds[0].URL, Entries: []Entry{{ID: "item", URL: "https://one.test/item"}, {ID: "new", URL: "https://one.test/new"}}}}
	if err := MergeRefresh(path, fetched); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got.Feeds) != 2 || got.Feeds[0].Title != "Updated" || !got.Feeds[0].Entries[0].Read || got.Feeds[1].URL != "https://added.test/feed" {
		t.Fatalf("merged state = %+v, %v", got, err)
	}
}

func TestConditionalFetch304KeepsEntries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "tag" {
			t.Errorf("missing ETag request header")
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()
	entry := Entry{ID: "x", Title: "saved"}
	f := Feed{URL: server.URL, ETag: "tag", Entries: []Entry{entry}}
	got, changed, e := Fetch(server.Client(), f, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if changed || len(got.Entries) != 1 || got.Entries[0].Title != "saved" {
		t.Fatalf("%+v changed=%v", got, changed)
	}
}

func TestOPMLRoundTrip(t *testing.T) {
	in := []Feed{{Title: "A", URL: "https://a.test/feed"}, {Title: "B", URL: "https://b.test/rss", Folder: "News"}}
	var b strings.Builder
	if e := ExportOPML(&b, in); e != nil {
		t.Fatal(e)
	}
	out, e := ImportOPML(strings.NewReader(b.String()))
	if e != nil {
		t.Fatal(e)
	}
	if len(out) != 2 || out[1].Folder != "News" || out[1].URL != in[1].URL {
		t.Fatalf("%+v", out)
	}
}

func TestStateReadWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "feeds.json")
	s := State{Feeds: []Feed{{URL: "https://x.test", Entries: []Entry{{ID: "id", Read: true}}}}}
	if e := Save(path, s); e != nil {
		t.Fatal(e)
	}
	got, e := Load(path)
	if e != nil || !got.Feeds[0].Entries[0].Read {
		t.Fatalf("%+v %v", got, e)
	}
	info, e := os.Stat(path)
	if e != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v err %v", info, e)
	}
	tomlPath := filepath.Join(filepath.Dir(path), "feeds.toml")
	if _, e = os.Stat(tomlPath); e != nil {
		t.Fatal(e)
	}
	if err := os.WriteFile(tomlPath, []byte("[[feed]]\ntitle = \"Edited\"\nurl = \"https://x.test\"\nfolder = \"Work\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, e = Load(path)
	if e != nil || got.Feeds[0].Title != "Edited" || got.Feeds[0].Folder != "Work" || !got.Feeds[0].Entries[0].Read {
		t.Fatalf("editable subscriptions failed: %+v %v", got, e)
	}
}
