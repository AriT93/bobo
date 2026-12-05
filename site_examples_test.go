package main

import (
	"reflect"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/config"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/siterules"
)

func TestSiteRuleExamples(t *testing.T) {
	f, warnings, err := config.Load("contrib/sites.example.toml", true)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("example config: %v, %v", err, warnings)
	}
	rules, err := siterules.Compile(f.Site)
	if err != nil {
		t.Fatal(err)
	}
	examples := []struct {
		url, final, id, html string
	}{
		{"https://www.reddit.com/r/golang/", "https://old.reddit.com/r/golang/", "reddit.com",
			`<div class="sitetable"><div class="thing">keep me</div><div class="thing promoted">drop me</div></div><div class="side">drop me</div>`},
		{"https://news.ycombinator.com/item?id=42", "https://news.ycombinator.com/item?id=42", `^https://news\.ycombinator\.com/item\?`,
			`<p>drop me</p><table class="comment-tree"><tr><td>keep me<div class="reply">drop me</div></td></tr></table>`},
		{"https://developer.mozilla.org/en-US/docs/Web", "https://developer.mozilla.org/en-US/docs/Web", "developer.mozilla.org",
			`<nav>drop me</nav><main><h1>keep me</h1></main>`},
		{"https://pkg.go.dev/net/url", "https://pkg.go.dev/net/url", "pkg.go.dev",
			`<aside>drop me</aside><section class="Documentation"><h2>keep me</h2></section>`},
	}
	if len(rules) != len(examples) {
		t.Fatalf("test fixtures cover %d of %d examples", len(examples), len(rules))
	}
	for _, tc := range examples {
		t.Run(tc.id, func(t *testing.T) {
			rule := rules.Match(tc.url)
			dest, err := rule.Destination(tc.url)
			if err != nil || dest != tc.final || rule.ID != tc.id {
				t.Fatalf("matched %q and rewrote to %q (%v)", rule.ID, dest, err)
			}
			p, err := reader.ParseWithExtraction(tc.html, dest, "", rule.Extraction)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(p.Render(rule.Mode(reader.Reader), 80, false).Plain, "\n")
			if !strings.Contains(got, "keep me") || strings.Contains(got, "drop me") {
				t.Errorf("rendered %q", got)
			}
		})
	}
}

func TestPrintConfigPreservesSiteRules(t *testing.T) {
	const path = "contrib/sites.example.toml"
	want, _, err := config.Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, err := runCapture(t, "-config", path, "-print-config")
	if err != nil || stderr != "" {
		t.Fatalf("print config: %v (%s)", err, stderr)
	}
	got, _, err := config.Load(writeConfig(t, out), true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Site, want.Site) {
		t.Fatalf("round trip: got %#v, want %#v", got.Site, want.Site)
	}
}
