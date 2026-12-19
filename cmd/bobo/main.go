// Command bobo is a keyboard-driven, reader-mode terminal browser that
// executes JavaScript in headless Chromium.
package main

import (
	"os"

	"github.com/AriT93/bobo/internal/cli"
)

var version = "dev"

func main() {
	os.Exit(cli.Main(os.Args[1:], version))
}
