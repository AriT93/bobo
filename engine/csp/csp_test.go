package csp

import (
	"testing"

	"github.com/AriT93/bobo/engine/url"
)

func TestAllows(t *testing.T) {
	self, _ := url.Parse("https://a.test/dir/page", nil)
	for _, c := range []struct {
		policy, url, dest, nonce string
		parser, redirected, want bool
	}{
		{"", "https://b.test/", "script", "", true, false, true},
		{"default-src 'none'", "https://a.test/", "script", "", true, false, false},
		{"default-src 'self'", "https://a.test/x", "", "", true, false, true},
		{"default-src 'self'", "https://a.test:8443/x", "", "", true, false, false},
		{"default-src 'self'", "https://b.test/x", "", "", true, false, false},
		{"img-src 'none'", "https://b.test/x", "script", "", true, false, true},
		{"script-src *", "data:text/javascript,1", "script", "", true, false, false},
		{"script-src data:", "data:text/javascript,1", "script", "", true, false, true},
		{"script-src *.b.test", "https://x.b.test/", "script", "", true, false, true},
		{"script-src *.b.test", "https://b.test/", "script", "", true, false, false},
		{"script-src *.b.test", "https://evilb.test/", "script", "", true, false, false},
		{"script-src b.test/js/", "https://b.test/js/a.js", "script", "", true, false, true},
		{"script-src b.test/js/", "https://b.test/a.js", "script", "", true, false, false},
		{"script-src b.test/js/", "https://b.test/a.js", "script", "", true, true, true},
		{"script-src http://b.test", "https://b.test/a.js", "script", "", true, false, true},
		{"script-src https://b.test", "http://b.test/a.js", "script", "", true, false, false},
		{"script-src 'nonce-abc'", "https://b.test/a.js", "script", "abc", true, false, true},
		{"script-src 'nonce-abc'", "https://b.test/a.js", "script", "abd", true, false, false},
		{"script-src 'strict-dynamic' b.test", "https://b.test/a.js", "script", "", true, false, false},
		{"script-src 'strict-dynamic'", "https://b.test/a.js", "script", "", false, false, true},
		{"script-src a.test, script-src b.test", "https://b.test/a.js", "script", "", true, false, false},
		{"base-uri 'none'", "https://b.test/", "base", "", false, false, false},
		{"default-src 'none'", "https://b.test/", "base", "", false, false, true},
	} {
		u, err := url.Parse(c.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := Parse(c.policy).Allows(Request{u, self, c.dest, c.nonce, c.parser, c.redirected}); got != c.want {
			t.Errorf("%q for %s: %v", c.policy, c.url, got)
		}
	}
}

func TestInline(t *testing.T) {
	const sum = "'sha256-a4ayc/80/OGda4BO/1o/V0etpOqiLx1JwB5S3beHW0s='" // of 1
	for _, c := range []struct {
		policy, directive, nonce string
		want                     bool
	}{
		{"img-src 'none'", "script-src-elem", "", true},
		{"script-src 'self'", "script-src-elem", "", false},
		{"default-src 'unsafe-inline'", "script-src-elem", "", true},
		{"script-src 'unsafe-inline' 'nonce-a'", "script-src-elem", "", false},
		{"script-src 'nonce-a'", "script-src-elem", "a", true},
		{"script-src 'nonce-a'", "script-src-attr", "a", false},
		{"style-src 'nonce-a'", "style-src-elem", "a", true},
		{"script-src " + sum, "script-src-elem", "", true},
		{"script-src " + sum, "script-src-attr", "", false},
		{"script-src 'unsafe-hashes' " + sum, "script-src-attr", "", true},
		{"script-src-attr 'none'; script-src 'unsafe-inline'", "script-src-attr", "", false},
	} {
		if got := Parse(c.policy).Inline(c.directive, c.nonce, "1"); got != c.want {
			t.Errorf("%q: %v", c.policy, got)
		}
	}
	if l := Parse("script-src 'self' 'wasm-unsafe-eval'"); l.Eval() || !l.Wasm() {
		t.Error("eval")
	}
}
