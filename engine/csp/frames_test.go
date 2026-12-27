package csp

import (
	"testing"

	"github.com/AriT93/bobo/engine/url"
)

func TestMayFrame(t *testing.T) {
	const a, b, evil = "https://a.test", "https://b.test", "https://evil.test"
	u, _ := url.Parse(a+"/page", nil)
	for _, c := range []struct {
		policy    string
		header    []string
		ancestors []string
		want      bool
	}{
		{"", nil, []string{b}, true},
		{"", []string{"DENY"}, []string{a}, false},
		{"", []string{" sameorigin "}, []string{a}, true},
		{"", []string{"SAMEORIGIN"}, []string{b}, false},
		{"", []string{"SAMEORIGIN"}, []string{a, b}, false},
		{"", []string{"SAMEORIGIN"}, []string{"null"}, false},
		{"", []string{"SAMEORIGIN", "SAMEORIGIN"}, []string{a}, true},
		{"", []string{"SAMEORIGIN, DENY"}, []string{a}, false},
		{"", []string{"SAMEORIGIN", "x"}, []string{a}, false},
		{"", []string{"ALLOW-FROM https://b.test"}, []string{evil}, true},
		{"", []string{"a", "b"}, []string{evil}, true},
		{"frame-ancestors 'none'", nil, []string{a}, false},
		{"frame-ancestors 'self'", nil, []string{a}, true},
		{"frame-ancestors 'self'", nil, []string{a, evil}, false},
		{"frame-ancestors 'self' https://b.test/other", nil, []string{b}, true},
		{"frame-ancestors *", nil, []string{evil}, true},
		{"frame-ancestors *", nil, []string{"null"}, false},
		{"frame-ancestors *", []string{"DENY"}, []string{evil}, true},
		{"frame-ancestors https://b.test, frame-ancestors 'self'", nil, []string{b}, false},
		{"frame-ancestors", nil, []string{a}, false},
		{"default-src 'none'", nil, []string{evil}, true},
		{"default-src 'none'", []string{"DENY"}, []string{evil}, false},
	} {
		if got := Parse(c.policy).MayFrame(c.header, u, c.ancestors); got != c.want {
			t.Errorf("%q %q in %q: %v", c.policy, c.header, c.ancestors, got)
		}
	}
}

func TestSandbox(t *testing.T) {
	if s := ParseSandbox(""); s != SandboxAll {
		t.Error(s)
	}
	if s := ParseSandbox("Allow-Scripts allow-same-origin x"); s&(SandboxScripts|SandboxOrigin) != 0 || s&SandboxTop == 0 || s&SandboxPopups == 0 {
		t.Error(s)
	}
	if s := ParseSandbox("allow-top-navigation-by-user-activation"); s&SandboxTop == 0 || s&SandboxTopByUser != 0 {
		t.Error(s)
	}
	if s := Parse("sandbox allow-scripts, sandbox allow-forms").Sandbox(); s != SandboxAll {
		t.Error(s)
	}
	if s := Parse("default-src *").Sandbox(); s != 0 {
		t.Error(s)
	}
	if s := Parse("sandbox allow-scripts").WithoutMeta().Sandbox(); s != 0 {
		t.Error("from a meta element", s)
	}
}
