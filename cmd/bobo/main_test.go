package main

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	info := func(v string, ok bool) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, ok
		}
	}
	for _, tt := range []struct {
		name, linked, module string
		ok                   bool
		want                 string
	}{
		{"linker wins", "0.8.0", "v0.9.0", true, "0.8.0"},
		{"go install", "dev", "v0.8.0", true, "0.8.0"},
		{"pseudo version", "dev", "v0.8.1-0.20261219210000-abcdef123456", true, "0.8.1-0.20261219210000-abcdef123456"},
		{"local build", "dev", "(devel)", true, "dev"},
		{"no build info", "dev", "", false, "dev"},
	} {
		if got := resolveVersion(tt.linked, info(tt.module, tt.ok)); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
