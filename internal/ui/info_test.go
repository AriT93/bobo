//go:build unix

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

const infoPage = `<html lang="en"><head><title>Feeds</title>
<link rel="canonical" href="https://example.org/canonical">
<link rel="alternate" type="application/rss+xml" title="Posts" href="/feed.xml">
<link rel="alternate" type="application/feed+json" href="feed.json">
</head><body><p>one two three</p></body></html>`

// infoModel is a model showing a parsed page with two feeds.
func infoModel(t *testing.T, cfg Config) Model {
	t.Helper()
	const u = "https://example.org/blog/post"
	parsed, err := reader.Parse(infoPage, u, "Feeds")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Images = ImagesOff
	m := New(cfg)
	m.width, m.height = 100, 40
	m.layout()
	e := &entry{url: u, page: &browser.Page{URL: u, HTTPStatus: 200}, parsed: parsed, mode: reader.Page}
	m.pushHistory(e)
	m.show(e, 0)
	return m
}

func viewText(m Model) string { return m.vp.GetContent() }

func TestInfoOverlay(t *testing.T) {
	m := infoModel(t, Config{})
	m, _ = press(m, "i")
	if !m.showInfo {
		t.Fatal("i did not open the overlay")
	}
	text := viewText(m)
	for _, want := range []string{
		"URL        https://example.org/blog/post",
		"Canonical  https://example.org/canonical",
		"Title      Feeds",
		"Language   en",
		"Words      3",
		"HTTP       200",
		"Source     live",
		"[1] Posts", "https://example.org/feed.xml",
		"[2] (untitled)", "JSON Feed", "https://example.org/blog/feed.json",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("overlay lacks %q:\n%s", want, text)
		}
	}

	// y then a number copies that feed.
	m, _ = press(m, "y")
	m, cmd := press(m, "2")
	if cmd == nil || !strings.Contains(m.status, "copied https://example.org/blog/feed.json") {
		t.Errorf("copy: cmd %v status %q", cmd != nil, m.status)
	}
	m, _ = press(m, "y")
	if m, _ = press(m, "7"); m.status != "no feed 7" || !m.statusErr {
		t.Errorf("bad number: %q", m.status)
	}
	// Keys that would act on the page do nothing while it is open.
	if m, _ = press(m, "v"); m.visual.active {
		t.Error("v started a selection under the overlay")
	}
	m, _ = press(m, "i")
	if m.showInfo || strings.Contains(viewText(m), "Page info") {
		t.Fatal("i did not close the overlay")
	}
}

func TestInfoNoFeedsAndCache(t *testing.T) {
	m := visualModel("just text")
	m, _ = press(m, "i")
	if !strings.Contains(viewText(m), "none found") {
		t.Errorf("no feeds line missing:\n%s", viewText(m))
	}
	if m, _ = press(m, "y"); !strings.Contains(m.status, "no feeds") {
		t.Errorf("y without feeds: %q", m.status)
	}
	m, _ = press(m, "esc")

	m2 := infoModel(t, Config{})
	other := &entry{url: "https://example.org/two", res: m2.cur.res, parsed: m2.cur.parsed}
	m2.pushHistory(other)
	m2.show(other, 0)
	m2.goBack()
	m2, _ = press(m2, "i")
	if !strings.Contains(viewText(m2), "Source     cached") {
		t.Errorf("back page not shown as cached:\n%s", viewText(m2))
	}
}

func TestInfoSubscribe(t *testing.T) {
	out := filepath.Join(t.TempDir(), "urls")
	m := infoModel(t, Config{Subscribe: `printf '%s\n' "$1" >> ` + shellQuote(out) + `; echo added "$1"`})
	m, _ = press(m, "i")
	m, _ = press(m, "s")
	m, cmd := press(m, "1")
	m = runCmd(t, m, cmd)
	got, err := os.ReadFile(out)
	if err != nil || string(got) != "https://example.org/feed.xml\n" {
		t.Fatalf("subscribe wrote %q (%v)", got, err)
	}
	if m.status != "subscribe: exit 0 · added https://example.org/feed.xml" {
		t.Errorf("status %q", m.status)
	}
}

func TestInfoSubscribeUnset(t *testing.T) {
	t.Setenv("BOBO_SUBSCRIBE_CMD", "")
	m := infoModel(t, Config{})
	m, _ = press(m, "i")
	m, _ = press(m, "s")
	if m.infoPrefix != "" || !strings.Contains(m.status, "BOBO_SUBSCRIBE_CMD") {
		t.Errorf("s without a command: prefix %q status %q", m.infoPrefix, m.status)
	}
	t.Setenv("BOBO_SUBSCRIBE_CMD", "true")
	if m, _ = press(m, "s"); m.infoPrefix != "s" {
		t.Errorf("env command not used: %q", m.status)
	}
}

func TestClosingOverlayKeepsPosition(t *testing.T) {
	var body strings.Builder
	for i := range 80 {
		body.WriteString("<p>Paragraph " + strings.Repeat("x", i%7) + " of a long page.</p>")
	}
	for _, ks := range [][]string{{"?", "?"}, {"?", "esc"}, {"i", "i"}, {"i", "esc"}, {"i", "q"}, {"?", "i", "i"}} {
		m := New(Config{Mode: reader.Page, Images: ImagesOff})
		m = resizeReadingModel(m, 100)
		m = showReadingHTML(t, m, body.String())
		m.vp.SetYOffset(40)
		m = keys(m, ks...)
		if m.showHelp || m.showInfo {
			t.Fatalf("%v: overlay still open", ks)
		}
		if got := m.vp.YOffset(); got != 40 {
			t.Errorf("%v: offset %d after closing, want 40", ks, got)
		}
	}
}

func TestInfoSourceDiskCache(t *testing.T) {
	m := infoModel(t, Config{})
	m.cur.page.Cached = true
	m.cur.page.FetchedAt = time.Now().Add(-90 * time.Second)
	m, _ = press(m, "i")
	if text := viewText(m); !strings.Contains(text, "Source     disk cache, captured 1m ago") {
		t.Errorf("overlay lacks the disk cache source:\n%s", text)
	}
}
