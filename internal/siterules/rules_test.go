package siterules

import (
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

func TestMatchAndRewrite(t *testing.T) {
	rules, err := Compile([]Spec{
		{MatchURL: `^https://example\.com/old/(.*)$`, Rewrite: []string{`^https://example\.com/old/(.*)$`, "https://example.com/new/$1"}},
		{Match: "Example.COM", Rewrite: []string{`/new/(.*)$`, "/old/$1"}},
		{Match: "127.0.0.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ url, id, dest string }{
		{"https://example.com/old/topic", `^https://example\.com/old/(.*)$`, "https://example.com/new/topic"},
		{"https://example.com/new/topic", "Example.COM", "https://example.com/old/topic"},
		{"https://EXAMPLE.COM.:8443/", "Example.COM", "https://EXAMPLE.COM.:8443/"},
		{"https://a.b.example.com/", "Example.COM", "https://a.b.example.com/"},
		{"https://notexample.com/", "", "https://notexample.com/"},
		{"https://example.com.evil.test/", "", "https://example.com.evil.test/"},
		{"http://127.0.0.1:8000/", "127.0.0.1", "http://127.0.0.1:8000/"},
		{"http://x.127.0.0.1/", "", "http://x.127.0.0.1/"},
		{"file:///example.com/", "", "file:///example.com/"},
	} {
		rule := rules.Match(tc.url)
		dest, err := rule.Destination(tc.url)
		if rule.ID != tc.id || dest != tc.dest || err != nil {
			t.Errorf("%s: got %q, %q, %v; want %q, %q", tc.url, rule.ID, dest, err, tc.id, tc.dest)
		}
	}
}

func TestRuleMatchingAndPrecedence(t *testing.T) {
	rules, err := Compile([]Spec{
		{Match: "example.com", View: "page", WaitFor: "#host"},
		{MatchURL: `^https://example\.com/private`, View: "reader", WaitFor: "#private"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The first matching entry wins, including over a later, more specific regex.
	rule := rules.Match("https://example.com/private/post")
	if rule.ID != "example.com" || rule.Mode(reader.Reader) != reader.Page || rule.WaitFor != "#host" {
		t.Fatalf("first match = %#v", rule)
	}
	// Reversing file order gives the regex precedence.
	reversed, err := Compile([]Spec{
		{MatchURL: `^https://example\.com/private`, View: "reader", WaitFor: "#private"},
		{Match: "example.com", View: "page"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := reversed.Match("https://example.com/private/post"); got.ID != `^https://example\.com/private` || got.WaitFor != "#private" {
		t.Fatalf("ordered regex match = %#v", got)
	}
}

func TestRuleMatchURLAndRewriteRejection(t *testing.T) {
	rules, err := Compile([]Spec{{MatchURL: `example\.org/path`, Rewrite: []string{`example\.org/path`, `javascript:alert(1)`}}})
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://example.org/path"
	if got := rules.Match(raw).ID; got != `example\.org/path` {
		t.Fatalf("match id = %q", got)
	}
	if _, err := rules.Match(raw).Destination(raw); err == nil {
		t.Fatal("unsafe rewrite accepted")
	}
	if got := rules.Match("not a URL").ID; got != "" {
		t.Fatalf("invalid URL matched host rule: %q", got)
	}
}

func TestRewriteOnlyFirstOccurrence(t *testing.T) {
	rules, err := Compile([]Spec{{Match: "example.com", Rewrite: []string{"old", "new"}}})
	if err != nil {
		t.Fatal(err)
	}
	raw := "https://example.com/old/old"
	got, err := rules.Match(raw).Destination(raw)
	if err != nil || got != "https://example.com/new/old" {
		t.Fatalf("destination: %q, %v", got, err)
	}
}
