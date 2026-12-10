package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/feeds"
	"git.turetzky.org/ari/bobo/internal/reader"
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

func TestDumpFeedURLRendersAndJSONListsEntries(t *testing.T) {
	u := "https://hnrss.org/frontpage"
	source := `<rss version="2.0"><channel><title>Hacker News</title><item><title>Go Turns 17</title><link>https://go.dev/blog/go1.24</link><guid>go17</guid></item></channel></rss>`
	body, info, err := docs.Load(docs.Feed, []byte(source), mustURL(t, u))
	if err != nil {
		t.Fatal(err)
	}
	p := &browser.Page{URL: u, Title: info.Meta.Title, HTML: body, Doc: info}
	parsed, err := reader.ParsePage(body, u, p.Title, info, reader.Extraction{})
	if err != nil {
		t.Fatal(err)
	}
	res := parsed.Render(reader.Reader, 80, false)
	var plain bytes.Buffer
	env := dumpIO{out: &plain, errw: io.Discard}
	if err := writeDumpOutput(&env, u, p, parsed, res, dumpSnapshot{}, "", dumpOpts{}, false, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(plain.Bytes(), []byte("Go Turns 17")) || bytes.Contains(plain.Bytes(), []byte("<rss")) {
		t.Fatalf("feed dump was not rendered: %s", plain.String())
	}
	var js bytes.Buffer
	env.out = &js
	if err := writeDumpOutput(&env, u, p, parsed, res, dumpSnapshot{}, "", dumpOpts{}, true, false); err != nil {
		t.Fatal(err)
	}
	var items []feedDumpItem
	if err := json.Unmarshal(js.Bytes(), &items); err != nil || len(items) != 1 || items[0].Feed != "Hacker News" || items[0].Read {
		t.Fatalf("feed JSON %s: %v", js.String(), err)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
