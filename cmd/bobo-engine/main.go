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
	"unicode"

	"github.com/AriT93/bobo/engine/broker"
	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/ipc"
)

// version is set with -ldflags "-X main.version=..." in release builds. It must
// be that of bobo.
var version = "dev"

const usage = `usage: bobo-engine COMMAND

bobo starts this program. These commands are for people:
  version    print the version
  check      start a page and describe its sandbox
  dump URL   load a page, run its scripts and print the document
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
	case "broker", "check", "dump":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(stderr)
	c := broker.Config{Version: v}
	f.BoolVar(&c.AllowNoSandbox, "allow-no-sandbox", false, "run pages without isolation, for development only")
	d := dumper{out: stdout, log: stderr}
	if command == "dump" {
		f.BoolVar(&d.scripts, "scripts", false, "keep script elements and event handler attributes")
		f.DurationVar(&d.wait, "wait", 15*time.Second, "how long to wait until the page is quiet")
		f.DurationVar(&d.quiet, "quiet", 400*time.Millisecond, "how long nothing may change")
	}
	if err := f.Parse(args); err != nil {
		return 2
	}
	if command == "dump" && f.NArg() != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	switch command {
	case "check":
		err = check(c, stdout)
	case "dump":
		err = d.dump(c, f.Arg(0))
	default:
		signal.Ignore(syscall.SIGPIPE) // bobo is gone: close the pages first
		err = broker.Serve(c, os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "bobo-engine:", err)
		return 1
	}
	return 0
}

// dumper prints a document, and what else there is to say about it to log.
type dumper struct {
	out, log    io.Writer
	scripts     bool
	wait, quiet time.Duration
}

func (d dumper) dump(c broker.Config, address string) error {
	log := make(chan string, 1000)
	say := func(format string, args ...any) {
		select {
		case log <- fmt.Sprintf(format, args...):
		default: // it must not block the page
		}
	}
	c.OnConsole = func(_ *broker.Page, m ipc.ConsoleMessage) { say("%s: %s", m.Level, m.Text) }
	c.OnNavigate = func(_, _ *broker.Page, n ipc.Navigation) { say("navigation: %s %s", n.Method, n.URL) }
	b, err := broker.New(c)
	if err != nil {
		return err
	}
	written := make(chan struct{})
	go func() {
		for line := range log {
			fmt.Fprintln(d.log, clean(line))
		}
		close(written)
	}()
	err = d.page(b, address, say)
	b.Close()
	close(log)
	<-written
	return err
}

func (d dumper) page(b *broker.Broker, address string, say func(string, ...any)) error {
	ctx, cancel := context.WithTimeout(context.Background(), d.wait)
	defer cancel()
	start := time.Now()
	p, err := b.Open(ctx, address)
	if err != nil {
		return err
	}
	s, err := p.Settle(ctx, d.quiet)
	if err != nil {
		return err
	}
	took := time.Since(start).Round(time.Millisecond)
	doc, err := p.Document(context.Background(), ipc.DocumentParams{Scripts: d.scripts})
	if err != nil {
		return err
	}
	say("%s\ntitle: %s\nstatus %d, loaded %v, quiet %v, %v", doc.URL, doc.Title, doc.Status, s.Loaded, s.Settled, took)
	_, err = io.WriteString(d.out, doc.HTML+"\n")
	return err
}

// clean keeps a page from controlling the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && !unicode.IsPrint(r) {
			return '\ufffd'
		}
		return r
	}, s)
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
