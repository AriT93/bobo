package cli

import (
	"errors"
	flagpkg "flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/feeds"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/pagecache"
	"github.com/AriT93/bobo/internal/reader"
	resumestore "github.com/AriT93/bobo/internal/resume"
	"github.com/AriT93/bobo/internal/secrets"
	"github.com/AriT93/bobo/internal/siterules"
	"github.com/AriT93/bobo/internal/tour"
	"github.com/AriT93/bobo/internal/ui"
	"github.com/AriT93/bobo/internal/warm"
)

type commandMode int

const (
	commandHelp commandMode = iota
	commandVersion
	commandCompletion
	commandInstallCompletion
	commandHistory
	commandCachePurge
	commandLogin
	commandConfig
	commandKeys
	commandLater
	commandTourList
	commandTourClear
	commandServe
	commandDump
	commandFeedsImport
	commandFeedsExport
	commandMan
	commandInstallMan
	commandInfo
	commandInstallInfo
	commandTUI
)

// options holds the selected command and its effective settings.
type options struct {
	command commandMode
	cfg     *settings

	completion string // the spec -completion prints

	statePath        string
	feedFile         string
	resumeID         string
	resumeNotice     string
	clearHistory     bool
	engine           engine.Backend
	browser          engine.Options
	logPath, profile string
	profileFromFlag  bool
	serveIdle        time.Duration
	cache            pagecache.Policy
	startupErr       error
	stdinDir         string
	stdinPending     bool

	target, pickDir            string
	batch                      []string
	view                       reader.Mode
	width                      int
	timeout, settle, waitLogin time.Duration
	waitFor                    string
	offline                    bool

	siteOverrides siterules.Overrides

	dump dumpOpts
	json bool
	warm *warm.Request

	private, center, yankMarkers, startTour bool
	colors                                  *colorprofile.Profile
	images                                  ui.ImageMode
}

func looksLikeDiff(body []byte) bool {
	s := string(body[:min(len(body), 64<<10)])
	if strings.Contains(s, "diff --git ") || regexp.MustCompile(`(?m)^From [0-9a-fA-F]{7,40}(?: |$)`).MatchString(s) {
		return true
	}
	return strings.Contains(s, "--- ") && strings.Contains(s, "+++ ") && strings.Contains(s, "@@")
}

func resolvePickDir(args []string) (string, error) {
	dir := "."
	switch len(args) {
	case 0:
	case 1:
		dir = args[0]
		if dir == "" {
			return "", errors.New("-pick: directory is empty")
		}
	default:
		return "", errors.New("-pick takes at most one directory")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("-pick: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("-pick: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("-pick: %q is not a directory", dir)
	}
	return abs, nil
}

func parseOptions(args []string) (options, error) {
	flag := flagpkg.NewFlagSet("bobo", flagpkg.ContinueOnError)
	var (
		blockResources = flag.Bool("block-resources", true, "block browser image, media and font requests")
		jsonOut        = flag.Bool("json", false, "emit JSON with -dump or -keys")
		notionSend     = flag.Bool("notion", false, "with -dump, confirm and send the page to Notion (experimental)")
		dryRun         = flag.Bool("dry-run", false, "with -dump -notion, print the Notion request without sending")
		format         = flag.String("format", "plain", "with -dump, output format: plain, md, html, org, or obsidian")
		vault          = flag.String("vault", "", "with -format obsidian, Obsidian vault path; $BOBO_OBSIDIAN_VAULT")
		vaultFolder    = flag.String("vault-folder", "", "with -format obsidian, folder in the vault (default Clippings)")
		dump           = flag.Bool("dump", false, "render the page to stdout and exit (no TUI)")
		login          = flag.Bool("login", false, "sign in with a visible browser on a persistent profile")
		maxChars       = flag.Int("max-chars", 0, "with -dump, limit each text or Markdown body to N characters, cut at a line boundary where possible")
		offset         = flag.Int("offset", 0, "with -dump, start at character K, rounded down to the start of its line")
		links          = flag.Bool("links", false, "with -dump, append the numbered link list")
		linksOnly      = flag.Bool("links-only", false, "with -dump, print only the numbered links (\"N URL text\"); JSON omits text")
		selectCSS      = flag.String("select", "", "with -dump, render only elements matching this CSS selector (page view; overrides site selection)")
		controls       = flag.Bool("controls", false, "with -dump, list numbered links and form controls (page view); JSON adds controls")
		doArg          = flag.String("do", "", "with -dump, run ';'-separated actions (fill N=TEXT, select N=VALUE, check N, uncheck N, click N, submit N, wait CSS, waitnav [DURATION]), then dump the result; write \\; for a literal ';'")

		waitLogin         = flag.Duration("wait-login", defaultWaitLogin, "watch a sign-in page this long for script navigations (TUI), and the default for -do waitnav; $BOBO_WAIT_LOGIN")
		pickFiles         = flag.Bool("pick", false, "open the file finder in optional DIR (default: working directory)")
		page              = flag.Bool("page", false, "start in page view (overrides the site rule’s view)")
		resumeID          = flag.String("resume", "", "resume the last bobo page reported under this ID")
		center            = flag.Bool("center", false, "center the text column in the interactive reader; $BOBO_CENTER")
		pdfLayout         = flag.Bool("pdf-layout", false, "preserve PDF columns and tables; $BOBO_PDF_LAYOUT")
		pagesArg          = flag.String("pages", "", "with -dump on a PDF, extract pages N or N-M")
		width             = flag.Int("width", 80, "maximum text width")
		engineName        = flag.String("engine", engine.Default, "web engine: "+strings.Join(engines.Names(), ", ")+" (bobo and lightpanda are experimental)")
		chrome            = flag.String("chrome", "", "browser binary for the selected engine (Chrome also checks $BOBO_CHROME)")
		search            = flag.String("search", "", "search URL with one %s for the query (default DuckDuckGo HTML); $BOBO_SEARCH")
		noSandbox         = flag.Bool("no-sandbox", false, "pass --no-sandbox to Chromium (needed as root)")
		yankMarkers       = flag.Bool("yank-markers", false, "keep numbered link markers when yanking a visual selection")
		imagesArg         = flag.String("images", "auto", "inline images: auto (probe for Kitty graphics), on, or off; $BOBO_IMAGES")
		colorsArg         = flag.String("colors", "auto", "color depth: auto, truecolor, 256, 16, or none (none keeps bold and reverse); $BOBO_COLORS")
		timeout           = flag.Duration("timeout", 30*time.Second, "page load timeout")
		settle            = flag.Duration("settle", 2*time.Second, "extra time for late scripts to change the DOM (overrides site timing)")
		logPath           = flag.String("log", os.Getenv("BOBO_LOG"), "write browser diagnostics to this file")
		profile           = flag.String("profile", "", "keep cookies/sessions in this directory between runs (\"default\" uses the engine profile); empty is ephemeral")
		urlsFrom          = flag.String("urls-from", "", "with -dump, read URLs (one per line, blank lines ignored) from this file, or - for stdin; output is one JSON object per URL with -json")
		waitFor           = flag.String("wait-for", "", "with -dump, wait for a CSS selector up to -timeout; an empty value clears a site wait selector")
		archiveMode       = flag.String("archive", "off", "with -dump, use Wayback snapshots: off, auto, or always")
		capture           = flag.Bool("capture", false, "with -dump -format org, also open the saved file in Emacs via $BOBO_EMACSCLIENT")
		serve             = flag.Bool("serve", false, "run a warm browser daemon that -dump reuses (Unix socket in a per-user 0700 directory)")
		serveIdle         = flag.Duration("serve-idle", warm.DefaultIdle, "with -serve, exit after this long with no requests")
		noServe           = flag.Bool("no-serve", false, "with -dump, do not use the warm browser daemon")
		maxAge            = flag.Duration("max-age", 0, "reuse disk snapshots up to this age (default: 0 for dumps, 1h in the TUI); $BOBO_MAX_AGE")
		offline           = flag.Bool("offline", false, "read pages only from disk cache, regardless of age")
		noCache           = flag.Bool("no-cache", false, "disable disk cache reads and writes")
		showVer           = flag.Bool("version", false, "print version and exit")
		feedsMode         = flag.Bool("feeds", false, "open the feed reader")
		feedsImport       = flag.String("feeds-import", "", "import subscriptions from an OPML file")
		feedsExport       = flag.Bool("feeds-export", false, "export subscriptions as OPML")
		completion        = flag.String("completion", "", "print shell completion and exit: carapace, zsh, bash, fish")
		installCompletion = flag.Bool("install", false, "with -completion carapace, install the generated spec")
		showMan           = flag.Bool("man", false, "print the bobo(1) manual page and exit")
		installMan        = flag.Bool("install-man", false, "install bobo(1) under the user man directory and exit")
		manDir            = flag.String("man-dir", "", "with -install-man, override the man root directory")
		showInfo          = flag.Bool("info", false, "print the GNU Info manual as plain text and exit")
		installInfo       = flag.Bool("install-info", false, "install the GNU Info manual and exit")
		infoDir           = flag.String("info-dir", "", "with -install-info, override the Info directory")
		private           = flag.Bool("private", envBool("BOBO_PRIVATE"), "do not read or write history; $BOBO_PRIVATE=1")
		historyList       = flag.Bool("history", false, "print visited pages (time URL title), newest first, and exit")
		historyClear      = flag.Bool("history-clear", false, "delete the history file and exit")
		cachePurge        = flag.Bool("cache-purge", false, "delete all cached pages and exit")
		configPath        = flag.String("config", "", "config file (default $XDG_CONFIG_HOME/bobo/config.toml; none disables it); $BOBO_CONFIG")
		showKeys          = flag.Bool("keys", false, "print the effective keymap and exit")
		printCfg          = flag.Bool("print-config", false, "print the effective config with the source of each value, then exit")
		later             = flag.Bool("later", false, "add the URLs (or -urls-from) to the read-later tour and exit")
		tourStart         = flag.Bool("tour", false, "start the TUI at the next tour item, removing it from the tour")
		tourList          = flag.Bool("tour-list", false, "print the tour (URL title), next first, and exit")
		tourClear         = flag.Bool("tour-clear", false, "delete the tour file and exit")
	)
	secretsProvider := flag.String("secrets-provider", secrets.ProviderAuto, "interactive password manager: 1password, keepassxc, keepassxc-cli, bitwarden, pass, gopass, or auto; $BOBO_SECRETS_PROVIDER")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: bobo [flags] [url | file | search terms]\n\n")
		flag.PrintDefaults()
	}
	if err := flag.Parse(args); err != nil {
		if errors.Is(err, flagpkg.ErrHelp) {
			return options{}, nil
		}
		return options{}, cliError{2, err}
	}
	set := map[string]bool{}
	flag.Visit(func(f *flagpkg.Flag) { set[f.Name] = true })
	if *installCompletion && !set["completion"] {
		return options{}, cliError{2, errors.New("-install requires -completion carapace")}
	}
	if *installCompletion && *completion != "carapace" {
		return options{}, cliError{2, errors.New("-install is only supported with -completion carapace")}
	}
	var pickDir string
	if *pickFiles {
		for _, mode := range []string{"dump", "login", "resume", "serve", "feeds", "feeds-import", "feeds-export",
			"version", "completion", "man", "install-man", "keys", "print-config", "history", "history-clear",
			"cache-purge", "later", "tour", "tour-list", "tour-clear"} {
			if set[mode] {
				return options{}, cliError{2, fmt.Errorf("-pick cannot be combined with -%s", mode)}
			}
		}
		var err error
		pickDir, err = resolvePickDir(flag.Args())
		if err != nil {
			return options{}, cliError{2, err}
		}
	}
	if *showKeys {
		if flag.NArg() > 0 {
			return options{}, cliError{2, errors.New("-keys takes no URL")}
		}
		for _, name := range slices.Sorted(maps.Keys(set)) {
			switch name {
			case "keys", "config", "json":
			default:
				return options{}, cliError{2, fmt.Errorf("-keys cannot be combined with -%s", name)}
			}
		}
	}
	if *showMan || *installMan {
		if *showMan && *installMan || (*manDir != "" && !*installMan) || flag.NArg() > 0 {
			return options{}, cliError{2, errors.New("-man and -install-man take no URL; -man-dir requires -install-man")}
		}
		if *showMan {
			return options{command: commandMan}, nil
		}
		return options{command: commandInstallMan, feedFile: *manDir}, nil
	}
	if *manDir != "" {
		return options{}, cliError{2, errors.New("-man-dir requires -install-man")}
	}
	if *showInfo || *installInfo {
		if *showInfo && *installInfo || (*infoDir != "" && !*installInfo) || flag.NArg() > 0 {
			return options{}, cliError{2, errors.New("-info and -install-info take no URL; -info-dir requires -install-info")}
		}
		if *showInfo {
			return options{command: commandInfo}, nil
		}
		return options{command: commandInstallInfo, feedFile: *infoDir}, nil
	}
	if *infoDir != "" {
		return options{}, cliError{2, errors.New("-info-dir requires -install-info")}
	}
	if *feedsImport != "" || *feedsExport {
		if (*feedsImport != "" && *feedsExport) || flag.NArg() > 0 || *dump || *feedsMode {
			return options{}, cliError{2, fmt.Errorf("-feeds-import and -feeds-export take no URL and cannot be combined")}
		}
		path, err := feeds.StatePath()
		if err != nil {
			return options{}, err
		}
		mode := commandFeedsExport
		file := ""
		if *feedsImport != "" {
			mode = commandFeedsImport
			file = *feedsImport
		}
		return options{command: mode, statePath: path, feedFile: file}, nil
	}
	var loginURL string
	if *login {
		if *private {
			return options{}, cliError{2, errors.New("-login cannot be combined with -private or BOBO_PRIVATE")}
		}
		for name := range set {
			switch name {
			case "login", "private", "profile", "engine", "chrome", "config", "no-sandbox":
			default:
				return options{}, cliError{2, fmt.Errorf("-login cannot be combined with -%s", name)}
			}
		}
		var err error
		loginURL, err = loginTarget(flag.Args())
		if err != nil {
			return options{}, err
		}
		if err := checkLoginDisplay(runtime.GOOS, os.Getenv); err != nil {
			return options{}, cliError{2, err}
		}
	}
	if *showVer {
		return options{command: commandVersion}, nil
	}
	if set["completion"] {
		if !slices.Contains(completionShells, *completion) {
			return options{}, cliError{2, fmt.Errorf("-completion %q: supported shells are %s", *completion, strings.Join(completionShells, ", "))}
		}
		if *installCompletion {
			return options{command: commandInstallCompletion, completion: carapaceSpec(flag)}, nil
		}
		return options{command: commandCompletion, completion: shellCompletion(flag, *completion)}, nil
	}
	if *historyList || *historyClear {
		if (*historyList && *historyClear) || *dump || *serve || *cachePurge || flag.NArg() > 0 || *later || *tourStart || *tourList || *tourClear {
			return options{}, cliError{2, fmt.Errorf("-history and -history-clear take no URL and no other mode")}
		}
		if *private {
			return options{}, cliError{2, fmt.Errorf("history is off with -private or BOBO_PRIVATE")}
		}
		path, err := history.DefaultPath()
		if err != nil {
			return options{}, err
		}
		return options{command: commandHistory, statePath: path, clearHistory: *historyClear}, nil
	}
	if *cachePurge {
		if flag.NArg() > 0 || *dump || *serve || *historyList || *historyClear || *later || *tourStart || *tourList || *tourClear {
			return options{}, cliError{2, errors.New("-cache-purge takes no URL and cannot be combined with another mode")}
		}
		dir, err := xdgDir("XDG_CACHE_HOME", ".cache")
		if err != nil {
			return options{}, err
		}
		return options{command: commandCachePurge, cache: pagecache.Policy{Dir: filepath.Join(dir, "bobo")}}, nil
	}
	cfg, err := loadSettings(set, flagValues{config: *configPath, engine: *engineName, images: *imagesArg, colors: *colorsArg,
		profile: *profile, search: *search, secretsProvider: *secretsProvider, width: *width, maxAge: *maxAge, center: *center, pdfLayout: *pdfLayout, waitLogin: *waitLogin}, os.Getenv)
	if err != nil {
		return options{}, err
	}
	for _, w := range cfg.warnings {
		fmt.Fprintln(os.Stderr, "bobo:", w)
	}
	backend, err := engines.Lookup(cfg.engine.value)
	if err != nil {
		return options{}, cliError{2, err}
	}

	bopts := engine.Options{ExecPath: *chrome, NoSandbox: *noSandbox}
	if backend.Name == "bobo" {
		bopts.LoginBrowser, bopts.ExecPath = *chrome, ""
	}
	if *login {
		return options{command: commandLogin, target: loginURL, cfg: cfg, engine: backend, browser: bopts}, nil
	}
	if *showKeys {
		return options{command: commandKeys, cfg: cfg, json: *jsonOut}, nil
	}
	if *printCfg {
		return options{command: commandConfig, cfg: cfg}, nil
	}
	*width, _ = strconv.Atoi(cfg.width.value)
	*center, _ = strconv.ParseBool(cfg.center.value)
	*pdfLayout = cfg.pdfLayout.value == "true"
	*waitLogin, _ = time.ParseDuration(cfg.waitLogin.value)
	if set["pages"] && !*dump {
		return options{}, cliError{2, fmt.Errorf("-pages requires -dump on a PDF")}
	}
	var pages *string
	if set["pages"] {
		pages = pagesArg
	}
	docOpts, err := pdfOptions(*pdfLayout, pages, nil)
	if err != nil {
		return options{}, err
	}

	if n := countTrue(*later, *tourStart, *tourList, *tourClear); n > 0 {
		if n > 1 || *dump || *serve || *historyList || *historyClear {
			return options{}, cliError{2, fmt.Errorf("-later, -tour, -tour-list and -tour-clear do not combine with each other or another mode")}
		}
		if (*tourStart || *tourList || *tourClear) && (flag.NArg() > 0 || *urlsFrom != "") {
			return options{}, cliError{2, fmt.Errorf("-tour, -tour-list and -tour-clear take no URL")}
		}
		if !*tourStart {
			path, err := tour.DefaultPath()
			if err != nil {
				return options{}, err
			}
			switch {
			case *later:
				urls, err := laterTargets(flag.Args(), *urlsFrom, os.Stdin)
				if err != nil {
					return options{}, err
				}
				return options{command: commandLater, statePath: path, batch: urls}, nil
			case *tourList:
				return options{command: commandTourList, statePath: path}, nil
			default:
				return options{command: commandTourClear, statePath: path}, nil
			}
		}
	}

	if *jsonOut && !*dump {
		return options{}, cliError{2, fmt.Errorf("-json requires -dump or -keys")}
	}
	if (*notionSend || *dryRun) && !*dump {
		return options{}, cliError{2, fmt.Errorf("-notion and -dry-run require -dump")}
	}
	if *notionSend && (*urlsFrom != "" || len(flag.Args()) > 1) {
		return options{}, cliError{2, fmt.Errorf("-notion accepts one URL")}
	}
	if (*serve && (*offline || *dump || flag.NArg() > 0 || *profile != "" || *urlsFrom != "")) || (*noServe && !*dump) {
		return options{}, cliError{2, fmt.Errorf("-serve takes no URL, -offline, -dump or -profile; -no-serve requires -dump")}
	}

	if *waitFor != "" && !*dump {
		return options{}, cliError{2, fmt.Errorf("-wait-for requires -dump")}
	}

	formatSet, selectSet, archiveSet := set["format"], set["select"], set["archive"]
	maxCharsSet := set["max-chars"]
	pagingSet := maxCharsSet || set["offset"]
	if (archiveSet && !*dump) || !validArchiveMode(*archiveMode) {
		return options{}, cliError{2, fmt.Errorf("-archive requires -dump and accepts off, auto, or always")}
	}
	if *offline && *archiveMode != "off" {
		return options{}, cliError{2, fmt.Errorf("-archive needs the network and cannot be combined with -offline")}
	}
	if (*format != "plain" && *format != "md" && *format != "html" && *format != "org" && *format != "obsidian") || (formatSet && !*dump) || (*jsonOut && formatSet) {
		return options{}, cliError{2, fmt.Errorf("-format requires -dump, accepts plain, md, html, org, or obsidian, and cannot be combined with -json")}
	}
	if pagingSet && (!*dump || *format == "org" || *format == "obsidian" || (maxCharsSet && *maxChars <= 0) || *offset < 0) {
		return options{}, cliError{2, fmt.Errorf("-max-chars and -offset require a plain, Markdown, HTML, or JSON dump; -max-chars must be positive and -offset nonnegative")}
	}
	if (*links || *linksOnly) && *format == "html" {
		return options{}, cliError{2, fmt.Errorf("-links and -links-only cannot be combined with -format html")}
	}
	if (*linksOnly || selectSet) && !*dump {
		return options{}, cliError{2, fmt.Errorf("-links-only and -select require -dump")}
	}
	if (*linksOnly || selectSet) && (*format == "org" || *format == "obsidian") {
		return options{}, cliError{2, fmt.Errorf("-links-only and -select cannot be combined with -format %s", *format)}
	}
	var actions []doAction
	if set["do"] {
		if !*dump {
			return options{}, cliError{2, fmt.Errorf("-do requires -dump")}
		}
		if *offline || *archiveMode != "off" || *format == "org" || *urlsFrom != "" {
			return options{}, cliError{2, fmt.Errorf("-do needs a live page and cannot be combined with -offline, -archive, -format org or -urls-from")}
		}
		var err error
		if actions, err = parseActions(*doArg); err != nil {
			return options{}, err
		}
	}
	if *controls {
		if !*dump {
			return options{}, cliError{2, fmt.Errorf("-controls requires -dump")}
		}
		if *offline || *links || *linksOnly || formatSet {
			return options{}, cliError{2, fmt.Errorf("-controls needs a live page and cannot be combined with -offline, -links, -links-only or -format")}
		}
		// Numbers match page view.
		*page = true
		set["page"] = true
	}
	var client []string
	if *capture {
		if !*dump || *format != "org" {
			return options{}, cliError{2, fmt.Errorf("-capture requires -dump -format org")}
		}
		if client = ui.ClientArgv(cfg.emacs.value); len(client) == 0 {
			return options{}, cliError{2, fmt.Errorf("-capture needs BOBO_EMACSCLIENT set to the emacsclient command")}
		}
	}
	sel, err := dumpSelector(selectSet, *selectCSS)
	if err != nil {
		return options{}, err
	}
	if *urlsFrom != "" && !*dump {
		return options{}, cliError{2, fmt.Errorf("-urls-from requires -dump")}
	}
	if *urlsFrom != "" && flag.NArg() > 0 {
		return options{}, cliError{2, fmt.Errorf("-urls-from cannot be combined with URL arguments")}
	}
	target := ""
	if !*pickFiles {
		target = strings.Join(flag.Args(), " ")
	}
	if *feedsMode {
		if target != "" {
			return options{}, cliError{2, fmt.Errorf("-feeds takes no URL")}
		}
		target = "feeds:"
	}
	if set["resume"] {
		if !resumestore.ValidID(*resumeID) {
			return options{}, cliError{2, fmt.Errorf("invalid -resume id")}
		}
		if target != "" {
			return options{}, cliError{2, fmt.Errorf("-resume cannot be combined with a URL")}
		}
	}
	var batch []string
	stdinDir := ""
	keepStdinDir := false
	defer func() {
		if stdinDir != "" && !keepStdinDir {
			_ = os.RemoveAll(stdinDir)
		}
	}()
	stdinPending := false
	// An explicit target always wins. In particular, never inspect stdin for
	// a terminal or character device when a URL/file argument or -resume is present.
	if strings.TrimSpace(target) == "" && !set["resume"] && flag.NArg() == 0 && *urlsFrom == "" && !*serve && !*pickFiles && stdinDocumentFile(os.Stdin) {
		stdinDir, err = os.MkdirTemp("", "bobo-stdin-")
		if err != nil {
			return options{}, err
		}
		if *dump {
			body, readErr := io.ReadAll(io.LimitReader(os.Stdin, docs.MaxSize(docs.Diff)+1))
			if readErr != nil {
				return options{}, readErr
			}
			if int64(len(body)) > docs.MaxSize(docs.Diff) {
				return options{}, fmt.Errorf("stdin over %d MiB", docs.MaxSize(docs.Diff)>>20)
			}
			ext := ".txt"
			if looksLikeDiff(body) {
				ext = ".diff"
			}
			path := filepath.Join(stdinDir, "stdin"+ext)
			if err = os.WriteFile(path, body, 0600); err != nil {
				return options{}, err
			}
			target = path
		} else {
			stdinPending = true
		}
	}
	if !*dump && strings.TrimSpace(target) == "" && !stdinPending && !set["resume"] && !*tourStart && !*pickFiles {
		target = cfg.home.value
	}
	if *dump {
		var err error
		if batch, err = dumpTargets(flag.Args(), *urlsFrom, os.Stdin); err != nil {
			return options{}, err
		}
		if len(batch) == 0 && *urlsFrom == "" && strings.TrimSpace(target) == "" {
			return options{}, cliError{2, fmt.Errorf("-dump needs a URL")}
		}
		if actions != nil && len(batch) > 1 {
			return options{}, cliError{2, fmt.Errorf("-do takes one URL, got %d", len(batch))}
		}
		if actions != nil && len(batch) == 1 {
			target, batch = batch[0], nil
		}
		if *format == "org" {
			if len(batch) > 1 {
				return options{}, cliError{2, fmt.Errorf("-format org accepts one URL, got %d", len(batch))}
			}
			if len(batch) == 1 {
				target, batch = batch[0], nil
			}
		}
	}
	// A web search never returns a PDF, so fail before loading it.
	if *dump && pages != nil && batch == nil && ui.IsSearch(target) {
		return options{}, cliError{2, fmt.Errorf("-pages requires a PDF; %q is not a URL or an existing file", strings.TrimSpace(target))}
	}
	if *width <= 0 || *timeout <= 0 || *settle < 0 {
		return options{}, cliError{2, fmt.Errorf("width and timeout must be positive; settle must be nonnegative")}
	}
	colors, ok := colorProfile(cfg.colors.value, os.Getenv("TERM"))
	if !ok {
		return options{}, cliError{2, fmt.Errorf("-colors accepts auto, truecolor, 256, 16, or none")}
	}
	siteOverrides := siterules.Overrides{View: set["page"], WaitFor: set["wait-for"], Settle: set["settle"], Select: selectSet}
	mode := reader.Reader
	if *page {
		mode = reader.Page
	}

	bopts.AllowHeavyResources = !*blockResources
	bopts.Documents = docOpts
	bopts.LocalAccess = cfg.localAccess
	opts := options{
		command: commandTUI, cfg: cfg, engine: backend, browser: bopts, logPath: *logPath,
		target: target, pickDir: pickDir, batch: batch, width: *width, view: mode,
		timeout: *timeout, settle: *settle, waitFor: *waitFor, waitLogin: *waitLogin,
		private: *private, offline: *offline, center: *center, colors: colors,
		resumeID:    *resumeID,
		yankMarkers: *yankMarkers, startTour: *tourStart, siteOverrides: siteOverrides,
		stdinDir:     stdinDir,
		stdinPending: stdinPending,
	}
	if *serve {
		// The daemon uses an ephemeral profile, even when the config has one.
		opts.command, opts.serveIdle = commandServe, *serveIdle
		keepStdinDir = true
		return opts, nil
	}

	opts.profile = cfg.profile.value
	opts.profileFromFlag = set["profile"]
	// Report cache and image settings errors after opening the log and
	// resolving the browser profile, in the same order as browser startup.
	opts.cache, err = cachePolicy(*dump, *offline, *noCache || opts.profile != "", cfg.cacheMaxAge, cfg.cacheMaxSize)
	if err != nil {
		opts.startupErr = cliError{2, err}
	}
	opts.cache.Engine = backend.Name
	if !*dump {
		images, ok := ui.ParseImageMode(cfg.images.value)
		if !ok && opts.startupErr == nil {
			opts.startupErr = cliError{2, fmt.Errorf("-images accepts auto, on, or off")}
		}
		opts.images = images
		keepStdinDir = true
		return opts, nil
	}

	opts.command, opts.json = commandDump, *jsonOut
	opts.dump = dumpOpts{
		diffPalette: cfg.diffPalette.value,
		links:       *links, linksOnly: *linksOnly, sel: sel, capture: client,
		format: *format, archiveMode: *archiveMode, exportDir: cfg.exportDir.value,
		obsidianVault:  firstNonEmpty(*vault, cfg.obsidianVault.value),
		obsidianFolder: firstNonEmpty(*vaultFolder, cfg.obsidianFolder.value),
		obsidianTags:   cfg.obsidianTags.value, obsidianOpen: cfg.obsidianOpen.value,
		opener:    cfg.opener.value,
		siteRules: cfg.siteRules, siteOverrides: siteOverrides,
		paging: dumpPaging{limit: *maxChars, offset: *offset}, requirePDF: pages != nil,
		controls: *controls, actions: actions, waitLogin: *waitLogin,
		notion: *notionSend, dryRun: *dryRun,
	}
	if !*noServe && !*notionSend && *format != "org" && opts.profile == "" {
		req := &warm.Request{
			Engine: backend.Name,
			Batch:  batch != nil, Page: *page, Width: opts.width, Timeout: opts.timeout, Settle: opts.settle,
			WaitFor: opts.waitFor, Archive: opts.dump.archiveMode, Links: opts.dump.links, LinksOnly: opts.dump.linksOnly,
			HasSelect: selectSet, Select: *selectCSS, JSON: opts.json, AllowHeavy: bopts.AllowHeavyResources,
			Markdown: opts.dump.format == "md", HTML: opts.dump.format == "html",
			MaxChars: opts.dump.paging.limit, Offset: opts.dump.paging.offset,
			MaxAge: opts.cache.MaxAge, Offline: opts.cache.Offline, CacheDir: opts.cache.Dir, CacheMaxBytes: opts.cache.MaxBytes,
			Controls: opts.dump.controls, Do: *doArg, LocalAccess: cfg.localAccess,
			PDFLayout: *pdfLayout, Pages: pages,
		}
		// Unset, these keep the older protocol for an older daemon.
		if set["do"] {
			req.WaitLogin = opts.waitLogin
		}
		if len(cfg.siteSpecs) > 0 {
			req.Site = &warm.SiteOptions{Rules: cfg.siteSpecs, Overrides: siteOverrides}
		}
		opts.warm = req
	}
	keepStdinDir = true
	return opts, nil
}
