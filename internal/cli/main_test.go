package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/notion"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/ui"
)

func runTest(args []string) error {
	return run(args, "dev", notion.Token{})
}

func TestJSONDump(t *testing.T) {
	p, err := reader.Parse(`<p>Hello <a href="/next">next</a></p>`, "https://example.org/final", "Title")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSON(&b, "https://example.org", "https://example.org/final", p.Render(reader.Reader, 80, false), 1250*time.Millisecond, 0, false); err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "page" || got.Text != "Hello next[1]" || got.ElapsedMS != 1250 || got.URL != "https://example.org" || got.FinalURL != "https://example.org/final" || len(got.Links) != 1 || got.Links[0].URL != "https://example.org/next" {
		t.Fatalf("unexpected JSON: %s", b.String())
	}
	b.Reset()
	p, _ = reader.Parse(`<p>Text</p>`, "https://example.org", "")
	if err := writeJSON(&b, "", "", p.Render(reader.Page, 80, false), 0, 0, false); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 19 || string(fields["links"]) != "[]" || string(fields["feeds"]) != "[]" {
		t.Fatalf("schema: %s", b.String())
	}
	// Existing fields keep their names and order; the new ones are appended.
	want := []string{"url", "final_url", "title", "byline", "mode", "text", "links", "elapsed_ms", "http_status", "settled",
		"markdown", "excerpt", "site_name", "lang", "published_time", "word_count", "est_tokens", "total_chars", "feeds"}
	pos := -1
	for _, k := range want {
		i := strings.Index(b.String(), `"`+k+`":`)
		if i <= pos {
			t.Fatalf("field %q missing or out of order: %s", k, b.String())
		}
		pos = i
	}
}

// TestJSONFeedsGolden pins the exact bytes of canonical_url and feeds.
func TestJSONFeedsGolden(t *testing.T) {
	p, err := reader.Parse(`<head><link rel="canonical" href="/post">
<link rel="alternate" type="application/rss+xml" title="All posts" href="/feed.xml">
<link rel="alternate" type="application/atom+xml" href="atom.xml">
<link rel="alternate" type="application/rss+xml" title="Same" href="https://example.org/feed.xml">
</head><body><p>Hello</p></body>`, "https://example.org/blog/post", "Post")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSON(&b, "https://example.org/p", "https://example.org/blog/post", p.Render(reader.Page, 80, false), 7*time.Millisecond, 200, true); err != nil {
		t.Fatal(err)
	}
	want := `{"url":"https://example.org/p","final_url":"https://example.org/blog/post","title":"Post","byline":"","mode":"page","text":"Hello","links":[],"elapsed_ms":7,"http_status":200,"settled":true,` +
		`"markdown":"Hello\n","excerpt":"Hello","site_name":"","lang":"","published_time":"","word_count":1,"est_tokens":1,"total_chars":6,` +
		`"canonical_url":"https://example.org/post","feeds":[{"url":"https://example.org/feed.xml","title":"All posts","type":"application/rss+xml"},{"url":"https://example.org/blog/atom.xml","title":"","type":"application/atom+xml"}]}` + "\n"
	if b.String() != want {
		t.Fatalf("JSON:\n got %s\nwant %s", b.String(), want)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"-dump"}, {"-json"}, {"-unknown"}, {"-width", "0"}, {"-timeout", "0s"}, {"-settle", "-1s"}, {"-wait-for", "#x"}} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	if got := exitCode(runTest([]string{"-version"})); got != 0 {
		t.Errorf("version: %d", got)
	}
	if got := exitCode(cliError{4, fmt.Errorf("empty")}); got != 4 {
		t.Fatal(got)
	}
	if got := exitCode(fmt.Errorf("load failed")); got != 3 {
		t.Fatal(got)
	}
}

func TestFormatUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-format", "org"}, {"-dump", "-format", "bogus", "example.org"}, {"-dump", "-json", "-format", "org", "example.org"},
		{"-dump", "-json", "-format", "plain", "example.org"}, {"-max-chars", "10"}, {"-offset", "0"},
		{"-dump", "-max-chars", "0", "example.org"}, {"-dump", "-offset", "-1", "example.org"},
		{"-dump", "-format", "org", "-max-chars", "10", "example.org"},
	} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
}

func TestSanitizedTitleBylineAndJSON(t *testing.T) {
	evil := "\x1b]52;c;ZXZpbA==\x07"
	page := `<html><head><title>T` + evil + `</title></head><body><p>Body` + evil + "\u009b2J" + `<a href="/n` + evil + `">link</a></p></body></html>`
	p, err := reader.Parse(page, "https://example.org/", "Page"+evil+"\u009b2J")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []reader.Mode{reader.Reader, reader.Page} {
		res := p.Render(mode, 80, false)
		var b bytes.Buffer
		if err := writeJSON(&b, "u", "u", res, 0, 0, false); err != nil {
			t.Fatal(err)
		}
		out := res.Title + res.Byline + strings.Join(res.Plain, "\n") + b.String()
		if res.Title != "Page" {
			t.Errorf("title %q", res.Title)
		}
		for _, bad := range []string{"\x1b", "\\u001b", "\a", "\\u0007", "\u009b", "\\u009b", "52;c"} {
			if strings.Contains(out, bad) {
				t.Errorf("%v: %q survived: %s", mode, bad, out)
			}
		}
	}
}

type countCloser struct{ n atomic.Int32 }

func (c *countCloser) Close() { c.n.Add(1) }

type nopLoader struct{}

func (nopLoader) Load(context.Context, string) (*browser.Page, error) { return nil, nil }

func TestBrowserOwnerSerializesStarts(t *testing.T) {
	cc := &countCloser{}
	var opens atomic.Int32
	o := &browserOwner{open: func() (ui.Loader, closer, error) {
		opens.Add(1)
		time.Sleep(5 * time.Millisecond)
		return nopLoader{}, cc, nil
	}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); o.Start() }()
	}
	wg.Wait()
	if opens.Load() != 1 {
		t.Fatalf("opened %d browsers, want 1", opens.Load())
	}
	o.Close()
	o.Close()
	if cc.n.Load() != 1 {
		t.Fatalf("closed %d times, want 1", cc.n.Load())
	}
}

func TestBrowserOwnerQuitDuringStart(t *testing.T) {
	cc := &countCloser{}
	entered, release := make(chan struct{}), make(chan struct{})
	o := &browserOwner{open: func() (ui.Loader, closer, error) {
		close(entered)
		<-release
		return nopLoader{}, cc, nil
	}}
	done := make(chan struct{})
	go func() { o.Start(); close(done) }()
	<-entered
	closed := make(chan struct{})
	go func() { o.Close(); close(closed) }() // user quit mid-start
	close(release)
	<-done
	<-closed
	if cc.n.Load() != 1 {
		t.Fatalf("browser closed %d times, want 1", cc.n.Load())
	}
	if _, err := o.Start(); err == nil {
		t.Fatal("start after close must fail")
	}
	if cc.n.Load() != 1 {
		t.Fatal("late start leaked or double-closed")
	}
}

func TestBrowserOwnerRetriesAfterOpenFailure(t *testing.T) {
	cc := &countCloser{}
	calls := 0
	o := &browserOwner{open: func() (ui.Loader, closer, error) {
		calls++
		if calls == 1 {
			return nil, nil, errors.New("no chrome")
		}
		return nopLoader{}, cc, nil
	}}
	if _, err := o.Start(); err == nil {
		t.Fatal("want error")
	}
	if _, err := o.Start(); err != nil {
		t.Fatal(err)
	}
	o.Close()
	if cc.n.Load() != 1 {
		t.Fatal("not closed once")
	}
}

func TestSearchUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-search", "https://example.org/?q="}, {"-search", "ftp://example.org/?q=%s"},
		{"-search", ""}, {"-search", "https://example.org/?q=%s&r=%s", "-dump", "x"},
	} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	t.Setenv("BOBO_SEARCH", "not a url")
	if got := exitCode(runTest([]string{"-version"})); got != 0 {
		t.Errorf("version with bad env: %d", got)
	}
	if got := exitCode(runTest([]string{"-dump", "x"})); got != 2 {
		t.Errorf("bad BOBO_SEARCH: code %d", got)
	}
}

func TestJSONDumpPasswordControl(t *testing.T) {
	p, err := reader.Parse(`<input type="password" data-bobo-id="1" value="never-in-json"><textarea data-bobo-id="2">draft</textarea>`, "https://example.org", "Form")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeJSON(&out, "https://example.org", "https://example.org", p.Render(reader.Page, 80, false), 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "never-in-json") {
		t.Fatal("password leaked to JSON")
	}
	if !strings.Contains(out.String(), "[password][1]") {
		t.Fatalf("missing numbered control: %s", out.String())
	}
}

func TestColorsUsage(t *testing.T) {
	for _, args := range [][]string{{"-colors", "bogus"}, {"-colors", "true"}, {"-colors", "24bit"}, {"-colors", "bogus", "-dump", "example.org"}} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	if got := exitCode(runTest([]string{"-colors", "256", "-version"})); got != 0 {
		t.Errorf("valid -colors with -version: %d", got)
	}
	t.Setenv("BOBO_COLORS", "bogus")
	if got := exitCode(runTest([]string{"-version"})); got != 0 {
		t.Errorf("version with bad BOBO_COLORS: %d", got)
	}
	if got := exitCode(runTest([]string{"-dump", "example.org"})); got != 2 {
		t.Errorf("bad BOBO_COLORS: code %d", got)
	}
}

func TestColorProfileChoice(t *testing.T) {
	cases := []struct {
		value, term string
		want        colorprofile.Profile
		forced      bool
	}{
		{"", "xterm-256color", 0, false},
		{"auto", "xterm-256color", 0, false},
		{"auto", "linux", colorprofile.ANSI, true},
		{"", "linux", colorprofile.ANSI, true},
		{"AUTO", "linux-16color", colorprofile.ANSI, true},
		{"256", "linux", colorprofile.ANSI256, true},
		{"truecolor", "xterm", colorprofile.TrueColor, true},
		{"16", "xterm", colorprofile.ANSI, true},
		{"none", "linux", colorprofile.ASCII, true},
	}
	for _, c := range cases {
		p, ok := colorProfile(c.value, c.term)
		if !ok {
			t.Errorf("%q/%q: rejected", c.value, c.term)
			continue
		}
		if (p != nil) != c.forced || (c.forced && *p != c.want) {
			t.Errorf("%q/%q: got %v, want forced=%v %v", c.value, c.term, p, c.forced, c.want)
		}
	}
	for _, bad := range []string{"bogus", "true", "24bit", "256color"} {
		if _, ok := colorProfile(bad, "xterm"); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// syncBuf collects program output written from the renderer goroutine.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// colorTestModel draws a selection (bold, reverse) and a link (hex color,
// underline) and quits on the first key press.
type colorTestModel struct{}

func (colorTestModel) Init() tea.Cmd { return nil }

func (m colorTestModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyPressMsg); ok {
		return m, tea.Quit
	}
	return m, nil
}

func (colorTestModel) View() tea.View {
	sel := lipgloss.NewStyle().Reverse(true).Bold(true).Render("SEL")
	link := lipgloss.NewStyle().Foreground(lipgloss.Color("#8ac6f2")).Underline(true).Render("LNK")
	return tea.NewView(sel + " " + link + "\n")
}

// TestColorsRenderedByBubbleTea runs a real Bubble Tea program per -colors
// value. It checks the escape codes Bubble Tea actually writes: each depth
// downsamples the hex color, and none drops color but keeps bold and reverse.
func TestColorsRenderedByBubbleTea(t *testing.T) {
	cases := []struct {
		value string
		sgr   string // escape that must appear for the link
		noClr bool
	}{
		{"truecolor", "\x1b[38;2;138;198;242;4mLNK", false},
		{"256", "\x1b[38;5;117;4mLNK", false},
		{"16", "\x1b[94;4mLNK", false},
		{"none", "\x1b[4mLNK", true},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			p, ok := colorProfile(c.value, "")
			if !ok || p == nil {
				t.Fatalf("no forced profile for %q", c.value)
			}
			out := &syncBuf{}
			prog := tea.NewProgram(colorTestModel{}, tea.WithOutput(out), tea.WithInput(nil),
				tea.WithColorProfile(*p), tea.WithWindowSize(40, 5))
			done := make(chan error, 1)
			go func() { _, err := prog.Run(); done <- err }()
			for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), "SEL") && time.Now().Before(deadline); {
				time.Sleep(10 * time.Millisecond)
			}
			prog.Send(tea.KeyPressMsg{})
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				prog.Kill()
				t.Fatal("program did not quit")
			}
			got := out.String()
			if !strings.Contains(got, "\x1b[1;7mSEL") {
				t.Errorf("selection lost bold or reverse: %q", got)
			}
			if !strings.Contains(got, c.sgr) {
				t.Errorf("link escape %q missing: %q", c.sgr, got)
			}
			if c.noClr && strings.Contains(got, "38;") {
				t.Errorf("none still emitted a color: %q", got)
			}
		})
	}
}

func TestFence(t *testing.T) {
	if got := fence("go", "package a\n"); got != "```go\npackage a\n```\n" {
		t.Errorf("fence = %q", got)
	}
	if got := fence("md", "a ```` b"); got != "`````md\na ```` b\n`````\n" {
		t.Errorf("fence with backticks = %q", got)
	}
}
