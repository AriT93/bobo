package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/feeds"
)

func TestDumpFeeds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "feeds.json")
	if err := feeds.Save(p, feeds.State{Feeds: []feeds.Feed{{Title: "Tech", URL: "https://feed.test", Entries: []feeds.Entry{{Title: "Unread", URL: "https://a.test", Date: time.Unix(10, 0)}, {Title: "Read", URL: "https://b.test", Read: true}}}}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := dumpFeeds(&out, p, false, ""); err != nil {
		t.Fatal(err)
	}
	if out.String() == "" || !bytes.Contains(out.Bytes(), []byte("Unread")) || bytes.Contains(out.Bytes(), []byte("Read\t")) {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	if err := dumpFeeds(&out, p, true, "all"); err != nil {
		t.Fatal(err)
	}
	var items []feedDumpItem
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 2 {
		t.Fatalf("%s %v", out.String(), err)
	}
}
