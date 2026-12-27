package cli

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/AriT93/bobo/internal/config"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/export"
	"github.com/AriT93/bobo/internal/forge"
	"github.com/AriT93/bobo/internal/keymap"
	"github.com/AriT93/bobo/internal/lsp"
	"github.com/AriT93/bobo/internal/notion"
	"github.com/AriT93/bobo/internal/secrets"
	"github.com/AriT93/bobo/internal/siterules"
	"github.com/AriT93/bobo/internal/ui"
)

// setting is one effective value and where it came from: "flag",
// "env NAME", "config", or "default".
type setting struct {
	value, source string
}

// settings is the effective configuration after applying the precedence
// flag > env var > config file > default.
type settings struct {
	Forge                                                                    map[string]forge.HostConfig
	path                                                                     string // config file; "" when disabled
	missing                                                                  bool   // the default config file does not exist
	engine                                                                   setting
	images, colors, width                                                    setting
	center                                                                   setting
	profile, exportDir, emacs                                                setting
	notionDataSource, notionTitleProp, notionURLProp                         setting
	notionTokenCommand                                                       []string
	obsidianVault, obsidianFolder, obsidianTags, obsidianOpen, obsidianInbox setting
	opener, subscribe, finder                                                setting
	openFinder                                                               []string
	cacheMaxAge, cacheMaxSize                                                setting // cacheMaxAge "" means the mode's default
	search                                                                   setting
	pdfLayout                                                                setting
	inbox, inboxViaEmacs                                                     setting
	orgProtocol, orgProtocolTemplate                                         setting
	waitLogin                                                                setting
	feedRefresh                                                              time.Duration
	terminalStatus                                                           bool
	home                                                                     setting
	version                                                                  string
	secretsProvider                                                          setting
	diffPalette, diffProse                                                   setting
	localAccess                                                              []string          // [sso] local_access
	keywords                                                                 map[string]string // effective table, after validation
	keywordSource                                                            map[string]string // "default" or "config"
	keymap                                                                   *keymap.Map
	keys                                                                     config.Keys
	commands                                                                 map[int]ui.Command    // [commands], keyed 1 to 9
	lsp                                                                      map[string]lsp.Server // [lsp], by language
	warnings                                                                 []string
	siteSpecs                                                                []siterules.Spec
	siteRules                                                                siterules.Rules
}

func (s *settings) notionSettings(token notion.Token) notion.Settings {
	return notion.Settings{
		DataSource: s.notionDataSource.value, TitleProp: s.notionTitleProp.value, URLProp: s.notionURLProp.value,
		Token: token, TokenCommand: s.notionTokenCommand,
	}
}

// flagValues are the flag values that the config file can also set.
type flagValues struct {
	config, engine, images, colors, profile, search string
	secretsProvider                                 string
	width                                           int
	pdfLayout                                       bool
	maxAge                                          time.Duration
	center                                          bool
	waitLogin                                       time.Duration
}

// defaultWaitLogin is how long bobo watches a sign-in page for changes.
const defaultWaitLogin = 2 * time.Minute

// pick applies flag > env > config > default. An empty env var counts as
// unset, as before the config file existed.
func pick(flagSet bool, flagVal, envKey string, getenv func(string) string, cfg *string, def string) setting {
	switch {
	case flagSet:
		return setting{flagVal, "flag"}
	case envKey != "" && getenv(envKey) != "":
		return setting{getenv(envKey), "env " + envKey}
	case cfg != nil:
		return setting{*cfg, "config"}
	}
	return setting{def, "default"}
}

// loadSettings reads the config file and resolves every setting it can
// hold. Every error is a usage error (exit 2) that names the file and key.
// It also installs the search engine and keywords in package ui.
func loadSettings(set map[string]bool, fv flagValues, getenv func(string) string) (*settings, error) {
	path, explicit, err := config.Path(fv.config, set["config"], getenv)
	if err != nil {
		return nil, cliError{2, err}
	}
	f, warnings, err := config.Load(path, explicit)
	if err != nil {
		return nil, cliError{2, err}
	}
	rules, err := siterules.Compile(f.Site)
	if err != nil {
		return nil, cliError{2, fmt.Errorf("config %s: %w", path, err)}
	}
	g := f.General
	forgeHosts := map[string]forge.HostConfig{}
	for host, hc := range f.Forge {
		forgeHosts[host] = forge.HostConfig{Type: hc.Type, TokenEnv: hc.TokenEnv, TokenCommand: hc.TokenCommand}
	}
	s := &settings{path: path, warnings: warnings, siteSpecs: f.Site, siteRules: rules, Forge: forgeHosts}
	s.notionDataSource = pick(false, "", "BOBO_NOTION_DATA_SOURCE", getenv, f.Notion.DataSource, "")
	s.notionTitleProp = pick(false, "", "BOBO_NOTION_TITLE_PROP", getenv, f.Notion.TitleProp, "Name")
	s.notionURLProp = pick(false, "", "BOBO_NOTION_URL_PROP", getenv, f.Notion.URLProp, "URL")
	s.notionTokenCommand = f.Notion.TokenCommand
	s.terminalStatus = g.TerminalStatus == nil || *g.TerminalStatus
	s.home = pick(false, "", "", getenv, g.Home, "home:")
	if path != "" && !explicit {
		if _, err := os.Stat(path); err != nil {
			s.missing = true
		}
	}
	bad := func(key, format string, a ...any) error {
		return cliError{2, fmt.Errorf("config %s: %s: %s", path, key, fmt.Sprintf(format, a...))}
	}
	s.keys = f.Keys
	s.keymap, err = ui.ConfiguredKeymap(f.Keys.Leader, f.Keys.Modes)
	if err != nil {
		return nil, bad("keys", "%v", err)
	}
	s.diffPalette = pick(false, "", "", getenv, f.Diff.Palette, "red-green")
	if s.diffPalette.value != "red-green" && s.diffPalette.value != "blue-orange" {
		return nil, bad("diff.palette", "accepts red-green or blue-orange")
	}
	proseDefault := "true"
	if f.Diff.Prose != nil {
		proseDefault = strconv.FormatBool(*f.Diff.Prose)
	}
	s.diffProse = setting{proseDefault, "default"}
	if f.Diff.Prose != nil {
		s.diffProse.source = "config"
	}
	docs.SetDiffProse(s.diffProse.value == "true")

	s.engine = pick(set["engine"], fv.engine, "", getenv, g.Engine, engine.Default)
	if _, err := engines.Lookup(s.engine.value); err != nil {
		if s.engine.source == "config" {
			return nil, bad("general.engine", "%v", err)
		}
		return nil, cliError{2, fmt.Errorf("-engine: %w", err)}
	}
	s.images = pick(set["images"], fv.images, "BOBO_IMAGES", getenv, g.Images, "auto")
	if g.Images != nil {
		if _, ok := ui.ParseImageMode(*g.Images); !ok {
			return nil, bad("general.images", "accepts auto, on, or off")
		}
	}
	s.colors = pick(set["colors"], fv.colors, "BOBO_COLORS", getenv, g.Colors, "auto")
	if g.Colors != nil {
		if _, ok := colorProfile(*g.Colors, ""); !ok {
			return nil, bad("general.colors", "accepts auto, truecolor, 256, 16, or none")
		}
	}
	var cfgWidth *string
	if g.Width != nil {
		if *g.Width <= 0 {
			return nil, bad("general.width", "must be positive")
		}
		w := strconv.Itoa(*g.Width)
		cfgWidth = &w
	}
	s.width = pick(set["width"], strconv.Itoa(fv.width), "", getenv, cfgWidth, "80")
	var cfgCenter *string
	if g.Center != nil {
		value := strconv.FormatBool(*g.Center)
		cfgCenter = &value
	}
	s.center = pick(set["center"], strconv.FormatBool(fv.center), "BOBO_CENTER", getenv, cfgCenter, "false")
	center, err := strconv.ParseBool(s.center.value)
	if err != nil {
		return nil, cliError{2, fmt.Errorf("BOBO_CENTER: expected a boolean, got %q", s.center.value)}
	}
	s.center.value = strconv.FormatBool(center)
	s.profile = pick(set["profile"], fv.profile, "BOBO_PROFILE", getenv, g.Profile, "")
	s.exportDir = pick(false, "", "BOBO_EXPORT_DIR", getenv, g.ExportDir, "")
	s.obsidianVault = pick(false, "", "BOBO_OBSIDIAN_VAULT", getenv, f.Obsidian.Vault, "")
	s.obsidianFolder = pick(false, "", "BOBO_OBSIDIAN_FOLDER", getenv, f.Obsidian.Folder, "Clippings")
	s.obsidianTags = pick(false, "", "BOBO_OBSIDIAN_TAGS", getenv, f.Obsidian.Tags, "clippings")
	s.obsidianOpen = pick(false, "", "BOBO_OBSIDIAN_OPEN", getenv, f.Obsidian.Open, "none")
	switch s.obsidianOpen.value {
	case "none", "uri", "cli":
	default:
		return nil, bad("obsidian.open", "accepts none, uri, or cli")
	}
	s.obsidianInbox = pick(false, "", "BOBO_OBSIDIAN_INBOX", getenv, f.Obsidian.Inbox, export.DefaultObsidianInbox)
	s.emacs = pick(false, "", "BOBO_EMACSCLIENT", getenv, g.EmacsClient, "")
	if g.OrgProtocol != nil && *g.OrgProtocol != "roam-ref" && *g.OrgProtocol != "capture" {
		return nil, bad("general.org_protocol", "accepts roam-ref or capture")
	}
	s.orgProtocol = pick(false, "", "BOBO_ORG_PROTOCOL", getenv, g.OrgProtocol, "roam-ref")
	if s.orgProtocol.value != "roam-ref" && s.orgProtocol.value != "capture" {
		return nil, bad("general.org_protocol", "accepts roam-ref or capture")
	}
	s.orgProtocolTemplate = pick(false, "", "BOBO_ORG_PROTOCOL_TEMPLATE", getenv, g.OrgProtocolTemplate, "r")
	var cfgPDFLayout *string
	if g.PDFLayout != nil {
		v := strconv.FormatBool(*g.PDFLayout)
		cfgPDFLayout = &v
	}
	s.pdfLayout = pick(set["pdf-layout"], strconv.FormatBool(fv.pdfLayout), "BOBO_PDF_LAYOUT", getenv, cfgPDFLayout, "false")
	layout, err := strconv.ParseBool(s.pdfLayout.value)
	if err != nil {
		return nil, cliError{2, fmt.Errorf("-pdf-layout / BOBO_PDF_LAYOUT expects a boolean")}
	}
	s.pdfLayout.value = strconv.FormatBool(layout)
	s.opener = pick(false, "", "BOBO_OPENER", getenv, g.Opener, "")
	s.finder = pick(false, "", "", getenv, f.Open.Finder, "")
	s.openFinder, err = config.FinderArgs(s.finder.value)
	if err != nil {
		return nil, bad("open.finder", "%v", err)
	}
	s.subscribe = pick(false, "", "BOBO_SUBSCRIBE_CMD", getenv, g.Subscribe, "")
	s.cacheMaxAge = pick(set["max-age"], fv.maxAge.String(), "BOBO_MAX_AGE", getenv, f.Cache.MaxAge, "")
	s.feedRefresh = 30 * time.Minute
	if f.Feeds.Refresh != nil {
		d, e := time.ParseDuration(*f.Feeds.Refresh)
		if e != nil || d <= 0 {
			return nil, bad("feeds.refresh", "use a positive duration such as 30m")
		}
		s.feedRefresh = d
	}
	if c := f.Cache.MaxAge; c != nil {
		if d, err := time.ParseDuration(*c); err != nil || d < 0 {
			return nil, bad("cache.max_age", "use a nonnegative duration such as 30m")
		}
	}
	s.cacheMaxSize = pick(false, "", "BOBO_CACHE_MAX_SIZE", getenv, f.Cache.MaxSize, defaultCacheSize)
	if c := f.Cache.MaxSize; c != nil {
		if _, err := parseCacheSize(*c); err != nil {
			return nil, bad("cache.max_size", "use a positive size such as 200MB")
		}
	}
	// The shell expands ~ in flags and env vars; do the same for the file.
	s.inbox = pick(false, "", "BOBO_INBOX", getenv, g.Inbox, "")
	for _, st := range []*setting{&s.profile, &s.exportDir, &s.inbox, &s.home, &s.obsidianVault} {
		if st.source == "config" && strings.HasPrefix(st.value, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, cliError{2, fmt.Errorf("config %s: %w", path, err)}
			}
			st.value = filepath.Join(home, st.value[2:])
		}
	}
	if s.inbox.source == "default" {
		s.inbox.value = filepath.Join(s.exportDir.value, "inbox.org")
	}
	s.inboxViaEmacs = setting{"false", "default"}
	if g.InboxViaEmacs != nil {
		s.inboxViaEmacs = setting{strconv.FormatBool(*g.InboxViaEmacs), "config"}
	}
	s.waitLogin = pick(set["wait-login"], fv.waitLogin.String(), "BOBO_WAIT_LOGIN", getenv, g.WaitLogin, defaultWaitLogin.String())
	if c := g.WaitLogin; c != nil {
		if d, err := time.ParseDuration(*c); err != nil || d <= 0 {
			return nil, bad("general.wait_login", "use a positive duration such as 2m")
		}
	}
	if d, err := time.ParseDuration(s.waitLogin.value); err != nil || d <= 0 {
		return nil, cliError{2, fmt.Errorf("-wait-login / BOBO_WAIT_LOGIN: use a positive duration such as 2m")}
	}
	for i, p := range f.SSO.LocalAccess {
		if err := engine.ValidOriginPattern(p); err != nil {
			return nil, bad(fmt.Sprintf("sso.local_access[%d]", i), "%q: %v", p, err)
		}
	}
	s.localAccess = f.SSO.LocalAccess
	s.secretsProvider = pick(set["secrets-provider"], fv.secretsProvider, "BOBO_SECRETS_PROVIDER", getenv, f.Secrets.Provider, secrets.ProviderAuto)
	if !secrets.ValidProvider(s.secretsProvider.value) {
		const choices = "accepts 1password, keepassxc, keepassxc-cli, bitwarden, pass, gopass, or auto"
		if s.secretsProvider.source == "config" {
			return nil, bad("secrets.provider", choices)
		}
		return nil, cliError{2, fmt.Errorf("-secrets-provider / BOBO_SECRETS_PROVIDER: %s", choices)}
	}
	s.search = pick(set["search"], fv.search, "BOBO_SEARCH", getenv, f.Search.Default, ui.SearchURL)

	// An explicit -search is validated even when empty. An empty
	// $BOBO_SEARCH falls through to the config file or the default.
	if err := ui.SetSearchEngine(s.search.value); err != nil {
		if s.search.source == "config" {
			return nil, bad("search.default", "%v", err)
		}
		return nil, cliError{2, fmt.Errorf("-search / BOBO_SEARCH: %w", err)}
	}
	for _, name := range slices.Sorted(maps.Keys(f.Search.Keywords)) {
		if err := ui.ValidateKeyword(name, f.Search.Keywords[name]); err != nil {
			return nil, bad("search.keywords."+name, "%v", err)
		}
	}
	if err := ui.SetKeywords(f.Search.Keywords); err != nil {
		return nil, bad("search.keywords", "%v", err)
	}
	s.commands = map[int]ui.Command{}
	for _, k := range slices.Sorted(maps.Keys(f.Commands)) {
		c := f.Commands[k]
		uc := ui.Command{Name: c.Name, Run: c.Run, Input: c.Input, Interactive: c.Interactive}
		if err := ui.ValidateCommand(k, uc); err != nil {
			return nil, bad("commands."+k, "%v", err)
		}
		if uc.Input == "" {
			uc.Input = ui.InputText
		}
		s.commands[int(k[0]-'0')] = uc
	}
	s.lsp = map[string]lsp.Server{}
	for _, name := range slices.Sorted(maps.Keys(f.LSP)) {
		c := f.LSP[name]
		lang := docs.LangKey(name) // [lsp.ruby] and [lsp.rb] are one language
		if _, dup := s.lsp[lang]; dup {
			return nil, bad("lsp."+name, "names the same language as another [lsp] entry")
		}
		srv := lsp.Defaults[lang]
		srv.Command = c.Command
		if len(c.Markers) > 0 {
			srv.Markers = c.Markers
		}
		if c.LanguageID != "" {
			srv.LanguageID = c.LanguageID
		}
		if srv.LanguageID == "" {
			srv.LanguageID = docs.LangName(lang)
		}
		if len(c.Command) > 0 && strings.TrimSpace(c.Command[0]) == "" {
			return nil, bad("lsp."+name+".command", "the first word names the server program")
		}
		s.lsp[lang] = srv
	}
	s.keywords = ui.Keywords()
	s.keywordSource = map[string]string{}
	for name := range s.keywords {
		s.keywordSource[name] = "default"
		if hasKeyFold(f.Search.Keywords, name) {
			s.keywordSource[name] = "config"
		}
	}
	return s, nil
}

func hasKeyFold(m map[string]string, name string) bool {
	for k := range m {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// printConfig writes the effective configuration as TOML, with each
// value's source in a trailing comment.
func printConfig(w io.Writer, s *settings) error {
	var b strings.Builder
	if s.path == "" {
		b.WriteString("# config file: none\n")
	} else if s.missing {
		fmt.Fprintf(&b, "# config file: %s (not found)\n", s.path)
	} else {
		fmt.Fprintf(&b, "# config file: %s\n", s.path)
	}
	line := func(key, value, source string) {
		fmt.Fprintf(&b, "%s = %s  # %s\n", key, value, source)
	}
	str := func(key string, st setting) { line(key, strconv.Quote(st.value), st.source) }
	b.WriteString("\n[general]\n")
	str("home", s.home)
	str("engine", s.engine)
	str("images", s.images)
	str("colors", s.colors)
	line("width", s.width.value, s.width.source)
	line("center", s.center.value, s.center.source)
	str("profile", s.profile)
	str("export_dir", s.exportDir)
	str("emacsclient", s.emacs)
	line("pdf_layout", s.pdfLayout.value, s.pdfLayout.source)
	str("opener", s.opener)
	str("subscribe", s.subscribe)
	str("inbox", s.inbox)
	line("inbox_via_emacs", s.inboxViaEmacs.value, s.inboxViaEmacs.source)
	str("wait_login", s.waitLogin)
	b.WriteString("\n[open]\n")
	str("finder", s.finder)
	b.WriteString("\n[obsidian]\n")
	str("vault", s.obsidianVault)
	str("folder", s.obsidianFolder)
	str("tags", s.obsidianTags)
	str("open", s.obsidianOpen)
	str("inbox", s.obsidianInbox)
	b.WriteString("\n[notion]\n")
	str("data_source", s.notionDataSource)
	str("title_prop", s.notionTitleProp)
	str("url_prop", s.notionURLProp)
	if len(s.notionTokenCommand) > 0 {
		quoted := make([]string, len(s.notionTokenCommand))
		for i, arg := range s.notionTokenCommand {
			quoted[i] = strconv.Quote(arg)
		}
		line("token_command", "["+strings.Join(quoted, ", ")+"]", "config")
	}
	b.WriteString("\n[diff]\n")
	str("palette", s.diffPalette)
	line("prose", s.diffProse.value, s.diffProse.source)
	b.WriteString("\n[secrets]\n")
	str("provider", s.secretsProvider)
	b.WriteString("\n[cache]\n")
	if s.cacheMaxAge.value == "" {
		b.WriteString(`# max_age = "1h"  # default; "0s" with -dump` + "\n")
	} else {
		str("max_age", s.cacheMaxAge)
	}
	str("max_size", s.cacheMaxSize)
	if len(s.localAccess) > 0 {
		b.WriteString("\n[sso]\n")
		quoted := make([]string, len(s.localAccess))
		for i, p := range s.localAccess {
			quoted[i] = strconv.Quote(p)
		}
		line("local_access", "["+strings.Join(quoted, ", ")+"]", "config")
	}
	b.WriteString("\n[search]\n")
	str("default", s.search)
	b.WriteString("\n[search.keywords]\n")
	for _, name := range slices.Sorted(maps.Keys(s.keywords)) {
		str(name, setting{s.keywords[name], s.keywordSource[name]})
	}
	b.WriteString("\n[keys]\n")
	str("leader", pick(false, "", "", nil, s.keys.Leader, keymap.DefaultLeader))
	for _, mode := range slices.Sorted(maps.Keys(s.keys.Modes)) {
		fmt.Fprintf(&b, "\n[keys.%s]\n", mode)
		for _, key := range slices.Sorted(maps.Keys(s.keys.Modes[mode])) {
			str(strconv.Quote(key), setting{s.keys.Modes[mode][key], "config"})
		}
	}
	if len(s.commands) > 0 {
		b.WriteString("\n[commands]\n")
		for _, d := range slices.Sorted(maps.Keys(s.commands)) {
			c := s.commands[d]
			line(strconv.Quote(strconv.Itoa(d)), fmt.Sprintf("{ name = %s, run = %s, input = %s, interactive = %t }",
				strconv.Quote(c.Name), strconv.Quote(c.Run), strconv.Quote(c.Input), c.Interactive), "config")
		}
	}
	for _, lang := range slices.Sorted(maps.Keys(s.lsp)) {
		srv := s.lsp[lang]
		quoted := make([]string, len(srv.Command))
		for i, w := range srv.Command {
			quoted[i] = strconv.Quote(w)
		}
		fmt.Fprintf(&b, "\n[lsp.%s]\n", lang)
		line("command", "["+strings.Join(quoted, ", ")+"]", "config")
	}
	for _, host := range slices.Sorted(maps.Keys(s.Forge)) {
		hc := s.Forge[host]
		fmt.Fprintf(&b, "\n[forge.%s]\n", strconv.Quote(host))
		line("type", strconv.Quote(hc.Type), "config")
		line("token_env", strconv.Quote(hc.TokenEnv), "config")
		quoted := make([]string, len(hc.TokenCommand))
		for i, arg := range hc.TokenCommand {
			quoted[i] = strconv.Quote(arg)
		}
		line("token_command", "["+strings.Join(quoted, ", ")+"]", "config")
	}
	if len(s.siteSpecs) > 0 {
		b.WriteString("\n# Per-site rules from config, in matching order.\n")
		if err := toml.NewEncoder(&b).Encode(struct {
			Site []siterules.Spec `toml:"site"`
		}{s.siteSpecs}); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
