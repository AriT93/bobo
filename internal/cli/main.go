// Package cli implements the bobo command.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	flagpkg "flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"git.turetzky.org/ari/bobo/internal/archive"
	"git.turetzky.org/ari/bobo/internal/botcheck"
	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/export"
	"git.turetzky.org/ari/bobo/internal/history"
	"git.turetzky.org/ari/bobo/internal/images"
	"git.turetzky.org/ari/bobo/internal/kitty"
	"git.turetzky.org/ari/bobo/internal/pagecache"
	"git.turetzky.org/ari/bobo/internal/pdf"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/secrets"
	"git.turetzky.org/ari/bobo/internal/siterules"
	"git.turetzky.org/ari/bobo/internal/tour"
	"git.turetzky.org/ari/bobo/internal/ui"
	"git.turetzky.org/ari/bobo/internal/warm"
)

// Main runs the command and returns its process exit code.
func Main(args []string, version string) int {
	err := run(args, version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bobo:", err)
	}
	return exitCode(err)
}

func run(args []string, version string) error {
	flag := flagpkg.NewFlagSet("bobo", flagpkg.ContinueOnError)
	var (
		blockResources = flag.Bool("block-resources", true, "block Chromium image, media and font requests")
		jsonOut        = flag.Bool("json", false, "with -dump, emit one JSON object")
		format         = flag.String("format", "plain", "with -dump, output format: plain, md, html, or org (org also saves a file)")
		dump           = flag.Bool("dump", false, "render the page to stdout and exit (no TUI)")
		login          = flag.Bool("login", false, "sign in with visible Chrome on a persistent profile")
		maxChars       = flag.Int("max-chars", 0, "with -dump, limit each text or Markdown body to N characters, cut at a line boundary where possible")
		offset         = flag.Int("offset", 0, "with -dump, start at character K, rounded down to the start of its line")
		links          = flag.Bool("links", false, "with -dump, append the numbered link list")
		linksOnly      = flag.Bool("links-only", false, "with -dump, print only the numbered links (\"N URL text\"); JSON omits text")
		selectCSS      = flag.String("select", "", "with -dump, render only elements matching this CSS selector (page view; overrides site selection)")
		controls       = flag.Bool("controls", false, "with -dump, list numbered links and form controls (page view); JSON adds controls")
		doArg          = flag.String("do", "", "with -dump, run ';'-separated actions (fill N=TEXT, select N=VALUE, check N, uncheck N, click N, submit N, wait CSS, waitnav [DURATION]), then dump the result; write \\; for a literal ';'")

		waitLogin    = flag.Duration("wait-login", defaultWaitLogin, "watch a sign-in page this long for script navigations (TUI), and the default for -do waitnav; $BOBO_WAIT_LOGIN")
		page         = flag.Bool("page", false, "start in page view (overrides the site rule’s view)")
		center       = flag.Bool("center", false, "center the text column in the interactive reader; $BOBO_CENTER")
		pdfLayout    = flag.Bool("pdf-layout", false, "preserve PDF columns and tables; $BOBO_PDF_LAYOUT")
		pagesArg     = flag.String("pages", "", "with -dump on a PDF, extract pages N or N-M")
		width        = flag.Int("width", 80, "maximum text width")
		chrome       = flag.String("chrome", "", "Chromium/Chrome binary (default: auto-detect, or $BOBO_CHROME)")
		search       = flag.String("search", "", "search URL with one %s for the query (default DuckDuckGo HTML); $BOBO_SEARCH")
		noSandbox    = flag.Bool("no-sandbox", false, "pass --no-sandbox to Chromium (needed as root)")
		yankMarkers  = flag.Bool("yank-markers", false, "keep numbered link markers when yanking a visual selection")
		imagesArg    = flag.String("images", "auto", "inline images: auto (probe for Kitty graphics), on, or off; $BOBO_IMAGES")
		colorsArg    = flag.String("colors", "auto", "color depth: auto, truecolor, 256, 16, or none (none keeps bold and reverse); $BOBO_COLORS")
		timeout      = flag.Duration("timeout", 30*time.Second, "page load timeout")
		settle       = flag.Duration("settle", 2*time.Second, "extra time for late scripts to change the DOM (overrides site timing)")
		logPath      = flag.String("log", os.Getenv("BOBO_LOG"), "write browser diagnostics to this file")
		profile      = flag.String("profile", "", "keep cookies/sessions in this directory between runs (\"default\" = $XDG_STATE_HOME/bobo/profile); empty is ephemeral")
		urlsFrom     = flag.String("urls-from", "", "with -dump, read URLs (one per line, blank lines ignored) from this file, or - for stdin; output is one JSON object per URL with -json")
		waitFor      = flag.String("wait-for", "", "with -dump, wait for a CSS selector up to -timeout; an empty value clears a site wait selector")
		archiveMode  = flag.String("archive", "off", "with -dump, use Wayback snapshots: off, auto, or always")
		capture      = flag.Bool("capture", false, "with -dump -format org, also open the saved file in Emacs via $BOBO_EMACSCLIENT")
		serve        = flag.Bool("serve", false, "run a warm browser daemon that -dump reuses (Unix socket in a per-user 0700 directory)")
		serveIdle    = flag.Duration("serve-idle", warm.DefaultIdle, "with -serve, exit after this long with no requests")
		noServe      = flag.Bool("no-serve", false, "with -dump, do not use the warm browser daemon")
		maxAge       = flag.Duration("max-age", 0, "reuse disk snapshots up to this age (default: 0 for dumps, 1h in the TUI); $BOBO_MAX_AGE")
		offline      = flag.Bool("offline", false, "read pages only from disk cache, regardless of age")
		noCache      = flag.Bool("no-cache", false, "disable disk cache reads and writes")
		showVer      = flag.Bool("version", false, "print version and exit")
		private      = flag.Bool("private", envBool("BOBO_PRIVATE"), "do not read or write history; $BOBO_PRIVATE=1")
		historyList  = flag.Bool("history", false, "print visited pages (time URL title), newest first, and exit")
		historyClear = flag.Bool("history-clear", false, "delete the history file and exit")
		configPath   = flag.String("config", "", "config file (default $XDG_CONFIG_HOME/bobo/config.toml; none disables it); $BOBO_CONFIG")
		printCfg     = flag.Bool("print-config", false, "print the effective config with the source of each value, then exit")
		later        = flag.Bool("later", false, "add the URLs (or -urls-from) to the read-later tour and exit")
		tourStart    = flag.Bool("tour", false, "start the TUI at the next tour item, removing it from the tour")
		tourList     = flag.Bool("tour-list", false, "print the tour (URL title), next first, and exit")
		tourClear    = flag.Bool("tour-clear", false, "delete the tour file and exit")
	)
	secretsProvider := flag.String("secrets-provider", secrets.ProviderAuto, "interactive password manager: 1password, keepassxc, or auto; $BOBO_SECRETS_PROVIDER")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: bobo [flags] [url | file | search terms]\n\n")
		flag.PrintDefaults()
	}
	if err := flag.Parse(args); err != nil {
		if errors.Is(err, flagpkg.ErrHelp) {
			return nil
		}
		return cliError{2, err}
	}
	set := map[string]bool{}
	flag.Visit(func(f *flagpkg.Flag) { set[f.Name] = true })
	var loginURL string
	if *login {
		if *private {
			return cliError{2, errors.New("-login cannot be combined with -private or BOBO_PRIVATE")}
		}
		for name := range set {
			switch name {
			case "login", "private", "profile", "chrome", "config", "no-sandbox":
			default:
				return cliError{2, fmt.Errorf("-login cannot be combined with -%s", name)}
			}
		}
		var err error
		loginURL, err = loginTarget(flag.Args())
		if err != nil {
			return err
		}
		if err := checkLoginDisplay(runtime.GOOS, os.Getenv); err != nil {
			return cliError{2, err}
		}
	}
	if *showVer {
		fmt.Println("bobo", version)
		return nil
	}
	if *historyList || *historyClear {
		if (*historyList && *historyClear) || *dump || *serve || flag.NArg() > 0 || *later || *tourStart || *tourList || *tourClear {
			return cliError{2, fmt.Errorf("-history and -history-clear take no URL and no other mode")}
		}
		if *private {
			return cliError{2, fmt.Errorf("history is off with -private or BOBO_PRIVATE")}
		}
		path, err := history.DefaultPath()
		if err != nil {
			return err
		}
		return historyCmd(os.Stdout, os.Stderr, history.New(path, false), *historyClear)
	}
	cfg, err := loadSettings(set, flagValues{config: *configPath, images: *imagesArg, colors: *colorsArg,
		profile: *profile, search: *search, secretsProvider: *secretsProvider, width: *width, maxAge: *maxAge, center: *center, pdfLayout: *pdfLayout, waitLogin: *waitLogin}, os.Getenv)
	if err != nil {
		return err
	}
	for _, w := range cfg.warnings {
		fmt.Fprintln(os.Stderr, "bobo:", w)
	}
	if *login {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return loginCommand(ctx, loginURL, cfg.profile.value, browser.Options{ExecPath: *chrome, NoSandbox: *noSandbox},
			os.Stdout, browser.VisibleLogin)
	}
	if *printCfg {
		return printConfig(os.Stdout, cfg)
	}
	*width, _ = strconv.Atoi(cfg.width.value)
	*center, _ = strconv.ParseBool(cfg.center.value)
	*pdfLayout = cfg.pdfLayout.value == "true"
	*waitLogin, _ = time.ParseDuration(cfg.waitLogin.value)
	if set["pages"] && !*dump {
		return cliError{2, fmt.Errorf("-pages requires -dump on a PDF")}
	}
	var pages *string
	if set["pages"] {
		pages = pagesArg
	}
	docOpts, err := pdfOptions(*pdfLayout, pages, nil)
	if err != nil {
		return err
	}

	if n := countTrue(*later, *tourStart, *tourList, *tourClear); n > 0 {
		if n > 1 || *dump || *serve || *historyList || *historyClear {
			return cliError{2, fmt.Errorf("-later, -tour, -tour-list and -tour-clear do not combine with each other or another mode")}
		}
		if (*tourStart || *tourList || *tourClear) && (flag.NArg() > 0 || *urlsFrom != "") {
			return cliError{2, fmt.Errorf("-tour, -tour-list and -tour-clear take no URL")}
		}
		if !*tourStart {
			path, err := tour.DefaultPath()
			if err != nil {
				return err
			}
			store := tour.New(path)
			switch {
			case *later:
				urls, err := laterTargets(flag.Args(), *urlsFrom, os.Stdin)
				if err != nil {
					return err
				}
				return laterCmd(os.Stderr, store, urls)
			case *tourList:
				return tourListCmd(os.Stdout, store)
			default:
				if err := store.Clear(); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "bobo: cleared", store.Path())
				return nil
			}
		}
	}

	if *jsonOut && !*dump {
		return cliError{2, fmt.Errorf("-json requires -dump")}
	}
	if (*serve && (*offline || *dump || flag.NArg() > 0 || *profile != "" || *urlsFrom != "")) || (*noServe && !*dump) {
		return cliError{2, fmt.Errorf("-serve takes no URL, -offline, -dump or -profile; -no-serve requires -dump")}
	}

	if *waitFor != "" && !*dump {
		return cliError{2, fmt.Errorf("-wait-for requires -dump")}
	}

	formatSet, selectSet, archiveSet := set["format"], set["select"], set["archive"]
	maxCharsSet := set["max-chars"]
	pagingSet := maxCharsSet || set["offset"]
	if (archiveSet && !*dump) || !validArchiveMode(*archiveMode) {
		return cliError{2, fmt.Errorf("-archive requires -dump and accepts off, auto, or always")}
	}
	if *offline && *archiveMode != "off" {
		return cliError{2, fmt.Errorf("-archive needs the network and cannot be combined with -offline")}
	}
	if (*format != "plain" && *format != "md" && *format != "html" && *format != "org") || (formatSet && !*dump) || (*jsonOut && formatSet) {
		return cliError{2, fmt.Errorf("-format requires -dump, accepts plain, md, html, or org, and cannot be combined with -json")}
	}
	if pagingSet && (!*dump || *format == "org" || (maxCharsSet && *maxChars <= 0) || *offset < 0) {
		return cliError{2, fmt.Errorf("-max-chars and -offset require a plain, Markdown, HTML, or JSON dump; -max-chars must be positive and -offset nonnegative")}
	}
	if (*links || *linksOnly) && *format == "html" {
		return cliError{2, fmt.Errorf("-links and -links-only cannot be combined with -format html")}
	}
	if (*linksOnly || selectSet) && !*dump {
		return cliError{2, fmt.Errorf("-links-only and -select require -dump")}
	}
	if (*linksOnly || selectSet) && *format == "org" {
		return cliError{2, fmt.Errorf("-links-only and -select cannot be combined with -format org")}
	}
	var actions []doAction
	if set["do"] {
		if !*dump {
			return cliError{2, fmt.Errorf("-do requires -dump")}
		}
		if *offline || *archiveMode != "off" || *format == "org" || *urlsFrom != "" {
			return cliError{2, fmt.Errorf("-do needs a live page and cannot be combined with -offline, -archive, -format org or -urls-from")}
		}
		var err error
		if actions, err = parseActions(*doArg); err != nil {
			return err
		}
	}
	if *controls {
		if !*dump {
			return cliError{2, fmt.Errorf("-controls requires -dump")}
		}
		if *offline || *links || *linksOnly || formatSet {
			return cliError{2, fmt.Errorf("-controls needs a live page and cannot be combined with -offline, -links, -links-only or -format")}
		}
		// Numbers match page view.
		*page = true
		set["page"] = true
	}
	var client []string
	if *capture {
		if !*dump || *format != "org" {
			return cliError{2, fmt.Errorf("-capture requires -dump -format org")}
		}
		if client = ui.ClientArgv(cfg.emacs.value); len(client) == 0 {
			return cliError{2, fmt.Errorf("-capture needs BOBO_EMACSCLIENT set to the emacsclient command")}
		}
	}
	sel, err := dumpSelector(selectSet, *selectCSS)
	if err != nil {
		return err
	}
	if *urlsFrom != "" && !*dump {
		return cliError{2, fmt.Errorf("-urls-from requires -dump")}
	}
	if *urlsFrom != "" && flag.NArg() > 0 {
		return cliError{2, fmt.Errorf("-urls-from cannot be combined with URL arguments")}
	}
	target := strings.Join(flag.Args(), " ")
	var batch []string
	if *dump {
		var err error
		if batch, err = dumpTargets(flag.Args(), *urlsFrom, os.Stdin); err != nil {
			return err
		}
		if len(batch) == 0 && *urlsFrom == "" && strings.TrimSpace(target) == "" {
			return cliError{2, fmt.Errorf("-dump needs a URL")}
		}
		if actions != nil && len(batch) > 1 {
			return cliError{2, fmt.Errorf("-do takes one URL, got %d", len(batch))}
		}
		if actions != nil && len(batch) == 1 {
			target, batch = batch[0], nil
		}
		if *format == "org" {
			if len(batch) > 1 {
				return cliError{2, fmt.Errorf("-format org accepts one URL, got %d", len(batch))}
			}
			if len(batch) == 1 {
				target, batch = batch[0], nil
			}
		}
	}
	// A web search never returns a PDF, so fail before loading it.
	if *dump && pages != nil && batch == nil && ui.IsSearch(target) {
		return cliError{2, fmt.Errorf("-pages requires a PDF; %q is not a URL or an existing file", strings.TrimSpace(target))}
	}
	if *width <= 0 || *timeout <= 0 || *settle < 0 {
		return cliError{2, fmt.Errorf("width and timeout must be positive; settle must be nonnegative")}
	}
	colors, ok := colorProfile(cfg.colors.value, os.Getenv("TERM"))
	if !ok {
		return cliError{2, fmt.Errorf("-colors accepts auto, truecolor, 256, 16, or none")}
	}
	siteOverrides := siterules.Overrides{View: set["page"], WaitFor: set["wait-for"], Settle: set["settle"], Select: selectSet}
	mode := reader.Reader
	if *page {
		mode = reader.Page
	}

	var logw io.Writer
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		logw = f
	}
	// The daemon has no profile, so -serve ignores one from the config file.
	profileArg := cfg.profile.value
	if *serve {
		profileArg = ""
	}
	var profileDir string
	if !*offline {
		profileDir, err = browser.ResolveProfile(profileArg)
		if err != nil {
			return cliError{2, err}
		}
	}
	bopts := browser.Options{AllowHeavyResources: !*blockResources, ExecPath: *chrome, NoSandbox: *noSandbox, ProfileDir: profileDir, Log: logw, Documents: docOpts,
		LocalAccess: cfg.localAccess}

	if *serve {
		return runServe(bopts, *serveIdle, version)
	}
	// Profile sessions never read or write the disk cache.
	policy, err := cachePolicy(*dump, *offline, *noCache || profileArg != "", cfg.cacheMaxAge, cfg.cacheMaxSize)
	if err != nil {
		return cliError{2, err}
	}
	do := dumpOpts{links: *links, linksOnly: *linksOnly, sel: sel, capture: client, format: *format, archiveMode: *archiveMode, exportDir: cfg.exportDir.value, siteRules: cfg.siteRules, siteOverrides: siteOverrides,
		paging: dumpPaging{limit: *maxChars, offset: *offset}, requirePDF: pages != nil, controls: *controls, actions: actions, waitLogin: *waitLogin}
	if *dump && !*noServe && *format != "org" && profileArg == "" {
		urls := batch
		if urls == nil {
			urls = []string{ui.Normalize(target)}
		}
		req := warm.Request{URLs: urls, Batch: batch != nil, Page: *page, Width: *width, Timeout: *timeout, Settle: *settle,
			WaitFor: *waitFor, Archive: *archiveMode, Links: *links, LinksOnly: *linksOnly, HasSelect: selectSet, Select: *selectCSS, JSON: *jsonOut, AllowHeavy: !*blockResources,
			Markdown: do.format == "md", HTML: do.format == "html", MaxChars: do.paging.limit, Offset: do.paging.offset,
			MaxAge: policy.MaxAge, Offline: policy.Offline, CacheDir: policy.Dir, CacheMaxBytes: policy.MaxBytes,
			Controls: *controls, Do: *doArg}
		// Unset, these keep the older protocol for an older daemon.
		req.LocalAccess = cfg.localAccess
		if set["do"] {
			req.WaitLogin = *waitLogin
		}
		if len(cfg.siteSpecs) > 0 {
			req.Site = &warm.SiteOptions{Rules: cfg.siteSpecs, Overrides: siteOverrides}
		}
		pdftotext := os.Getenv("BOBO_PDFTOTEXT")
		req.PDFLayout, req.Pages, req.PDFToText = *pdfLayout, pages, &pdftotext
		if u, ok := os.LookupEnv("BOBO_AUTH_USER"); ok {
			req.AuthUser = &u
		}
		if p, ok := os.LookupEnv("BOBO_AUTH_PASS"); ok {
			req.AuthPass = &p
		}
		if resp, err := warm.Do(req); err == nil {
			return replayWarm(resp)
		}
	}
	events := newDumpEvents(os.Stderr)
	defer events.close()
	stdio := dumpIO{out: os.Stdout, errw: events, cache: policy, documents: docOpts, open: func() (*browser.Browser, error) { return browser.New(bopts) },
		archive: archive.Client{Version: version}}

	if *dump {
		target := ui.Normalize(target)
		da := newDumpAuth(target)
		bopts.Auth = da.handle
		bopts.OnEvent = events.handle
		bopts.AuthBlocked = func(c browser.AuthChallenge) {
			fmt.Fprintf(os.Stderr, "bobo: blocked sign-in request from %s (not the page requested)\n", c.Origin)
		}
		if batch != nil {
			return runDumpBatch(stdio, batch, mode, *width, do, *jsonOut, *timeout, *settle, *waitFor, da)
		}
		return runDump(stdio, target, mode, *width, do, *jsonOut, *timeout, *settle, *waitFor, da)
	}
	broker := ui.NewAuthBroker()
	bopts.Auth, bopts.AuthBlocked = broker.Handle, broker.Blocked
	uiEvents := ui.NewEventBroker()
	bopts.OnEvent = uiEvents.Handle

	owner := &browserOwner{open: func() (ui.Loader, closer, error) {
		br, err := browser.New(bopts)
		if err != nil {
			return nil, nil, err
		}
		return ui.BrowserLoader{B: br, Timeout: *timeout, Settle: *settle}, br, nil
	}}
	start := owner.Start
	loginCtx, cancelLogin := context.WithCancel(context.Background())
	defer cancelLogin()
	loginErr := visibleLoginAvailability(*private, *offline, profileDir)
	var visibleLogin func(string) error
	if loginErr == nil {
		visibleLogin = func(target string) error {
			return owner.signIn(loginCtx, func() error {
				return browser.VisibleLogin(loginCtx, bopts, target)
			})
		}
	}
	imgMode, ok := ui.ParseImageMode(cfg.images.value)
	if !ok {
		return cliError{2, fmt.Errorf("-images accepts auto, on, or off")}
	}
	m := ui.New(ui.Config{StartURL: target, Mode: mode, MaxWidth: *width, Center: *center, StartLoader: start, Documents: docOpts, Vault: secrets.NewVault(cfg.secretsProvider.value),
		VisibleLogin: visibleLogin, VisibleLoginError: loginErr,
		SiteRules: cfg.siteRules, SiteOverrides: siteOverrides,
		Auth: broker, Cache: policy, YankMarkers: *yankMarkers, Images: imgMode, ImageFetcher: &images.Fetcher{UserAgent: browser.DefaultUserAgent()},
		History:   openHistory(*private),
		Archive:   (archive.Client{Version: version}).Closest,
		ExportDir: cfg.exportDir.value, EmacsClient: cfg.emacs.value,
		Inbox: cfg.inbox.value, InboxViaEmacs: cfg.inboxViaEmacs.value == "true",
		Tour: openTour(), StartTour: *tourStart,
		Commands: cfg.commands, Opener: cfg.opener.value,
		Subscribe: cfg.subscribe.value, Events: uiEvents, WaitLogin: *waitLogin})
	var popts []tea.ProgramOption
	if colors != nil {
		popts = append(popts, tea.WithColorProfile(*colors))
	}
	_, err = tea.NewProgram(m, popts...).Run()
	cancelLogin()
	owner.Close()
	return err
}

// openHistory returns the TUI's history store, compacted, or nil when
// history is off or has no home.
func openHistory(private bool) *history.Store {
	if private {
		return nil
	}
	path, err := history.DefaultPath()
	if err != nil {
		return nil
	}
	h := history.New(path, false)
	_ = h.Compact() // a failed compaction leaves the file as it was
	return h
}

// openTour returns the TUI's tour store, compacted, or nil when there is
// no state directory.
func openTour() *tour.Store {
	path, err := tour.DefaultPath()
	if err != nil {
		return nil
	}
	t := tour.New(path)
	_ = t.Compact() // a failed compaction leaves the file as it was
	return t
}

// laterTargets returns the URLs for -later: the arguments, each of which
// must be a URL, file or host, or the lines of -urls-from.
func laterTargets(args []string, urlsFrom string, stdin io.Reader) ([]string, error) {
	if urlsFrom != "" {
		if len(args) > 0 {
			return nil, cliError{2, fmt.Errorf("-urls-from cannot be combined with URL arguments")}
		}
		return dumpTargets(nil, urlsFrom, stdin)
	}
	if len(args) == 0 {
		return nil, cliError{2, fmt.Errorf("-later needs a URL")}
	}
	urls := normalizeURLs(args)
	if urls == nil {
		return nil, cliError{2, fmt.Errorf("-later takes URLs, files or hosts, not search words")}
	}
	return urls, nil
}

// laterCmd queues urls at the tail of the tour.
func laterCmd(errw io.Writer, store *tour.Store, urls []string) error {
	now := time.Now()
	items := make([]tour.Item, 0, len(urls))
	for _, u := range urls {
		if !tour.Queueable(u) {
			fmt.Fprintf(errw, "bobo: not queued (credentials in URL): %s\n", redactUserinfo(u))
			continue
		}
		items = append(items, tour.Item{Time: now, URL: u})
	}
	added, total, err := store.Add(items)
	if err != nil {
		return err
	}
	fmt.Fprintf(errw, "bobo: queued %d (tour: %d)\n", added, total)
	return nil
}

// tourListCmd prints the tour, next first, one "URL title" line per item.
func tourListCmd(out io.Writer, store *tour.Store) error {
	items, err := store.List()
	if err != nil {
		return err
	}
	var sb strings.Builder
	for _, it := range items {
		sb.WriteString(strings.TrimRight(it.URL+" "+it.Title, " ") + "\n")
	}
	_, err = io.WriteString(out, sb.String())
	return err
}

// redactUserinfo drops the user name and password from a URL for display.
func redactUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func countTrue(bs ...bool) int {
	n := 0
	for _, b := range bs {
		if b {
			n++
		}
	}
	return n
}

// historyCmd prints the history, newest first and one line per URL, or
// deletes it when clear is set.
func historyCmd(out, errw io.Writer, h *history.Store, clear bool) error {
	if clear {
		if err := h.Clear(); err != nil {
			return err
		}
		fmt.Fprintln(errw, "bobo: cleared", h.Path())
		return nil
	}
	entries, err := h.Latest()
	if err != nil {
		return err
	}
	var sb strings.Builder
	for _, e := range entries {
		line := e.Time.Format(time.RFC3339) + " " + e.URL
		if t := strings.Join(strings.Fields(e.Title), " "); t != "" {
			line += " " + t
		}
		sb.WriteString(line + "\n")
	}
	_, err = io.WriteString(out, sb.String())
	return err
}

// envBool reports whether the environment variable is set to a true value.
func envBool(name string) bool {
	v, err := strconv.ParseBool(os.Getenv(name))
	return err == nil && v
}

// colorProfile maps a -colors value to the profile Bubble Tea renders with.
// It returns nil for auto, which leaves detection to Bubble Tea, except on
// the Linux console, which gets 16 colors. ok is false for unknown values.
func colorProfile(v, term string) (p *colorprofile.Profile, ok bool) {
	var cp colorprofile.Profile
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto":
		if !kitty.IsLinuxConsole(term) {
			return nil, true
		}
		cp = colorprofile.ANSI
	case "truecolor":
		cp = colorprofile.TrueColor
	case "256":
		cp = colorprofile.ANSI256
	case "16":
		cp = colorprofile.ANSI
	case "none":
		cp = colorprofile.ASCII
	default:
		return nil, false
	}
	return &cp, true
}

// browserOwner is the single owner of the browser started lazily from a
// Bubble Tea command goroutine. Start is serialized and idempotent. Close
// waits for a start in flight, closes the browser exactly once, and makes
// later starts fail so no late result leaks a browser.
type browserOwner struct {
	open func() (ui.Loader, closer, error)

	mu     sync.Mutex
	closed bool
	loader ui.Loader
	closer closer
}

// Start returns the running browser's loader, opening it on first use.
func (o *browserOwner) Start() (ui.Loader, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return nil, errors.New("browser is shut down")
	}
	if o.loader != nil {
		return o.loader, nil
	}
	l, c, err := o.open()
	if err != nil {
		return nil, err
	}
	o.loader, o.closer = l, c
	return l, nil
}

// Close shuts the browser down. It is safe to call more than once.
func (o *browserOwner) Close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	o.closeBrowser()
}

func (o *browserOwner) closeBrowser() {
	if o.closer != nil {
		o.closer.Close()
		o.closer, o.loader = nil, nil
	}
}

// errBotCheck marks a dump of a bot or human-verification page (exit 5).
var errBotCheck = errors.New("blocked by a bot check")

func dumpSelector(selected bool, css string) (*reader.Selector, error) {
	if !selected {
		return nil, nil
	}
	sel, err := reader.CompileSelector(css)
	if err != nil {
		return nil, cliError{2, fmt.Errorf("-select: invalid CSS selector: %w", err)}
	}
	return &sel, nil
}

// renderDump renders parsed for -dump. A bot-check page is exit 5 and returns
// its result so -json can still report it. Empty output is exit 4.
func renderDump(parsed *reader.Parsed, mode reader.Mode, width int, do dumpOpts) (*reader.Result, error) {
	var res *reader.Result
	if do.sel != nil {
		res = parsed.RenderSelect(*do.sel, width, false)
	} else {
		res = parsed.Render(mode, width, false)
	}
	if res.DocType == docs.HTML && botcheck.Blocked(res.Title, res.Plain) {
		return res, cliError{5, errBotCheck}
	}
	if do.format == "html" {
		// The source is wanted most when the rendered text is empty.
		if do.sel != nil && parsed.SourceSelect(*do.sel) == "" {
			return nil, cliError{4, fmt.Errorf("-select matched no elements")}
		}
		return res, nil
	}
	if do.format == "md" && res.DocType == docs.Markdown && res.Source() != "" {
		return res, nil
	}
	if strings.TrimSpace(strings.Join(res.Plain, "\n")) == "" {
		if do.sel != nil {
			return nil, cliError{4, fmt.Errorf("-select matched no visible content")}
		}
		return nil, cliError{4, fmt.Errorf("no content")}
	}
	return res, nil
}

// dumpIO is where a dump writes and how it gets its browser: the process's
// stdio and a private Chromium, or buffers and a warm daemon's session.
type dumpIO struct {
	out, errw io.Writer
	open      func() (*browser.Browser, error)
	archive   archive.Client
	cache     pagecache.Policy
	documents docs.Options
	lb        *lazyBrowser
}

func (d *dumpIO) close() {
	if d.lb != nil {
		d.lb.Close()
	}
}

// load returns url's page: a local document read from disk (never cached),
// else a disk cache hit, else a live capture that is then cached. waitFor
// is the effective selector after site rules, so a cache hit matches what
// a fresh load would wait for. A refused sign-in takes precedence over the
// load error it caused.
func (d *dumpIO) load(url, waitFor string, timeout, settle time.Duration, da *dumpAuth, rule siterules.Rule, live bool) (*browser.Page, error) {
	if p, local, err := browser.LocalDocumentWithOptions(context.Background(), url, d.documents); local {
		return p, err
	}
	if d.lb == nil {
		d.lb = &lazyBrowser{open: d.open}
	}
	// -controls and -do need the live DOM: a snapshot has no field state.
	if !live {
		if p, err := d.cache.Lookup(url, waitFor, d.lb.b != nil && d.lb.b.Private()); p != nil || err != nil {
			return p, err
		}
	}
	b, err := d.lb.get()
	if err != nil {
		return nil, err
	}
	p, err := b.LoadWaitFor(context.Background(), url, timeout, settle, waitFor)
	if aerr := da.err(); aerr != nil {
		return nil, aerr
	}
	if errors.Is(err, browser.ErrBadSelector) {
		if rule.WaitFor != "" {
			return nil, cliError{2, fmt.Errorf("site rule %q wait_for: %w", rule.ID, err)}
		}
		return nil, cliError{2, fmt.Errorf("-wait-for: %w", err)}
	}
	if err == nil {
		d.cache.Save(url, waitFor, p)
	}
	return p, err
}

// dumpOpts narrows what -dump prints.
type dumpOpts struct {
	links         bool
	linksOnly     bool
	sel           *reader.Selector // nil: the whole page or article
	capture       []string         // with -capture: emacsclient argv; nil: no capture
	run           ui.Runner        // runs capture; nil: ui.ExecRunner
	archiveMode   string
	exportDir     string // with -format org: where to save; "" uses $BOBO_EXPORT_DIR
	format        string
	paging        dumpPaging
	siteRules     siterules.Rules
	siteOverrides siterules.Overrides
	requirePDF    bool
	controls      bool          // -controls: list links and controls
	actions       []doAction    // -do: run on the live page before rendering
	waitLogin     time.Duration // -do waitnav without a duration
}

// openCaptured sends the saved Org file at path to Emacs when -capture is
// set. A failure exits 3; stdout has already been written by then.
func openCaptured(do dumpOpts, path string) error {
	if do.capture == nil {
		return nil
	}
	if err := ui.Capture(do.run, do.capture, path); err != nil {
		return cliError{3, err}
	}
	fmt.Fprintln(os.Stderr, "bobo: sent to Emacs", path)
	return nil
}

// loadRender loads url and renders it for -dump. It returns the page and
// parsed document along with the result.
func (d *dumpIO) loadRender(da *dumpAuth, url string, mode reader.Mode, width int, do dumpOpts, timeout, settle time.Duration, waitFor string, rule siterules.Rule) (*browser.Page, *reader.Parsed, *reader.Result, error) {
	p, err := d.load(url, waitFor, timeout, settle, da, rule, do.controls || do.actions != nil)
	if err == nil && do.actions != nil {
		if p.Doc.Kind != docs.HTML || d.lb == nil || d.lb.b == nil {
			return nil, nil, nil, cliError{2, fmt.Errorf("-do needs a web page, not a document")}
		}
		p, err = runActions(d.lb.b, p, do.actions, width, timeout, settle, do.waitLogin, rule, da)
	}
	if errors.Is(err, pdf.ErrPageRange) {
		return nil, nil, nil, cliError{2, fmt.Errorf("-pages: %w", err)}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if do.requirePDF && p.Doc.Kind != docs.PDF {
		return nil, nil, nil, cliError{2, fmt.Errorf("-pages requires a PDF")}
	}
	// Site rules (view, extraction) apply to web pages, not to documents.
	if p.Doc.Kind == docs.HTML {
		mode = rule.Mode(mode)
	}
	parsed, err := reader.ParsePage(p.HTML, p.URL, p.Title, p.Doc, rule.Extraction)
	if err != nil {
		return nil, nil, nil, err
	}
	if p.Doc.Kind == docs.PDF && waitFor != "" {
		sel, err := reader.CompileSelector(waitFor)
		if err != nil {
			return nil, nil, nil, cliError{2, fmt.Errorf("-wait-for: %w", err)}
		}
		if !parsed.Matches(sel) {
			return nil, nil, nil, fmt.Errorf("selector %q did not match the PDF text", waitFor)
		}
	}
	res, err := renderDump(parsed, mode, width, do)
	return p, parsed, res, err
}

func runDump(env dumpIO, url string, mode reader.Mode, width int, do dumpOpts, jsonOut bool, timeout, settle time.Duration, waitFor string, da *dumpAuth) error {
	defer env.close()
	rule := do.siteRules.Match(url).WithOverrides(do.siteOverrides)
	p, parsed, res, snapshot, err := loadDumpPage(&env, da, url, mode, width, do, timeout, settle, waitFor, rule)
	if exitCode(err) == 5 && p != nil && res != nil {
		if jsonOut {
			if werr := do.writeJSON(env.out, url, p, res, snapshot.timestamp, rule.ID); werr != nil {
				return werr
			}
		}
		return blockedError(p.URL)
	}
	if err != nil {
		return err
	}
	if do.format == "org" {
		opts := export.OptionsFromEnv(os.Getenv)
		source := p.URL
		if snapshot.url != "" {
			source, opts.Archived = url, snapshot.url
		}
		content := export.Org(parsed.RenderOrg(res.Mode), source, time.Now(), opts)
		path, err := export.SaveOrg(firstNonEmpty(do.exportDir, os.Getenv("BOBO_EXPORT_DIR")), content)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.errw, "bobo: exported", path)
		_, err = io.WriteString(env.out, content)
		if err != nil {
			return err
		}
		return openCaptured(do, path)
	}
	if jsonOut {
		return do.writeJSON(env.out, url, p, res, snapshot.timestamp, rule.ID)
	}
	if err := do.writeBody(env.out, p, parsed, res); err != nil {
		return cliError{3, fmt.Errorf("write output: %w", err)}
	}
	fmt.Fprintf(env.errw, "bobo: %s view, %d lines, %d links, %s\n", res.Mode, len(res.Plain), len(res.Links), p.Elapsed.Round(time.Millisecond))
	return nil
}

// dumpTargets returns the normalized URLs for a batch -dump, or nil when the
// run is a single target that keeps the original behavior. Several arguments
// are a batch only when every one is a URL, file or host. Otherwise they are
// words of one search, as before. -urls-from always makes a batch.
func dumpTargets(args []string, urlsFrom string, stdin io.Reader) ([]string, error) {
	if urlsFrom != "" {
		var r io.Reader = stdin
		if urlsFrom != "-" {
			f, err := os.Open(urlsFrom)
			if err != nil {
				return nil, cliError{2, fmt.Errorf("-urls-from: %w", err)}
			}
			defer f.Close()
			r = f
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, cliError{2, fmt.Errorf("-urls-from: %w", err)}
		}
		urls := []string{}
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				urls = append(urls, ui.Normalize(line))
			}
		}
		if len(urls) == 0 {
			return nil, cliError{2, fmt.Errorf("-urls-from: no URLs")}
		}
		return urls, nil
	}
	if len(args) < 2 {
		return nil, nil
	}
	// "wk: typewriter" is one keyword search, not a batch.
	if _, ok := ui.ExpandKeyword(args[0]); ok {
		return nil, nil
	}
	return normalizeURLs(args), nil
}

// normalizeURLs normalizes each argument, or returns nil when any of them
// is not a URL, file or host.
func normalizeURLs(args []string) []string {
	// Normalize turns anything that is not a URL, file or host into a search
	// URL. Learn that prefix from a probe so the check follows the engine.
	probe := ui.Normalize("zq zq")
	i := strings.Index(probe, "zq+zq")
	urls := make([]string, 0, len(args))
	for _, a := range args {
		n := ui.Normalize(a)
		if n == "" || (i > 0 && strings.HasPrefix(n, probe[:i])) {
			return nil
		}
		urls = append(urls, n)
	}
	return urls
}

// dumpErrJSON is the JSON Lines record for a URL that failed in a batch.
type dumpErrJSON struct {
	URL      string `json:"url"`
	Error    string `json:"error"`
	SiteRule string `json:"site_rule,omitempty"`
}

// runDumpBatch dumps each URL in order, reusing one browser and tab. A
// failing URL is reported (a JSON error line, or stderr in plain mode) and
// the rest still run. The result is exit 3 if any URL failed to load or
// otherwise errored, else 4 if any had no content, else success. A usage
// error such as an invalid -wait-for selector ends the run at once.
func runDumpBatch(env dumpIO, urls []string, mode reader.Mode, width int, do dumpOpts, jsonOut bool, timeout, settle time.Duration, waitFor string, da *dumpAuth) error {
	defer env.close()
	worst, failed := 0, 0
	for i, u := range urls {
		da.begin(u)
		rule := do.siteRules.Match(u).WithOverrides(do.siteOverrides)
		p, parsed, res, snapshot, err := loadDumpPage(&env, da, u, mode, width, do, timeout, settle, waitFor, rule)
		if err != nil {
			code := exitCode(err)
			if code == 2 {
				return err
			}
			failed++
			if code == 3 || worst == 0 {
				worst = code
			}
			fmt.Fprintf(env.errw, "bobo: %s: %v\n", u, err)
			if jsonOut {
				if werr := json.NewEncoder(env.out).Encode(dumpErrJSON{URL: u, Error: err.Error(), SiteRule: rule.ID}); werr != nil {
					return cliError{3, fmt.Errorf("write output: %w", werr)}
				}
			}
			continue
		}
		var werr error
		switch {
		case jsonOut:
			werr = do.writeJSON(env.out, u, p, res, snapshot.timestamp, rule.ID)
		default:
			sep := "=== " + u + " ===\n"
			if i > 0 {
				sep = "\n" + sep
			}
			if _, werr = io.WriteString(env.out, sep); werr == nil {
				werr = do.writeBody(env.out, p, parsed, res)
			}
			fmt.Fprintf(env.errw, "bobo: %s view, %d lines, %d links, %s\n", res.Mode, len(res.Plain), len(res.Links), p.Elapsed.Round(time.Millisecond))
		}
		if werr != nil {
			return cliError{3, fmt.Errorf("write output: %w", werr)}
		}
	}
	if worst != 0 {
		return cliError{worst, fmt.Errorf("%d of %d URLs did not produce content", failed, len(urls))}
	}
	return nil
}

// writePlain writes the plain-text dump. It builds the whole output first so
// a write failure is returned once, not dropped line by line.
func writePlain(w io.Writer, res *reader.Result, withLinks bool) error {
	_, err := io.WriteString(w, plainDump(res, withLinks))
	return err
}

func plainDump(res *reader.Result, withLinks bool) string {
	var sb strings.Builder
	if !res.TitleInBody() {
		sb.WriteString(res.Title + "\n")
	}
	if res.Byline != "" {
		sb.WriteString(res.Byline + "\n")
	}
	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	for _, l := range res.Plain {
		sb.WriteString(l + "\n")
	}
	if withLinks && len(res.Links) > 0 {
		sb.WriteString("\nLinks:\n")
		for _, l := range res.Links {
			fmt.Fprintf(&sb, "[%d] %s\n", l.N, l.URL)
		}
	}
	return sb.String()
}

// linksDump renders one "N URL text" line per link.
func linksDump(res *reader.Result) string {
	var sb strings.Builder
	for _, l := range res.Links {
		sb.WriteString(strings.TrimRight(fmt.Sprintf("%d %s %s", l.N, l.URL, l.Text), " ") + "\n")
	}
	return sb.String()
}

func writeLinksOnly(w io.Writer, res *reader.Result) error {
	_, err := io.WriteString(w, linksDump(res))
	return err
}

func (do dumpOpts) writeBody(w io.Writer, p *browser.Page, parsed *reader.Parsed, res *reader.Result) error {
	if do.controls {
		return do.paging.write(w, controlsDump(pageControls(res, p.Fields)))
	}
	if do.paging == (dumpPaging{}) {
		if do.linksOnly {
			return writeLinksOnly(w, res)
		}
		if do.format != "md" && do.format != "html" {
			return writePlain(w, res, do.links)
		}
	}
	var body string
	switch {
	case do.linksOnly:
		body = linksDump(res)
	case do.format == "md":
		body = markdownDump(res)
	case do.format == "html":
		body = htmlDump(parsed, do.sel)
	default:
		body = plainDump(res, do.links)
	}
	return do.paging.write(w, body)
}

// htmlDump is the -format html body: the captured DOM, or with -select the
// outerHTML of each match.
func htmlDump(parsed *reader.Parsed, sel *reader.Selector) string {
	if sel != nil {
		return parsed.SourceSelect(*sel)
	}
	return parsed.Source()
}

// markdownDump is the -format md body: the original source for a Markdown
// document, else the rendered page as Markdown.
func markdownDump(res *reader.Result) string {
	if src := res.Source(); res.DocType == docs.Markdown && src != "" {
		return src
	}
	return export.Markdown(res)
}

type cliError struct {
	code int
	err  error
}

func (e cliError) Error() string { return e.err.Error() }
func (e cliError) Unwrap() error { return e.err }

// blockedError is the exit-5 message. It names only the host of the page.
func blockedError(pageURL string) error {
	host := pageURL
	if u, err := url.Parse(pageURL); err == nil && u.Host != "" {
		host = u.Host
	}
	return cliError{5, fmt.Errorf("blocked by a bot check on %s", host)}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var e cliError
	if errors.As(err, &e) {
		return e.code
	}
	return 3
}

// dumpJSON is the public machine-readable schema, independent of renderer internals.
type dumpJSON struct {
	URL       string     `json:"url"`
	FinalURL  string     `json:"final_url"`
	Title     string     `json:"title"`
	Byline    string     `json:"byline"`
	Mode      string     `json:"mode"`
	Text      string     `json:"text"`
	Links     []dumpLink `json:"links"`
	ElapsedMS int64      `json:"elapsed_ms"`
	// Appended after the original fields; do not reorder.
	HTTPStatus int  `json:"http_status"`
	Settled    bool `json:"settled"`
	// Present only as true, on a bot-check page (exit 5).
	Blocked          bool       `json:"blocked,omitempty"`
	NextURL          string     `json:"next_url,omitempty"`
	PrevURL          string     `json:"prev_url,omitempty"`
	ArchivedFrom     string     `json:"archived_from,omitempty"`
	ArchiveTimestamp string     `json:"archive_timestamp,omitempty"`
	SiteRule         string     `json:"site_rule,omitempty"`
	Markdown         string     `json:"markdown"`
	Excerpt          string     `json:"excerpt"`
	SiteName         string     `json:"site_name"`
	Lang             string     `json:"lang"`
	PublishedTime    string     `json:"published_time"`
	WordCount        int        `json:"word_count"`
	EstTokens        int        `json:"est_tokens"`
	Truncated        bool       `json:"truncated,omitempty"`
	TotalChars       int        `json:"total_chars"`
	NextOffset       *int       `json:"next_offset,omitempty"`
	TextNextOffset   *int       `json:"text_next_offset,omitempty"`
	CanonicalURL     string     `json:"canonical_url,omitempty"`
	Feeds            []dumpFeed `json:"feeds"`
	// "markdown", "org" or another converted type; omitted for HTML.
	DocType string `json:"doc_type,omitempty"`
	Pages   int    `json:"pages,omitempty"`
	// Present only on a disk cache hit; fetched_at is the original capture.
	Cached    bool      `json:"cached,omitempty"`
	FetchedAt time.Time `json:"fetched_at,omitzero"`
	// Present only with -controls.
	Controls *[]dumpControl `json:"controls,omitempty"`
}
type dumpFeed struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Type  string `json:"type"`
}
type dumpLink struct {
	N    int    `json:"n"`
	URL  string `json:"url"`
	Text string `json:"text"`
}

func writeJSON(w io.Writer, requested, final string, res *reader.Result, elapsed time.Duration, httpStatus int, settled bool) error {
	return writeJSONOpts(w, requested, final, res, elapsed, false, httpStatus, settled, "", "")
}

func writeJSONOpts(w io.Writer, requested, final string, res *reader.Result, elapsed time.Duration, linksOnly bool, httpStatus int, settled bool, archiveTimestamp, siteRule string) error {
	p := &browser.Page{URL: final, Elapsed: elapsed, HTTPStatus: httpStatus, Settled: settled}
	return (dumpOpts{linksOnly: linksOnly}).writeJSON(w, requested, p, res, archiveTimestamp, siteRule)
}

func (do dumpOpts) writeJSON(w io.Writer, requested string, page *browser.Page, res *reader.Result, archiveTimestamp, siteRule string) error {
	out := dumpJSON{URL: requested, FinalURL: page.URL, Title: res.Title, Byline: res.Byline,
		Mode: res.Mode.String(), Text: strings.Join(res.Plain, "\n"), Links: make([]dumpLink, 0, len(res.Links)), ElapsedMS: page.Elapsed.Milliseconds(),
		HTTPStatus: page.HTTPStatus, Settled: page.Settled, Blocked: res.DocType == docs.HTML && botcheck.Blocked(res.Title, res.Plain), NextURL: res.NextURL, PrevURL: res.PrevURL, SiteRule: siteRule,
		CanonicalURL: res.Canonical, Feeds: make([]dumpFeed, 0, len(res.Feeds)),
		Cached: page.Cached, FetchedAt: page.FetchedAt}
	for _, f := range res.Feeds {
		out.Feeds = append(out.Feeds, dumpFeed(f))
	}
	if res.DocType != docs.HTML {
		out.SiteRule = "" // site rules do not apply to documents
		out.DocType, out.Pages = res.DocType.String(), res.Pages
	}
	if archiveTimestamp != "" {
		out.ArchivedFrom, out.ArchiveTimestamp = requested, archiveTimestamp
	}
	out.WordCount = len(strings.Fields(out.Text))
	if do.linksOnly {
		out.Text = ""
	}
	meta := res.Metadata()
	out.Excerpt, out.SiteName, out.Lang, out.PublishedTime = meta.Excerpt, meta.SiteName, meta.Lang, meta.PublishedTime
	md := markdownDump(res)
	out.EstTokens = len(md) / 4
	m := pageLines(md, do.paging.offset, do.paging.limit)
	t := pageLines(out.Text, do.paging.offset, do.paging.limit)
	out.Markdown, out.Text = m.body, t.body
	out.TotalChars = m.total
	out.Truncated = m.end < m.total || t.end < t.total
	if m.end < m.total {
		out.NextOffset = &m.end
	}
	if t.end < t.total {
		out.TextNextOffset = &t.end
	}
	for _, l := range res.Links {
		out.Links = append(out.Links, dumpLink{l.N, l.URL, l.Text})
	}
	if do.controls {
		cs := pageControls(res, page.Fields)
		out.Controls = &cs
	}
	return json.NewEncoder(w).Encode(out)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

type closer interface{ Close() }

// dumpAuth answers HTTP authentication in -dump mode from BOBO_AUTH_USER and
// BOBO_AUTH_PASS. It only answers for the origin that was asked for, and it
// records why it refused so runDump can exit 3 with a clear message. The
// credentials stay in the process environment; they are never printed.
type dumpAuth struct {
	origin string
	lookup func(string) (string, bool) // os.LookupEnv, or a request's credentials in the daemon

	mu     sync.Mutex
	failed error
}

func newDumpAuth(target string) *dumpAuth {
	return &dumpAuth{origin: originOf(target), lookup: os.LookupEnv}
}

// begin points the handler at the origin of the next URL in a batch and
// clears any refusal recorded for the previous one.
func (d *dumpAuth) begin(target string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.origin, d.failed = originOf(target), nil
}

func (d *dumpAuth) handle(_ context.Context, c browser.AuthChallenge) browser.AuthResponse {
	d.mu.Lock()
	defer d.mu.Unlock()
	refuse := func(format string, a ...any) browser.AuthResponse {
		if d.failed == nil {
			d.failed = cliError{3, fmt.Errorf(format, a...)}
		}
		return browser.AuthResponse{Cancel: true}
	}
	user, haveUser := d.lookup("BOBO_AUTH_USER")
	pass, havePass := d.lookup("BOBO_AUTH_PASS")
	switch {
	case !haveUser || !havePass || user == "":
		return refuse("%s requires authentication; set BOBO_AUTH_USER and BOBO_AUTH_PASS", c.Origin)
	case c.Retry:
		return refuse("%s rejected BOBO_AUTH_USER / BOBO_AUTH_PASS", c.Origin)
	case c.Proxy || originOf(c.Origin) != d.origin:
		return refuse("refusing to send BOBO_AUTH_USER / BOBO_AUTH_PASS to %s; they are only used for %s", c.Origin, d.origin)
	}
	return browser.AuthResponse{Username: user, Password: pass}
}

func (d *dumpAuth) err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.failed
}

// originOf returns scheme://host[:port] in lower case with default ports
// dropped, or "" when raw is not an http(s) URL.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if (scheme != "http" && scheme != "https") || host == "" {
		return ""
	}
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
}
