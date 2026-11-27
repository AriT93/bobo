// Command bobo is a keyboard-driven, reader-mode terminal browser that
// executes JavaScript in headless Chromium.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/AriT93/bobo/internal/browser"
	"git.turetzky.org/AriT93/bobo/internal/reader"
	"git.turetzky.org/AriT93/bobo/internal/ui"
)

var version = "dev"

func main() {
	var (
		dump      = flag.Bool("dump", false, "render the page to stdout and exit (no TUI)")
		links     = flag.Bool("links", false, "with -dump, append the numbered link list")
		page      = flag.Bool("page", false, "start in page view instead of reader view")
		width     = flag.Int("width", 80, "maximum text width")
		chrome    = flag.String("chrome", "", "Chromium/Chrome binary (default: auto-detect, or $BOBO_CHROME)")
		noSandbox = flag.Bool("no-sandbox", false, "pass --no-sandbox to Chromium (needed as root)")
		timeout   = flag.Duration("timeout", 30*time.Second, "page load timeout")
		settle    = flag.Duration("settle", 2*time.Second, "extra time for late scripts to change the DOM")
		logPath   = flag.String("log", os.Getenv("BOBO_LOG"), "write browser diagnostics to this file")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: bobo [flags] [url | file | search terms]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println("bobo", version)
		return
	}

	target := strings.Join(flag.Args(), " ")
	mode := reader.Reader
	if *page {
		mode = reader.Page
	}

	var logw io.Writer
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			fatal(err)
		}
		defer f.Close()
		logw = f
	}
	bopts := browser.Options{ExecPath: *chrome, NoSandbox: *noSandbox, Log: logw}

	if *dump {
		if target == "" {
			fatal(fmt.Errorf("-dump needs a URL"))
		}
		if err := runDump(bopts, ui.Normalize(target), mode, *width, *links, *timeout, *settle); err != nil {
			fatal(err)
		}
		return
	}

	var b *browser.Browser
	start := func() (ui.Loader, error) {
		br, err := browser.New(bopts)
		if err != nil {
			return nil, err
		}
		b = br
		return ui.BrowserLoader{B: br, Timeout: *timeout, Settle: *settle}, nil
	}
	m := ui.New(ui.Config{StartURL: target, Mode: mode, MaxWidth: *width, StartLoader: start})
	_, err := tea.NewProgram(m).Run()
	b.Close()
	if err != nil {
		fatal(err)
	}
}

func runDump(bopts browser.Options, url string, mode reader.Mode, width int, withLinks bool, timeout, settle time.Duration) error {
	b, err := browser.New(bopts)
	if err != nil {
		return err
	}
	defer b.Close()
	p, err := b.Load(context.Background(), url, timeout, settle)
	if err != nil {
		return err
	}
	parsed, err := reader.Parse(p.HTML, p.URL, p.Title)
	if err != nil {
		return err
	}
	res := parsed.Render(mode, width, false)
	fmt.Println(res.Title)
	if res.Byline != "" {
		fmt.Println(res.Byline)
	}
	fmt.Println()
	for _, l := range res.Plain {
		fmt.Println(l)
	}
	if withLinks && len(res.Links) > 0 {
		fmt.Println("\nLinks:")
		for _, l := range res.Links {
			fmt.Printf("[%d] %s\n", l.N, l.URL)
		}
	}
	fmt.Fprintf(os.Stderr, "bobo: %s view, %d lines, %d links, %s\n", res.Mode, len(res.Plain), len(res.Links), p.Elapsed.Round(time.Millisecond))
	return nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "bobo:", err)
	os.Exit(1)
}
