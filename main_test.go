package main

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

	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/ui"
)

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
	if len(fields) != 10 || string(fields["links"]) != "[]" {
		t.Fatalf("schema: %s", b.String())
	}
	// Existing fields keep their names and order; the new ones are appended.
	want := []string{"url", "final_url", "title", "byline", "mode", "text", "links", "elapsed_ms", "http_status", "settled"}
	pos := -1
	for _, k := range want {
		i := strings.Index(b.String(), `"`+k+`":`)
		if i <= pos {
			t.Fatalf("field %q missing or out of order: %s", k, b.String())
		}
		pos = i
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"-dump"}, {"-json"}, {"-unknown"}, {"-width", "0"}, {"-timeout", "0s"}, {"-settle", "-1s"}, {"-wait-for", "#x"}} {
		if got := exitCode(run(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	if got := exitCode(run([]string{"-version"})); got != 0 {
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
	for _, args := range [][]string{{"-format", "org"}, {"-dump", "-format", "bogus", "example.org"}, {"-dump", "-json", "-format", "org", "example.org"}, {"-dump", "-json", "-format", "plain", "example.org"}} {
		if got := exitCode(run(args)); got != 2 {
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
		if got := exitCode(run(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	t.Setenv("BOBO_SEARCH", "not a url")
	if got := exitCode(run([]string{"-version"})); got != 0 {
		t.Errorf("version with bad env: %d", got)
	}
	if got := exitCode(run([]string{"-dump", "x"})); got != 2 {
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
