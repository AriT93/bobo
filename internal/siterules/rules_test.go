package siterules

import "testing"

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
