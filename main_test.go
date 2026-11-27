package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"git.turetzky.org/ari/bobo/internal/reader"
	"testing"
	"time"
)

func TestJSONDump(t *testing.T) {
	p, err := reader.Parse(`<p>Hello <a href="/next">next</a></p>`, "https://example.org/final", "Title")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSON(&b, "https://example.org", "https://example.org/final", p.Render(reader.Reader, 80, false), 1250*time.Millisecond); err != nil {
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
	if err := writeJSON(&b, "", "", p.Render(reader.Page, 80, false), 0); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 8 || string(fields["links"]) != "[]" {
		t.Fatalf("schema: %s", b.String())
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"-dump"}, {"-json"}, {"-unknown"}, {"-width", "0"}, {"-timeout", "0s"}, {"-settle", "-1s"}} {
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
