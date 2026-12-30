// Package cli implements the bobo command.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	neturl "net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"

	"github.com/AriT93/bobo/internal/archive"
	"github.com/AriT93/bobo/internal/bookmarks"
	"github.com/AriT93/bobo/internal/botcheck"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/export"
	"github.com/AriT93/bobo/internal/feeds"
	"github.com/AriT93/bobo/internal/forge"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/images"
	"github.com/AriT93/bobo/internal/kitty"
	"github.com/AriT93/bobo/internal/lsp"
	"github.com/AriT93/bobo/internal/notion"
	"github.com/AriT93/bobo/internal/pagecache"
	"github.com/AriT93/bobo/internal/pagedoc"
	"github.com/AriT93/bobo/internal/pdf"
	"github.com/AriT93/bobo/internal/procenv"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/render"
	resumestore "github.com/AriT93/bobo/internal/resume"
	"github.com/AriT93/bobo/internal/secrets"
	"github.com/AriT93/bobo/internal/siterules"
	"github.com/AriT93/bobo/internal/termstatus"
	"github.com/AriT93/bobo/internal/tour"
	"github.com/AriT93/bobo/internal/ui"
	"github.com/AriT93/bobo/internal/warm"
	"github.com/AriT93/bobo/man"
)

// Main runs the command and returns its process exit code.
func Main(args []string, version string) int {
	token, err := procenv.TakeNotionToken()
	if err == nil {
		err = run(args, version, notion.NewToken(token))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bobo:", oneLine(err.Error()))
	}
	return exitCode(err)
}

func run(args []string, version string, token notion.Token) error {
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}
	if opts.cfg != nil {
		opts.cfg.version = version
		opts.browser.Version = version
		opts.dump.notionSettings = opts.cfg.notionSettings(token)
	}
	if opts.stdinDir != "" {
		defer os.RemoveAll(opts.stdinDir)
	}
	switch opts.command {
	case commandHelp:
		return nil
	case commandMan:
		_, err := os.Stdout.Write(man.Page)
		return err
	case commandInstallMan:
		path, err := installManPage(opts.feedFile, os.Getenv)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	case commandInfo:
		_, err := os.Stdout.Write(man.PlainInfo)
		return err
	case commandInstallInfo:
		path, err := installInfoPage(opts.feedFile, os.Getenv)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	case commandVersion:
		fmt.Println("bobo", version)
		return nil
	case commandCompletion:
		fmt.Print(opts.completion)
		return nil
	case commandInstallCompletion:
		return installCarapaceCommand(opts.completion)
	case commandHistory:
		return historyCmd(os.Stdout, os.Stderr, history.New(opts.statePath, false), opts.clearHistory)
	case commandCachePurge:
		if err := opts.cache.Purge(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "bobo: cleared page cache")
		return nil
	case commandLogin:
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return loginCommand(ctx, opts.engine, opts.target, opts.cfg.profile.value, opts.browser, os.Stdout)
	case commandKeys:
		return printKeys(os.Stdout, opts.cfg.keymap, opts.json)
	case commandConfig:
		return printConfig(os.Stdout, opts.cfg)
	case commandLater:
		return laterCmd(os.Stderr, tour.New(opts.statePath), opts.batch)
	case commandTourList:
		return tourListCmd(os.Stdout, tour.New(opts.statePath))
	case commandTourClear:
		store := tour.New(opts.statePath)
		if err := store.Clear(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "bobo: cleared", store.Path())
		return nil
	case commandFeedsImport:
		f, err := os.Open(opts.feedFile)
		if err != nil {
			return err
		}
		defer f.Close()
		imported, err := feeds.ImportOPML(f)
		if err != nil {
			return err
		}
		if err := feeds.Update(opts.statePath, func(state *feeds.State) error {
			seen := map[string]bool{}
			for _, x := range state.Feeds {
				seen[x.URL] = true
			}
			for _, x := range imported {
				if !seen[x.URL] {
					state.Feeds = append(state.Feeds, x)
					seen[x.URL] = true
				}
			}
			return nil
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "bobo: imported %d feeds\n", len(imported))
		return nil
	case commandFeedsExport:
		state, err := feeds.Load(opts.statePath)
		if err != nil {
			return err
		}
		return feeds.ExportOPML(os.Stdout, state.Feeds)
	default:
		return runBrowserCommand(opts, archive.Client{Version: version})
	}
}

func runBrowserCommand(opts options, archives archive.Client) error {
	bopts := opts.browser
	if opts.logPath != "" {
		f, err := openDiagnosticLog(opts.logPath)
		if err != nil {
			return err
		}
		defer f.Close()
		bopts.Log = &limitedLogWriter{w: f, remaining: 1 << 20}
	}
	if !opts.offline {
		dir, err := resolveProfile(opts.engine, opts.profile)
		if err != nil {
			return err
		}
		bopts.ProfileDir = dir
		if dir != "" && opts.engine.CheckProfileInUse != nil {
			owner, err := opts.engine.CheckProfileInUse(dir)
			if err != nil {
				return err
			}
			if owner != nil {
				if opts.command == commandDump && !opts.profileFromFlag {
					name := owner.Command
					if name == "" {
						name = "another process"
					}
					fmt.Fprintf(os.Stderr, "bobo: profile in use by %s (pid %d); using a temporary profile, so signed-in pages load signed out. Pass -profile \"\" to skip this check.\n", name, owner.PID)
					bopts.ProfileDir = ""
				} else {
					return cliError{1, owner}
				}
			}
		}
	}
	if opts.startupErr != nil {
		return opts.startupErr
	}

	switch opts.command {
	case commandServe:
		return runServe(opts.engine, bopts, opts.serveIdle, archives)
	case commandDump:
		return runDumpCommand(opts, bopts, archives)
	default:
		return runTUI(opts, bopts, archives)
	}
}

func runDumpCommand(opts options, bopts engine.Options, archives archive.Client) error {
	if opts.target == "home:" || opts.target == "bookmarks:" {
		return dumpInternalPage(opts)
	}
	if strings.HasPrefix(opts.target, "feeds:") {
		path, err := feeds.StatePath()
		if err != nil {
			return err
		}
		return dumpFeeds(os.Stdout, path, opts.json, strings.TrimPrefix(opts.target, "feeds:"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if opts.warm != nil {
		req := *opts.warm
		req.URLs = opts.batch
		if req.URLs == nil {
			req.URLs = []string{ui.Normalize(opts.target)}
		}
		pdftotext := os.Getenv("BOBO_PDFTOTEXT")
		req.AuthOrigins = authOriginsFromEnv()
		req.PDFToText = &pdftotext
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
	forgeHosts := map[string]forge.HostConfig{}
	for host, hc := range opts.cfg.Forge {
		forgeHosts[host] = forge.HostConfig{Type: hc.Type, TokenEnv: hc.TokenEnv, TokenCommand: hc.TokenCommand}
	}
	stdio := dumpIO{ctx: ctx, out: os.Stdout, errw: events, engineName: opts.engine.Name, safeTerminal: term.IsTerminal(os.Stdout.Fd()), cache: opts.cache, documents: bopts.Documents, forge: forge.Config{Hosts: forgeHosts},
		open: func() (engine.Session, error) { return opts.engine.Open(bopts) }, archive: archives}

	target := ui.Normalize(opts.target)
	if len(opts.batch) > 0 {
		target = opts.batch[0]
	}
	da := newDumpAuth(target)
	bopts.Auth = da.handle
	bopts.OnEvent = events.handle
	bopts.AuthBlocked = func(c engine.AuthChallenge) {
		fmt.Fprintf(os.Stderr, "bobo: blocked sign-in request from %s (not the page requested)\n", c.Origin)
	}
	if opts.batch != nil {
		return runDumpBatch(stdio, opts.batch, opts.view, opts.width, opts.dump, opts.json, opts.timeout, opts.settle, opts.waitFor, da)
	}
	return runDump(stdio, target, opts.view, opts.width, opts.dump, opts.json, opts.timeout, opts.settle, opts.waitFor, da)
}

func dumpInternalPage(opts options) error {
	bp, err := bookmarks.DefaultPath()
	if err != nil {
		return err
	}
	bs, err := bookmarks.New(bp, false).List()
	if err != nil {
		return err
	}
	var fs feeds.State
	if opts.target == "home:" {
		fp, e := feeds.StatePath()
		if e != nil {
			return e
		}
		fs, e = feeds.Load(fp)
		if e != nil {
			return e
		}
	}
	var qs []tour.Item
	if opts.target == "home:" {
		tp, e := tour.DefaultPath()
		if e != nil {
			return e
		}
		qs, e = tour.New(tp).List()
		if e != nil {
			return e
		}
	}
	var recent []history.Entry
	// Dumps never inspect history; home: receives no recent entries.
	htmlPage, err := ui.BuildInternalPage(opts.target, opts.cfg.version, bs, fs, qs, recent)
	if err != nil {
		return err
	}
	title := "Home"
	if opts.target == "bookmarks:" {
		title = "Bookmarks"
	}
	p := &engine.Page{URL: opts.target, Title: title, HTML: htmlPage, Doc: docs.Info{Kind: docs.HTML}}
	parsed, err := reader.ParsePage(p.HTML, p.URL, title, p.Doc, reader.Extraction{})
	if err != nil {
		return err
	}
	res, err := renderDump(parsed, opts.view, opts.width, opts.dump)
	if err != nil {
		return err
	}
	env := dumpIO{ctx: context.Background(), out: os.Stdout, errw: os.Stderr, safeTerminal: term.IsTerminal(os.Stdout.Fd())}
	return writeDumpOutput(&env, opts.target, p, parsed, res, dumpSnapshot{}, "", opts.dump, opts.json, false)
}

type feedDumpItem struct {
	Feed  string    `json:"feed"`
	Title string    `json:"title"`
	URL   string    `json:"url"`
	Date  time.Time `json:"date"`
	Read  bool      `json:"read"`
}

// newFeedDumpItem cleans what a feed says: JSON leaves 8-bit terminal controls
// in strings, and this may be printed on a terminal.
func newFeedDumpItem(feed string, e feeds.Entry) feedDumpItem {
	return feedDumpItem{render.Sanitize(feed), render.Sanitize(e.Title), render.Sanitize(e.URL), e.Date, e.Read}
}

func dumpFeeds(out io.Writer, path string, jsonOut bool, filter string) error {
	state, err := feeds.Load(path)
	if err != nil {
		return err
	}
	var items []feedDumpItem
	for _, f := range state.Feeds {
		if filter != "" && filter != "all" && !strings.EqualFold(filter, f.Title) {
			continue
		}
		for _, e := range f.Entries {
			if filter != "all" && e.Read {
				continue
			}
			items = append(items, newFeedDumpItem(f.Title, e))
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Date.After(items[j].Date) })
	if jsonOut {
		return json.NewEncoder(out).Encode(items)
	}
	for _, i := range items {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", i.Date.Format(time.RFC3339), oneLine(i.Feed), oneLine(i.Title), oneLine(i.URL))
	}
	for _, f := range state.Feeds {
		if f.Error != "" {
			fmt.Fprintf(out, "%s: %s\n", oneLine(f.Title), oneLine(f.Error))
		}
	}
	return nil
}

func oneLine(s string) string {
	return strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(render.Sanitize(s))
}

func runTUI(opts options, bopts engine.Options, archives archive.Client) error {
	cfg := opts.cfg
	resumeDir := ""
	trust := &lsp.Trust{}
	var resumeTabs []string
	if !opts.private {
		stateDir, err := history.StateDir()
		if err != nil {
			return err
		}
		resumeDir = filepath.Join(stateDir, "resume")
		trust.Path = filepath.Join(stateDir, "trusted-repositories")
		store := resumestore.New(resumeDir)
		if err := store.Prune(time.Now()); err != nil {
			return err
		}
		if opts.resumeID != "" {
			resumeTabs, opts.resumeNotice = loadResumeTabs(store, opts.resumeID)
			if len(resumeTabs) > 0 {
				opts.target = resumeTabs[0]
			}
		}
		if opts.resumeID == "" {
			opts.resumeID, err = resumestore.NewID()
			if err != nil {
				return err
			}
		}
	}
	broker := ui.NewAuthBroker()
	bopts.Auth, bopts.AuthBlocked = broker.Handle, broker.Blocked
	uiEvents := ui.NewEventBroker()
	bopts.OnEvent = uiEvents.Handle

	owner := &browserOwner{open: func() (ui.Loader, closer, error) {
		s, err := opts.engine.Open(bopts)
		if err != nil {
			return nil, nil, err
		}
		return ui.SessionLoader{S: s, Timeout: opts.timeout, Settle: opts.settle}, s, nil
	}}
	chromeOwner := &chromeTabs{opts: chromeTabOptions(bopts)}
	defer chromeOwner.Close()
	profileNotice := ""
	if bopts.ProfileDir != "" && opts.engine.Name != "chrome" {
		profileNotice = "Chrome uses a temporary profile; this engine's profile is not shared"
	}
	start := owner.Start
	loginCtx, cancelLogin := context.WithCancel(context.Background())
	defer cancelLogin()
	loginErr := visibleLoginAvailability(opts.engine, opts.private, opts.offline, bopts.ProfileDir)
	var notice string
	var visibleLogin func(context.Context, string) (string, error)
	if loginErr == nil {
		if opts.engine.LoginNotice != nil {
			notice, loginErr = loginNotice(opts.engine, bopts)
		}
		visibleLogin = func(ctx context.Context, target string) (string, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(loginCtx, cancel)
			defer stop()
			var report string
			options := bopts
			options.LoginReport = func(text string) { report = text }
			err := owner.signIn(ctx, func() error {
				return opts.engine.VisibleLogin(ctx, options, target)
			})
			return report, err
		}
	}
	servers := &lsp.Manager{Servers: cfg.lsp, Log: bopts.Log, Trust: trust}
	defer servers.Close()
	forgeCfg := forge.Config{Hosts: cfg.Forge}
	// Keep the interface nil unless stdin is the document: a nil *os.File in
	// an io.ReadCloser is not a nil interface, and the UI would read it.
	var stdinReader io.ReadCloser
	if opts.stdinPending && opts.target == "" {
		stdinReader = os.Stdin
	}
	resumeArgs := resumeArgv(opts.profile, opts.resumeID)
	terminalReports := cfg.terminalStatus && term.IsTerminal(os.Stdout.Fd()) && termstatus.SupportsStatus()
	m := ui.New(ui.Config{EngineName: opts.engine.Name, OpenChrome: func(id uint64) (ui.Loader, error) { return chromeOwner.Open(id, opts.timeout, opts.settle) }, ChromeProfileNotice: profileNotice, Forge: forgeCfg, LSP: servers, StartURL: opts.target, PickDir: opts.pickDir, OpenFinder: cfg.openFinder, ResumeTabs: resumeTabs, StdinReader: stdinReader, StdinDir: opts.stdinDir, Mode: opts.view, MaxWidth: opts.width, Center: opts.center, StartLoader: start, Documents: bopts.Documents, Vault: secrets.NewVault(cfg.secretsProvider.value), TerminalStatus: terminalReports, ResumeArgs: resumeArgs, ResumeID: opts.resumeID, ResumeDir: resumeDir, ResumeNotice: opts.resumeNotice, Private: opts.private,
		VisibleLogin: visibleLogin, VisibleLoginNotice: notice, VisibleLoginError: loginErr,
		SiteRules: cfg.siteRules, SiteOverrides: opts.siteOverrides,
		Auth: broker, Cache: opts.cache, YankMarkers: opts.yankMarkers, Images: opts.images, ImageFetcher: &images.Fetcher{UserAgent: opts.engine.UserAgent},
		History:   openHistory(opts.private),
		Archive:   archives.Closest,
		ExportDir: cfg.exportDir.value, EmacsClient: cfg.emacs.value, OrgProtocol: cfg.orgProtocol.value, OrgProtocolTemplate: cfg.orgProtocolTemplate.value, DiffPalette: cfg.diffPalette.value,
		Inbox: cfg.inbox.value, InboxViaEmacs: cfg.inboxViaEmacs.value == "true",
		Tour: openTour(), StartTour: opts.startTour,
		Home: cfg.home.value, Version: cfg.version,
		Commands: cfg.commands, Keymap: cfg.keymap, Opener: cfg.opener.value,
		Subscribe: cfg.subscribe.value, Events: uiEvents, WaitLogin: opts.waitLogin, FeedRefresh: cfg.feedRefresh,
		ObsidianVault: cfg.obsidianVault.value, ObsidianFolder: cfg.obsidianFolder.value, ObsidianTags: cfg.obsidianTags.value, ObsidianOpen: cfg.obsidianOpen.value,
		ObsidianInbox: cfg.obsidianInbox.value,
		Notion:        opts.dump.notionSettings})
	var popts []tea.ProgramOption
	if opts.colors != nil {
		popts = append(popts, tea.WithColorProfile(*opts.colors))
	}
	_, err := tea.NewProgram(m, popts...).Run()
	if terminalReports {
		if writeErr := termstatus.WriteQuit(os.Stdout, os.Getpid(), time.Now(), termstatus.DefaultToken()); err == nil {
			err = writeErr
		}
	}
	cancelLogin()
	owner.Close()
	return err
}

func loadResumeTabs(store *resumestore.Store, id string) ([]string, string) {
	urls, err := store.LoadTabs(id)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "no saved page for -resume " + id
		}
		return nil, "resume unavailable: " + err.Error()
	}
	return urls, ""
}

func resumeArgv(profile, id string) []string {
	argv := []string{"bobo", "-resume", id}
	if profile != "" {
		argv = append(argv, "-profile", profile)
	}
	return argv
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
	u, err := neturl.Parse(raw)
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
		res = parsed.RenderPalette(mode, width, false, do.diffPalette)
	}
	if res.DocType == docs.HTML && botcheck.BlockedHTML(res.Title, res.Plain, parsed.Source()) {
		return res, cliError{5, errBotCheck}
	}
	if do.format == "html" {
		// The source is wanted most when the rendered text is empty.
		if do.sel != nil && parsed.SourceSelect(*do.sel) == "" {
			return nil, cliError{4, fmt.Errorf("-select matched no elements")}
		}
		return res, nil
	}
	if do.format == "md" && (res.DocType == docs.Markdown || res.DocType == docs.Source) && res.Source() != "" {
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
// stdio and a private engine, or buffers and a warm daemon's session.
type dumpIO struct {
	ctx          context.Context
	out, errw    io.Writer
	engineName   string
	safeTerminal bool
	open         func() (engine.Session, error)
	archive      archive.Client
	cache        pagecache.Policy
	documents    docs.Options
	forge        forge.Config
	forgeClient  forge.Client
	lb           *lazyBrowser
}

func (d *dumpIO) context() context.Context {
	if d.ctx == nil {
		return context.Background()
	}
	return d.ctx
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
func (d *dumpIO) load(url, waitFor string, timeout, settle time.Duration, da *dumpAuth, rule siterules.Rule, live, fresh bool) (*engine.Page, error) {
	if r, ok := forge.ParseURL(url); ok && r.Kind != forge.KindFile {
		// Authenticated forge pages are never saved (Document marks them
		// CacheExcluded and Save deletes any older copy), so a cache hit
		// here is content fetched without credentials.
		if !live {
			if p, err := d.cache.Lookup(url, waitFor, false); p != nil || err != nil {
				return p, err
			}
		}
		p, _, err := forge.Document(d.context(), url, d.forge, d.forgeClient)
		if err == nil && p != nil {
			p.FetchedAt = time.Now()
			p.HTTPStatus = 200
			d.cache.Save(url, waitFor, p)
		}
		return p, err
	}
	if p, ok, err := forge.Document(d.context(), url, d.forge, nil); ok {
		if err == nil {
			d.cache.Save(url, waitFor, p)
		}
		return p, err
	}
	if p, local, err := pagedoc.Local(d.context(), url, d.documents); local {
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
	var p *engine.Page
	if fresh {
		p, err = b.LoadFresh(d.context(), url, timeout, settle, waitFor)
	} else {
		p, err = b.LoadWaitFor(d.context(), url, timeout, settle, waitFor)
	}
	if aerr := da.err(); aerr != nil {
		return nil, aerr
	}
	if errors.Is(err, engine.ErrBadSelector) {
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
	notion, dryRun bool
	notionSettings notion.Settings
	forceLive      bool
	diffPalette    string
	links          bool
	linksOnly      bool
	sel            *reader.Selector // nil: the whole page or article
	capture        []string         // with -capture: emacsclient argv; nil: no capture
	run            ui.Runner        // runs capture; nil: ui.ExecRunner
	archiveMode    string
	exportDir      string // with -format org: where to save; "" uses $BOBO_EXPORT_DIR
	obsidianVault  string
	obsidianFolder string
	opener         string
	obsidianTags   string
	obsidianOpen   string
	format         string
	paging         dumpPaging
	siteRules      siterules.Rules
	siteOverrides  siterules.Overrides
	requirePDF     bool
	controls       bool          // -controls: list links and controls
	actions        []doAction    // -do: run on the live page before rendering
	waitLogin      time.Duration // -do waitnav without a duration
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
func (d *dumpIO) loadRender(da *dumpAuth, url string, mode reader.Mode, width int, do dumpOpts, timeout, settle time.Duration, waitFor string, rule siterules.Rule) (*engine.Page, *reader.Parsed, *reader.Result, error) {
	p, err := d.load(url, waitFor, timeout, settle, da, rule, do.forceLive || do.controls || do.actions != nil, do.forceLive)
	if err == nil && do.actions != nil {
		if p.Doc.Kind != docs.HTML || d.lb == nil || d.lb.b == nil {
			return nil, nil, nil, cliError{2, fmt.Errorf("-do needs a web page, not a document")}
		}
		p, err = runActions(d.context(), d.lb.b, p, do.actions, width, timeout, settle, do.waitLogin, rule, da)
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
	if (p.Doc.Kind == docs.PDF || p.Doc.Kind == docs.EPUB) && waitFor != "" {
		sel, err := reader.CompileSelector(waitFor)
		if err != nil {
			return nil, nil, nil, cliError{2, fmt.Errorf("-wait-for: %w", err)}
		}
		if !parsed.Matches(sel) {
			return nil, nil, nil, fmt.Errorf("selector %q did not match the %s text", waitFor, strings.ToUpper(p.Doc.Kind.String()))
		}
	}
	res, err := renderDump(parsed, mode, width, do)
	if (exitCode(err) == 4 || exitCode(err) == 5) && p.Doc.Kind == docs.HTML {
		var lines []string
		if res != nil {
			lines = res.Plain
		}
		if reason := botcheck.HTTPRefusal(p.HTTPStatus, p.URL, p.Title, lines, p.HTML); reason != "" {
			blocked := strings.HasSuffix(reason, ", bot check)")
			code := 4
			if blocked {
				code = 5
			}
			err = cliError{code, siteRefusalError{status: p.HTTPStatus, blocked: blocked, reason: reason}}
		}
	}
	return p, parsed, res, err
}

type siteRefusalError struct {
	status  int
	blocked bool
	reason  string
}

func (e siteRefusalError) Error() string { return e.reason }

func runDump(env dumpIO, url string, mode reader.Mode, width int, do dumpOpts, jsonOut bool, timeout, settle time.Duration, waitFor string, da *dumpAuth) error {
	defer env.close()
	served := strings.HasPrefix(strings.ToLower(url), "view-source:")
	if served {
		url = strings.TrimPrefix(url, "view-source:")
		do.forceLive = true
	}
	rule := do.siteRules.Match(url).WithOverrides(do.siteOverrides)
	p, parsed, res, snapshot, err := loadDumpPage(&env, da, url, mode, width, do, timeout, settle, waitFor, rule)
	var refusal siteRefusalError
	if errors.As(err, &refusal) {
		if env.engineName == "bobo" {
			refusal.reason += "; -engine chrome may work"
		}
		code := 4
		if refusal.blocked {
			code = 5
		}
		if jsonOut {
			if werr := json.NewEncoder(env.out).Encode(struct {
				URL        string `json:"url"`
				FinalURL   string `json:"final_url"`
				HTTPStatus int    `json:"http_status"`
				Error      string `json:"error"`
				Blocked    bool   `json:"blocked,omitempty"`
			}{url, p.URL, refusal.status, refusal.reason, refusal.blocked}); werr != nil {
				return werr
			}
		}
		return cliError{code, refusal}
	}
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
	if served {
		if !p.ServedCaptured {
			return fmt.Errorf("served source is unavailable for %s", p.URL)
		}
		p.ViewSource = true
		source := p.ServedSource
		if p.ServedTruncated {
			source += "\n[source cut at 2 MB]\n"
		}
		if p.Doc.Kind == docs.PDF || p.Doc.Kind == docs.EPUB {
			source = fmt.Sprintf("[binary %s response, %d bytes shown at most]", strings.ToUpper(p.Doc.Kind.String()), len(source))
		}
		res = reader.RenderRawSource(source, mode, width, p.Title)
		if !jsonOut {
			do.format = ""
		}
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
	if do.format == "obsidian" {
		return writeObsidianDump(&env, p, res, do)
	}
	if err := writeDumpOutput(&env, url, p, parsed, res, snapshot, rule.ID, do, jsonOut, false); err != nil {
		if jsonOut {
			return err
		}
		return cliError{3, fmt.Errorf("write output: %w", err)}
	}
	return nil
}

func writeObsidianDump(env *dumpIO, p *engine.Page, res *reader.Result, do dumpOpts) error {
	tags := strings.FieldsFunc(do.obsidianTags, func(r rune) bool { return r == ',' })
	content := export.Obsidian(res, p.URL, time.Now(), export.ObsidianOptions{Tags: tags})
	folder := do.obsidianFolder
	if do.obsidianVault != "" {
		vault := do.obsidianVault
		folder = filepath.Clean(folder)
		if filepath.IsAbs(folder) || folder == ".." || strings.HasPrefix(folder, ".."+string(filepath.Separator)) {
			return cliError{2, errors.New("folder must stay inside the Obsidian vault")}
		}
		dir := filepath.Join(vault, folder)
		path, err := export.SaveObsidian(dir, export.ObsidianName(res.Title, p.URL), content)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.errw, "bobo: exported", path)
		switch do.obsidianOpen {
		case "cli":
			if err := ui.OpenObsidianCLI(vault, path); err != nil {
				return err
			}
		case "uri":
			vaultName := filepath.Base(filepath.Clean(vault))
			rel, _ := filepath.Rel(vault, path)
			u := "obsidian://open?" + strings.ReplaceAll(neturl.Values{"vault": {vaultName}, "file": {strings.TrimSuffix(filepath.ToSlash(rel), ".md")}}.Encode(), "+", "%20")
			opener := firstNonEmpty(do.opener, os.Getenv("BOBO_OPENER"))
			argv := append(strings.Fields(opener), u)
			if len(argv) > 1 {
				if err := ui.ExecRunner(context.Background(), argv); err != nil {
					return err
				}
			}
		}
	}
	_, err := io.WriteString(env.out, content)
	return err
}

// writeDumpOutput applies the output decisions shared by a single dump and a
// batch item. batchItem adds the URL heading used by plain multi-URL output.
type sanitizedWriter struct{ w io.Writer }

func (w sanitizedWriter) Write(p []byte) (int, error) {
	s := render.Sanitize(string(p))
	n, err := io.WriteString(w.w, s)
	if err != nil {
		return 0, err
	}
	if n != len(s) {
		return 0, io.ErrShortWrite
	}
	return len(p), nil
}

func outputWriter(env *dumpIO, safe bool) io.Writer {
	if safe {
		return sanitizedWriter{env.out}
	}
	return env.out
}

func writeDumpOutput(env *dumpIO, url string, p *engine.Page, parsed *reader.Parsed, res *reader.Result, snapshot dumpSnapshot, siteRule string, do dumpOpts, jsonOut, batchItem bool) error {
	if do.notion || do.dryRun {
		if do.dryRun && !do.notion {
			return cliError{2, errors.New("-dry-run requires -notion")}
		}
		cfg := do.notionSettings
		ds := cfg.DataSource
		if ds == "" {
			return cliError{2, errors.New("set BOBO_NOTION_DATA_SOURCE or configure [notion] data_source")}
		}
		req := export.Notion(res.Title, strings.Join(res.NotionMarkdownLines(), "\n"), p.URL, ds, cfg.TitleProp, cfg.URLProp, 400000)
		if do.dryRun {
			body, err := req.JSON()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(env.out, string(body))
			return err
		}
		if !term.IsTerminal(os.Stdin.Fd()) {
			return cliError{2, errors.New("-notion asks for confirmation and needs a terminal on stdin")}
		}
		fmt.Fprintf(env.errw, "Send %q to Notion data source %s? [y/N] ", res.Title, ds)
		var answer string
		if _, err := fmt.Fscanln(os.Stdin, &answer); err != nil || !strings.EqualFold(answer, "y") {
			return cliError{3, errors.New("send to Notion cancelled")}
		}
		token, err := cfg.ResolveToken(env.ctx)
		if err != nil {
			return cliError{2, err}
		}
		fmt.Fprintln(env.errw, "bobo: sending to Notion...")
		pageURL, note, err := notion.New(token).Send(env.ctx, req, cfg.TitleProp, cfg.URLProp)
		if note != "" {
			fmt.Fprintln(env.errw, "bobo:", oneLine(note))
		}
		if err != nil {
			return err
		}
		return writeNotionURL(env.out, pageURL, jsonOut)
	}
	if jsonOut {
		if p.Doc.Kind == docs.Feed {
			return writeFeedDocumentJSON(env.out, p)
		}
		return do.writeJSON(env.out, url, p, res, snapshot.timestamp, siteRule)
	}
	if batchItem {
		if _, err := fmt.Fprintf(outputWriter(env, env.safeTerminal), "=== %s ===\n", oneLine(url)); err != nil {
			return err
		}
	}
	if err := do.writeBody(outputWriter(env, env.safeTerminal), p, parsed, res); err != nil {
		return err
	}
	fmt.Fprintf(env.errw, "bobo: %s view, %d lines, %d links, %s\n", res.Mode, len(res.Plain), len(res.Links), p.Elapsed.Round(time.Millisecond))
	return nil
}

func writeNotionURL(out io.Writer, pageURL string, jsonOut bool) error {
	if jsonOut {
		return json.NewEncoder(out).Encode(struct {
			NotionURL string `json:"notion_url"`
		}{pageURL})
	}
	_, err := fmt.Fprintln(out, pageURL)
	return err
}

func writeFeedDocumentJSON(out io.Writer, p *engine.Page) error {
	f, err := feeds.Parse([]byte(p.Doc.Source), p.URL, time.Now())
	if err != nil {
		return err
	}
	items := make([]feedDumpItem, 0, len(f.Entries))
	for _, e := range f.Entries {
		items = append(items, newFeedDumpItem(f.Title, e))
	}
	return json.NewEncoder(out).Encode(items)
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
	URL        string `json:"url"`
	Error      string `json:"error"`
	SiteRule   string `json:"site_rule,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Blocked    bool   `json:"blocked,omitempty"`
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
			var refusal siteRefusalError
			if env.engineName == "bobo" && errors.As(err, &refusal) {
				refusal.reason += "; -engine chrome may work"
				err = cliError{exitCode(err), refusal}
			}
			code := exitCode(err)
			if code == 2 {
				return err
			}
			failed++
			if code == 3 || worst == 0 || (code == 5 && worst == 4) {
				worst = code
			}
			fmt.Fprintf(env.errw, "bobo: %s: %s\n", oneLine(u), oneLine(err.Error()))
			if jsonOut {
				row := dumpErrJSON{URL: u, Error: err.Error(), SiteRule: rule.ID}
				var refusal siteRefusalError
				if errors.As(err, &refusal) {
					row.HTTPStatus, row.Blocked = refusal.status, refusal.blocked
				}
				if werr := json.NewEncoder(env.out).Encode(row); werr != nil {
					return cliError{3, fmt.Errorf("write output: %w", werr)}
				}
			}
			continue
		}
		var werr error
		if !jsonOut && i > 0 {
			_, werr = io.WriteString(env.out, "\n")
		}
		if werr == nil && do.format == "obsidian" {
			if err := writeObsidianDump(&env, p, res, do); err != nil {
				return err
			}
			continue
		}
		if werr == nil {
			werr = writeDumpOutput(&env, u, p, parsed, res, snapshot, rule.ID, do, jsonOut, !jsonOut)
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
		sb.WriteString(oneLine(res.Title) + "\n")
	}
	if res.Byline != "" {
		sb.WriteString(oneLine(res.Byline) + "\n")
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
			fmt.Fprintf(&sb, "[%d] %s\n", l.N, oneLine(dumpLinkTarget(res, l.URL, l.Text)))
		}
	}
	return sb.String()
}

// linksDump renders one "N URL text" line per link.
func linksDump(res *reader.Result) string {
	var sb strings.Builder
	for _, l := range res.Links {
		target := dumpLinkTarget(res, l.URL, l.Text)
		sb.WriteString(strings.TrimRight(fmt.Sprintf("%d %s %s", l.N, target, l.Text), " ") + "\n")
	}
	return sb.String()
}

func dumpLinkTarget(res *reader.Result, target, text string) string {
	for _, prefix := range []string{"bobo-diff-file:", "bobo-diff-expand:"} {
		if strings.HasPrefix(target, prefix) {
			idx, err := strconv.Atoi(strings.TrimPrefix(target, prefix))
			if err == nil && res != nil {
				if p := res.Diff(); p != nil && idx >= 0 && idx < len(p.Files) {
					f := p.Files[idx]
					if f.NewPath != "" {
						return f.NewPath
					}
					return f.OldPath
				}
			}
			return text
		}
	}
	return target
}

func writeLinksOnly(w io.Writer, res *reader.Result) error {
	_, err := io.WriteString(w, linksDump(res))
	return err
}

func (do dumpOpts) writeBody(w io.Writer, p *engine.Page, parsed *reader.Parsed, res *reader.Result) error {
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
// document, a fenced code block for a source file, else the rendered page
// as Markdown.
func markdownDump(res *reader.Result) string {
	if src := res.Source(); res.DocType == docs.Markdown && src != "" {
		return src
	}
	if src := res.Source(); res.DocType == docs.Source && src != "" {
		return fence(res.Lang(), src)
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
	if u, err := neturl.Parse(pageURL); err == nil && u.Host != "" {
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
	HTTPStatus int               `json:"http_status"`
	Status     *int              `json:"status,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Settled    bool              `json:"settled"`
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
	DocType  string `json:"doc_type,omitempty"`
	Pages    int    `json:"pages,omitempty"`
	Chapters int    `json:"chapters,omitempty"`
	Language string `json:"language,omitempty"`
	// Programming language of a source document, as [lsp] keys name it.
	SourceLang string       `json:"source_lang,omitempty"`
	Diff       *dumpDiff    `json:"diff,omitempty"`
	PR         *docs.PRMeta `json:"pr,omitempty"`
	// Present only on a disk cache hit; fetched_at is the original capture.
	Cached    bool      `json:"cached,omitempty"`
	FetchedAt time.Time `json:"fetched_at,omitzero"`
	// Present only with -controls.
	Controls *[]dumpControl `json:"controls,omitempty"`
}
type dumpDiff struct {
	Files []dumpDiffFile `json:"files"`
}
type dumpDiffFile struct {
	OldPath      string         `json:"old_path"`
	NewPath      string         `json:"new_path"`
	Status       string         `json:"status"`
	Added        int            `json:"added"`
	Deleted      int            `json:"deleted"`
	AddedWords   int            `json:"added_words"`
	DeletedWords int            `json:"deleted_words"`
	Generated    bool           `json:"generated"`
	Hunks        []dumpDiffHunk `json:"hunks"`
}
type dumpDiffHunk struct {
	Header   string `json:"header"`
	OldStart int    `json:"old_start"`
	OldLines int    `json:"old_lines"`
	NewStart int    `json:"new_start"`
	NewLines int    `json:"new_lines"`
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
	p := &engine.Page{URL: final, Elapsed: elapsed, HTTPStatus: httpStatus, Settled: settled}
	return (dumpOpts{linksOnly: linksOnly}).writeJSON(w, requested, p, res, archiveTimestamp, siteRule)
}

func (do dumpOpts) writeJSON(w io.Writer, requested string, page *engine.Page, res *reader.Result, archiveTimestamp, siteRule string) error {
	out := dumpJSON{URL: requested, FinalURL: page.URL, Title: res.Title, Byline: res.Byline,
		Mode: res.Mode.String(), Text: strings.Join(res.Plain, "\n"), Links: make([]dumpLink, 0, len(res.Links)), ElapsedMS: page.Elapsed.Milliseconds(),
		HTTPStatus: page.HTTPStatus, Settled: page.Settled, Blocked: res.DocType == docs.HTML && botcheck.BlockedHTML(res.Title, res.Plain, page.HTML), NextURL: res.NextURL, PrevURL: res.PrevURL, SiteRule: siteRule,
		CanonicalURL: res.Canonical, Feeds: make([]dumpFeed, 0, len(res.Feeds)),
		Cached: page.Cached, FetchedAt: page.FetchedAt}
	for _, f := range res.Feeds {
		out.Feeds = append(out.Feeds, dumpFeed(f))
	}
	if page.ViewSource {
		status := page.HTTPStatus
		out.Status = &status
		out.Headers = page.ResponseHeaders
	}
	if res.DocType != docs.HTML {
		out.SiteRule = "" // site rules do not apply to documents
		out.Chapters, out.Language = res.Chapters, page.Doc.Meta.Language
		out.DocType, out.Pages, out.SourceLang = res.DocType.String(), res.Pages, res.Lang()
	}
	if res.DocType == docs.Diff {
		out.PR = page.Doc.Meta.PR
		if p := res.Diff(); p != nil {
			d := &dumpDiff{}
			for _, f := range p.Files {
				jf := dumpDiffFile{OldPath: f.OldPath, NewPath: f.NewPath, Status: f.Status, Added: f.Added, Deleted: f.Deleted, AddedWords: f.AddedWords, DeletedWords: f.DeletedWords, Generated: f.Generated}
				for _, h := range f.Hunks {
					jf.Hunks = append(jf.Hunks, dumpDiffHunk{Header: fmt.Sprintf("@@ -%d,%d +%d,%d @@ %s", h.OldStart, h.OldLines, h.NewStart, h.NewLines, h.Section), OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines})
				}
				d.Files = append(d.Files, jf)
			}
			out.Diff = d
		}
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
	for _, l := range res.Links {
		if strings.HasPrefix(l.URL, "bobo-diff-file:") || strings.HasPrefix(l.URL, "bobo-diff-expand:") {
			from := fmt.Sprintf("[%d]: %s\n", l.N, l.URL)
			to := fmt.Sprintf("[%d]: %s\n", l.N, dumpLinkTarget(res, l.URL, l.Text))
			md = strings.Replace(md, from, to, 1)
		}
	}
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
		out.Links = append(out.Links, dumpLink{l.N, dumpLinkTarget(res, l.URL, l.Text), l.Text})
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
	origin   string
	approved map[string]bool
	lookup   func(string) (string, bool) // os.LookupEnv, or a request's credentials in the daemon

	mu     sync.Mutex
	failed error
}

func newDumpAuth(target string) *dumpAuth {
	return newDumpAuthWithOrigins(target, authOriginsFromEnv())
}

func authOriginsFromEnv() []string {
	var origins []string
	for _, origin := range strings.Split(os.Getenv("BOBO_AUTH_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			origins = append(origins, origin)
		}
	}
	return origins
}

func newDumpAuthWithOrigins(target string, origins []string) *dumpAuth {
	d := &dumpAuth{origin: originOf(target), lookup: os.LookupEnv, approved: map[string]bool{}}
	for _, origin := range origins {
		if canonical := originOf(origin); canonical != "" && canonical == strings.TrimRight(origin, "/") {
			d.approved[canonical] = true
		}
	}
	return d
}

// begin clears any refusal recorded for the previous URL in a batch. The
// default approved origin remains the batch's first requested origin.
func (d *dumpAuth) begin(target string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failed = nil
}

func (d *dumpAuth) handle(_ context.Context, c engine.AuthChallenge) engine.AuthResponse {
	d.mu.Lock()
	defer d.mu.Unlock()
	refuse := func(format string, a ...any) engine.AuthResponse {
		if d.failed == nil {
			d.failed = cliError{3, fmt.Errorf(format, a...)}
		}
		return engine.AuthResponse{Cancel: true}
	}
	user, haveUser := d.lookup("BOBO_AUTH_USER")
	pass, havePass := d.lookup("BOBO_AUTH_PASS")
	switch {
	case !haveUser || !havePass || user == "":
		return refuse("%s requires authentication; set BOBO_AUTH_USER and BOBO_AUTH_PASS", c.Origin)
	case c.Retry:
		return refuse("%s rejected BOBO_AUTH_USER / BOBO_AUTH_PASS", c.Origin)
	case c.Proxy || (originOf(c.Origin) != d.origin && !d.approved[originOf(c.Origin)]):
		return refuse("refusing to send BOBO_AUTH_USER / BOBO_AUTH_PASS to %s; they are only used for %s", c.Origin, d.origin)
	case insecureNonLoopback(c.Origin) && !d.approved[originOf(c.Origin)]:
		return refuse("refusing Basic auth over plain HTTP to %s; list this exact origin in BOBO_AUTH_ORIGINS to allow it", c.Origin)
	}
	return engine.AuthResponse{Username: user, Password: pass}
}

func insecureNonLoopback(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil || strings.ToLower(u.Scheme) != "http" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

func (d *dumpAuth) err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.failed
}

// originOf returns scheme://host[:port] in lower case with default ports
// dropped, or "" when raw is not an http(s) URL.
func originOf(raw string) string {
	u, err := neturl.Parse(raw)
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

// fence wraps src in a Markdown code fence longer than any backtick run in
// it, so the block cannot end early.
func fence(lang, src string) string {
	n, run := 3, 0
	for _, c := range src {
		if c == '`' {
			run++
			n = max(n, run+1)
		} else {
			run = 0
		}
	}
	f := strings.Repeat("`", n)
	return f + lang + "\n" + strings.TrimSuffix(src, "\n") + "\n" + f + "\n"
}
