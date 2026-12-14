package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"git.turetzky.org/bobo/bobo/internal/archive"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/pagecache"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/render"
	"git.turetzky.org/bobo/bobo/internal/siterules"
	"git.turetzky.org/bobo/bobo/internal/warm"
	"github.com/charmbracelet/x/term"
)

// runServe is bobo -serve. It starts Chromium once and serves dump requests
// until the idle timeout or a signal.
func runServe(bopts browser.Options, idle time.Duration, archives archive.Client) error {
	dir, err := warm.Dir()
	if err != nil {
		return err
	}
	host, err := browser.NewHost(bopts)
	if err != nil {
		return err
	}
	defer host.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ready := func(path string) {
		fmt.Fprintf(os.Stderr, "bobo: serving on %s, exits after %s idle\n", path, idle)
	}
	return warm.Serve(ctx, warm.Config{Dir: dir, Idle: idle, Handler: warmHandler(host, archives), Ready: ready})
}

// warmHandler serves disk snapshots and opens an isolated browser context
// for live loads. The request's credentials last only for that request.
func warmHandler(host *browser.Host, archives archive.Client) warm.Handler {
	return func(ctx context.Context, req warm.Request) warm.Response {
		if req.ReleaseProfile {
			// NewHost always uses an ephemeral profile. No release is needed.
			return warm.Response{}
		}
		var out, errb bytes.Buffer
		err := warmDump(ctx, host, req, &out, &errb, archives)
		resp := warm.Response{Stdout: out.Bytes(), Stderr: errb.Bytes()}
		if err != nil {
			resp.ExitCode, resp.Error = exitCode(err), err.Error()
		}
		return resp
	}
}

func warmDump(ctx context.Context, host *browser.Host, req warm.Request, out, errw io.Writer, archives archive.Client) error {
	if len(req.URLs) == 0 || req.Width <= 0 || req.Timeout <= 0 || req.Settle < 0 ||
		req.MaxChars < 0 || req.Offset < 0 || (req.Markdown && req.JSON) || req.WaitLogin < 0 ||
		(req.HTML && (req.JSON || req.Markdown || req.Links || req.LinksOnly)) || req.MaxAge < 0 ||
		(req.CacheDir != "" && (!filepath.IsAbs(req.CacheDir) || req.CacheMaxBytes <= 0)) {
		return cliError{2, errors.New("bad dump request")}
	}
	archiveMode := firstNonEmpty(req.Archive, "off")
	if !validArchiveMode(archiveMode) {
		return cliError{2, errors.New("-archive accepts off, auto, or always")}
	}
	docOpts, err := pdfOptions(req.PDFLayout, req.Pages, req.PDFToText)
	if err != nil {
		return err
	}
	sel, err := dumpSelector(req.HasSelect, req.Select)
	if err != nil {
		return err
	}
	mode := reader.Reader
	if req.Page {
		mode = reader.Page
	}
	// The credentials live only in this closure.
	creds := map[string]string{}
	if req.AuthUser != nil {
		creds["BOBO_AUTH_USER"] = *req.AuthUser
	}
	if req.AuthPass != nil {
		creds["BOBO_AUTH_PASS"] = *req.AuthPass
	}
	for _, p := range req.LocalAccess {
		if browser.ValidOriginPattern(p) != nil {
			return cliError{2, errors.New("bad dump request")}
		}
	}
	// Browser events arrive on other goroutines; stop them before the
	// response is sent.
	events := newDumpEvents(errw)
	defer events.close()
	errw = events
	da := newDumpAuthWithOrigins(req.URLs[0], req.AuthOrigins)
	da.lookup = func(k string) (string, bool) { v, ok := creds[k]; return v, ok }
	policy := pagecache.Policy{Dir: req.CacheDir, MaxAge: req.MaxAge, MaxBytes: req.CacheMaxBytes, Offline: req.Offline}
	env := dumpIO{ctx: ctx, out: out, errw: errw, cache: policy, archive: archives, documents: docOpts, open: func() (*browser.Browser, error) {
		if !host.Alive() {
			return nil, errors.New("warm browser is gone; start bobo -serve again")
		}
		return host.NewSession(browser.Options{AllowHeavyResources: req.AllowHeavy, Documents: docOpts, Auth: da.handle,
			LocalAccess: req.LocalAccess, OnEvent: events.handle, AuthBlocked: func(c browser.AuthChallenge) {
				fmt.Fprintf(errw, "bobo: blocked sign-in request from %s (not the page requested)\n", c.Origin)
			}})
	}}
	do := dumpOpts{links: req.Links, linksOnly: req.LinksOnly, sel: sel, archiveMode: archiveMode,
		paging: dumpPaging{limit: req.MaxChars, offset: req.Offset}, requirePDF: req.Pages != nil, controls: req.Controls, waitLogin: req.WaitLogin}
	if req.Do != "" {
		if req.Batch || req.Offline || archiveMode != "off" {
			return cliError{2, errors.New("-do needs one live page")}
		}
		if do.actions, err = parseActions(req.Do); err != nil {
			return err
		}
	}
	if req.Controls && (req.Links || req.LinksOnly || req.Markdown || req.HTML || req.Offline) {
		return cliError{2, errors.New("bad dump request")}
	}
	if req.Markdown {
		do.format = "md"
	}
	if req.Site != nil {
		rules, err := siterules.Compile(req.Site.Rules)
		if err != nil {
			return cliError{2, err}
		}
		do.siteRules, do.siteOverrides = rules, req.Site.Overrides
	}
	if req.HTML {
		do.format = "html"
	}
	if req.Batch {
		return runDumpBatch(env, req.URLs, mode, req.Width, do, req.JSON, req.Timeout, req.Settle, req.WaitFor, da)
	}
	return runDump(env, req.URLs[0], mode, req.Width, do, req.JSON, req.Timeout, req.Settle, req.WaitFor, da)
}

// replayWarm writes a daemon's result the way a private dump would have.
func replayWarm(resp *warm.Response) error {
	stdout := io.Writer(os.Stdout)
	if term.IsTerminal(os.Stdout.Fd()) {
		stdout = sanitizedWriter{os.Stdout}
	}
	if _, err := stdout.Write(resp.Stdout); err != nil {
		return cliError{3, fmt.Errorf("write output: %w", err)}
	}
	_, _ = io.WriteString(os.Stderr, render.Sanitize(string(resp.Stderr)))
	if resp.ExitCode != 0 {
		return cliError{resp.ExitCode, errors.New(resp.Error)}
	}
	return nil
}
