// Command bobo is a keyboard-driven, reader-mode terminal browser that
// executes JavaScript in headless Chromium.
package main

import (
	"os"
	"runtime/debug"
	"strings"

	"github.com/AriT93/bobo/internal/cli"
)

// version is set with -ldflags "-X main.version=..." in release builds.
var version = "dev"

func main() {
	os.Exit(cli.Main(os.Args[1:], resolveVersion(version, debug.ReadBuildInfo)))
}

// resolveVersion falls back to the module version recorded by go install
// (for example v0.8.0) when no version was set at link time.
func resolveVersion(v string, info func() (*debug.BuildInfo, bool)) string {
	if v != "dev" {
		return v
	}
	if bi, ok := info(); ok {
		if mv := bi.Main.Version; mv != "" && mv != "(devel)" {
			return strings.TrimPrefix(mv, "v")
		}
	}
	return v
}
