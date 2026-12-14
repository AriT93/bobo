package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/feeds"
	"git.turetzky.org/bobo/bobo/internal/reader"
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

func TestDumpFeedsSanitizesSingleLineFields(t *testing.T) {
	p := filepath.Join(t.TempDir(), "feeds.json")
	state := feeds.State{Feeds: []feeds.Feed{{Title: "feed\x1b[2J name", Entries: []feeds.Entry{{Title: "title\nsecond", URL: "https://a.test/\tpath", Date: time.Unix(1, 0)}}}}}
	if err := feeds.Save(p, state); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := dumpFeeds(&out, p, false, ""); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.ContainsAny(got, "\x1b\r") || strings.Contains(got, "\ntitle") || strings.Contains(got, "\nsecond") || strings.Contains(got, "\tpath") {
		t.Fatalf("unsafe feed listing: %q", got)
	}
	if err := dumpFeeds(io.Discard, p, true, ""); err != nil {
		t.Fatal(err)
	}
}

func TestHomeDumpDoesNotReadHistory(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	historyPath := filepath.Join(state, "bobo", "history.tsv")
	if err := os.MkdirAll(filepath.Dir(historyPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(historyPath, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-dump", "home:"}, {"-dump", "-private", "home:"}} {
		t.Setenv("BOBO_PRIVATE", "")
		if strings.Contains(strings.Join(args, " "), "-private") {
			t.Setenv("BOBO_PRIVATE", "1")
		}
		opts, err := parseOptions(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := dumpInternalPage(opts); err != nil {
			t.Fatalf("%v home dump attempted to read history: %v", args, err)
		}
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

func TestDumpWriterSanitizesRawExportOnlyForTerminal(t *testing.T) {
	const raw = "<html><body><p>safe\x1b[2Jhidden</p></body></html>"
	parsed, err := reader.Parse(raw, "https://example.org/", "")
	if err != nil {
		t.Fatal(err)
	}
	res := parsed.Render(reader.Page, 80, false)
	p := &browser.Page{URL: "https://example.org/", HTML: raw, Doc: docs.Info{Kind: docs.HTML}}
	write := func(safe bool) string {
		var out bytes.Buffer
		env := dumpIO{out: &out, errw: io.Discard, safeTerminal: safe}
		if err := writeDumpOutput(&env, p.URL, p, parsed, res, dumpSnapshot{}, "", dumpOpts{format: "html"}, false, false); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := write(true); strings.ContainsRune(got, '\x1b') || !strings.Contains(got, "safehidden") {
		t.Fatalf("terminal export was not sanitized: %q", got)
	}
	if got := write(false); !strings.ContainsRune(got, '\x1b') {
		t.Fatalf("redirected raw export lost source bytes: %q", got)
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
