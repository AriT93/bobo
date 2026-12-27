// Command bobo-engine runs web pages for bobo in processes of their own. bobo
// starts it. See engine/broker/README.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/AriT93/bobo/engine/broker"
	"github.com/AriT93/bobo/engine/content"
)

// version is set with -ldflags "-X main.version=..." in release builds. It must
// be that of bobo.
var version = "dev"

const usage = `usage: bobo-engine COMMAND

bobo starts this program. Two commands are for people:
  version   print the version
  check     start a page and describe its sandbox
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	v := resolveVersion()
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "content":
		return content.Main(v, args)
	case "version", "-version", "--version":
		fmt.Fprintln(stdout, v)
		return 0
	case "broker", "check":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(stderr)
	c := broker.Config{Version: v}
	f.BoolVar(&c.AllowNoSandbox, "allow-no-sandbox", false, "run pages without isolation, for development only")
	if err := f.Parse(args); err != nil {
		return 2
	}
	var err error
	if command == "check" {
		err = check(c, stdout)
	} else {
		signal.Ignore(syscall.SIGPIPE) // bobo is gone: close the pages first
		err = broker.Serve(c, os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "bobo-engine:", err)
		return 1
	}
	return 0
}

func check(c broker.Config, out io.Writer) error {
	b, err := broker.New(c)
	if err != nil {
		return err
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	p, err := b.Open(ctx, "about:blank")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "sandbox %s\nstarted in %v\n", p.Sandbox(), time.Since(start).Round(time.Millisecond))
	return nil
}

// resolveVersion falls back to the module version that go install records.
func resolveVersion() string {
	if version == "dev" {
		if i, ok := debug.ReadBuildInfo(); ok && i.Main.Version != "" && i.Main.Version != "(devel)" {
			return strings.TrimPrefix(i.Main.Version, "v")
		}
	}
	return version
}
