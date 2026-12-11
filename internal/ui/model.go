// Package ui is the Bubble Tea interface for bobo.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"git.turetzky.org/ari/bobo/internal/archive"
	"git.turetzky.org/ari/bobo/internal/botcheck"
	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/export"
	"git.turetzky.org/ari/bobo/internal/feeds"
	"git.turetzky.org/ari/bobo/internal/forge"
	"git.turetzky.org/ari/bobo/internal/history"
	"git.turetzky.org/ari/bobo/internal/images"
	"git.turetzky.org/ari/bobo/internal/kitty"
	"git.turetzky.org/ari/bobo/internal/lsp"
	"git.turetzky.org/ari/bobo/internal/pagecache"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/render"
	resumestore "git.turetzky.org/ari/bobo/internal/resume"
	"git.turetzky.org/ari/bobo/internal/secrets"
	"git.turetzky.org/ari/bobo/internal/siterules"
	"git.turetzky.org/ari/bobo/internal/termstatus"
	"git.turetzky.org/ari/bobo/internal/tour"
)

// Loader fetches a page with scripts executed. *browser.Browser satisfies
// it once wrapped by BrowserLoader; tests use a fake.
type Loader interface {
	Load(ctx context.Context, url string) (*browser.Page, error)
}

type TabLoader interface {
	NewTab(uint64) (Loader, error)
	Close()
}

// BrowserLoader adapts *browser.Browser to Loader with fixed timings.
type BrowserLoader struct {
	B       *browser.Browser
	Timeout time.Duration
	Settle  time.Duration
}

// Load opens url with the loader's timeout and settle time.
func (l BrowserLoader) Load(ctx context.Context, url string) (*browser.Page, error) {
	return l.B.Load(ctx, url, l.Timeout, l.Settle)
}

func (l BrowserLoader) NewTab(tabID uint64) (Loader, error) {
	b, err := l.B.NewTab(tabID)
	if err != nil {
		return nil, err
	}
	return BrowserLoader{B: b, Timeout: l.Timeout, Settle: l.Settle}, nil
}

func (l BrowserLoader) Close() { l.B.Close() }

// Config holds startup options.
type Config struct {
	Forge         forge.Config
	ForgeClient   forge.Client                 // test seam; nil uses configured host discovery
	LookPath      func(string) (string, error) // test seam for review handoff
	ReviewCommand func([]string) tea.Cmd       // test seam for interactive gh review
	Loader        Loader
	LSP           *lsp.Manager // language servers for gd in source files; nil turns gd off
	StartURL      string
	Home          string
	Version       string
	BookmarkPath  string
	StdinReader   io.ReadCloser // redirected stdin document, read asynchronously
	StdinDir      string        // temporary directory owned by the CLI
	Mode          reader.Mode
	MaxWidth      int // startup reading width
	Center        bool
	DiffPalette   string
	SiteRules     siterules.Rules
	SiteOverrides siterules.Overrides
	Documents     docs.Options
	// StartLoader, when set, creates the Loader in the background on the
	// first load so the UI appears before Chromium has started.
	StartLoader func() (Loader, error)
	// VisibleLogin releases the current loader and waits for Chrome to close.
	VisibleLogin      func(string) error
	VisibleLoginError error
	// Vault enables saved logins when non-nil.
	Vault secrets.Vault
	// LoginTimeout and LoginSettle bound the wait for the page after a
	// login is submitted. Zero means 30s and the loader's settle time.
	LoginTimeout, LoginSettle time.Duration
	// Images selects inline image display (Kitty Unicode placeholders).
	Images ImageMode
	// ImageFetcher downloads images; nil uses a default client.
	ImageFetcher *images.Fetcher
	// Auth delivers HTTP authentication challenges from the browser. When
	// nil, challenges are not prompted for.
	Auth  *AuthBroker
	Cache pagecache.Policy
	// TmuxClipboard returns tmux's set-clipboard option, queried once per
	// session when copying under tmux. Nil runs tmux show -gv set-clipboard.
	TmuxClipboard func() (string, error)
	// RunClient runs the emacsclient argv for C. Nil runs it directly.
	RunClient      Runner
	YankMarkers    bool // retain numbered link markers in visual yanks
	TerminalStatus bool
	ResumeArgs     []string
	Private        bool
	ResumeID       string
	ResumeTabs     []string
	ResumeDir      string
	ResumeNotice   string
	// History records visits and reading positions across runs and feeds
	// open-prompt completion. Nil (private mode) disables both.
	History *history.Store
	// Archive looks up a Wayback snapshot for the A key.
	Archive func(context.Context, string, string) (string, string, error)
	// ExportDir and EmacsClient override $BOBO_EXPORT_DIR and
	// $BOBO_EMACSCLIENT when non-empty. main resolves env and config.
	ExportDir, EmacsClient           string
	OrgProtocol, OrgProtocolTemplate string
	// Inbox is the file for visual-mode a; empty means $BOBO_INBOX, else
	// inbox.org in the export directory. InboxViaEmacs appends through
	// emacsclient --eval when an emacsclient command is set.
	Inbox         string
	InboxViaEmacs bool
	// Tour is the read-later queue for t and the . key. Nil disables both.
	Tour        *tour.Store
	FeedPath    string
	FeedRefresh time.Duration
	// StartTour opens the head of the tour on start (-tour).
	StartTour bool
	// Commands are the [commands] entries, keyed 1 to 9.
	Commands map[int]Command
	// Opener is the x command; empty falls back to $BOBO_OPENER.
	Opener string
	// StartOpener starts the opener argv. Nil uses StartDetached.
	StartOpener func(argv []string) error
	// Subscribe is the s command in the info overlay, run with sh -c and
	// the feed URL as $1; empty falls back to $BOBO_SUBSCRIBE_CMD.
	Subscribe string
	// Events delivers popup, app link and local access events from the
	// browser. Nil ignores them.
	Events *EventBroker
	// WaitLogin is how long bobo watches a page after a form action for
	// navigations and text changes it makes by itself. Zero means 2m.
	WaitLogin time.Duration
}

type inputKind int

const (
	inputNone inputKind = iota
	inputOpen
	inputFind
	inputFollow
	inputDiffFiles
	inputAuthUser    // HTTP auth username prompt
	inputAuthPass    // HTTP auth password prompt (masked)
	inputVaultPass   // password manager master password (masked)
	inputAuthConfirm // confirm sending a password over plain http
	inputTour        // t: link numbers to queue
	inputPipe        // | shell command
	inputSaveSource  // S: path for the captured DOM
	inputConfirm     // y/n question about an app link or local access
)

const maxHistory = 50
const maxBrowserTargets = 8

type entry struct {
	url           string
	page          *browser.Page
	parsed        *reader.Parsed
	res           *reader.Result
	y             int
	mode          reader.Mode
	snapshot      archivedPage
	requested     string // original target before redirects and site rules
	rule          siterules.Rule
	source        bool // \ shows the captured DOM instead of the rendered view
	served        bool // U shows the server response body
	servedView    bool
	servedMissing bool
	servedText    string
	servedLinks   []render.Link
	fragment      string // URL fragment to show: an element id, or L42 / L42-L50 in source
	feedSource    *feeds.Feed
	feedParsed    *reader.Parsed
}

// tabState keeps the page-specific state while Model's long-standing fields
// continue to describe the selected tab.
type tabState struct {
	id                              uint64
	used                            uint64
	rootTarget                      bool
	pendingURL                      string
	loader                          Loader
	cur                             *entry
	back, fwd                       []*entry
	mode                            reader.Mode
	y, selected, matchLine          int
	findTerm                        string
	loading                         bool
	loadingTo                       string
	seq                             int
	cancel                          context.CancelFunc
	watch                           *loginWatch
	watchSeq                        int
	changed                         bool
	bracketKey                      string
	bracketUntil                    time.Time
	bracketY                        int
	followedPage                    string
	pdfToggle                       *pdfToggle
	diffExpanded                    map[int]bool
	diffUnified, diffHideWhitespace bool
	status                          string
	statusErr                       bool
	statusVersion                   uint64
	failedArchiveTarget             string
	liveReloadSeq                   int
	showHelp, showInfo              bool
	overlayY, reflowOff             int
	infoLines                       []string
	infoPrefix                      string
	fromCache                       bool
	input                           textinput.Model
	inputKind                       inputKind
	followCursor                    int
	form                            *formEditor
	pick                            *picker
	pickOrigin                      string
	visual                          visualSelection
	refsPage                        *render.Doc
	feedItems                       []feeds.Entry
	feedPage, feedConfirm           bool
	feedUnread                      int
	pendingSource                   string
	prompts                         []pendingPrompt
	prompt                          *pendingPrompt
	authReq                         *AuthRequest
	authQueue                       []*AuthRequest
	authUser, authPass, authNote    string
	statusReport                    bool
	signingIn                       bool
	completion                      completion
	pendingSeq                      []string
	cmdRun                          *runningCmd
}

type loadedMsg struct {
	tabID         uint64
	seq           int
	entry         *entry
	err           error
	reload        bool
	loader        Loader
	target        string // requested live URL for a navigation that failed
	archiveLookup bool
	fill          bool   // a form value changed in place; nothing was submitted
	action        bool   // the result of a form action: watch the page next
	clientRoute   bool   // a control changed the live URL without bobo loading a URL
	fragment      string // fragment of the requested URL
}

type stdinReadMsg struct {
	body []byte
	err  error
}

// Model is the root Bubble Tea model.
type Model struct {
	cfg           Config
	loader        Loader
	rootLoader    Loader
	tabs          []tabState
	activeTab     int
	nextTabID     uint64
	tabClock      uint64
	closedTabs    []tabState
	resumeTabs    []string
	resumeStarted bool

	width, height      int
	profile            colorprofile.Profile
	readingWidth       int
	centered           bool
	diffExpanded       map[int]bool
	diffUnified        bool
	diffHideWhitespace bool
	vp                 viewport.Model
	input              textinput.Model
	inputKind          inputKind
	followCursor       int

	cur       *entry
	back, fwd []*entry
	mode      reader.Mode

	bracketKey   string
	bracketUntil time.Time
	bracketY     int
	followedPage string // pagination target of the current load
	// pdfToggle carries the reading position across an r layout switch.
	pdfToggle *pdfToggle

	selected  int // selected link number, 0 for none
	findTerm  string
	matchLine int

	status              string
	statusErr           bool
	statusVersion       uint64
	loading             bool
	statusReport        bool
	signingIn           bool
	loadingTo           string
	stdinReader         io.ReadCloser
	stdinDir            string
	stdinPending        bool
	failedArchiveTarget string
	seq                 int
	liveReloadSeq       int
	cancel              context.CancelFunc
	showHelp            bool
	showInfo            bool     // i: page info overlay
	overlayY            int      // page offset to restore when ? or i closes
	reflowOff           int      // text offset kept across width changes
	infoLines           []string // overlay content, built when it opens
	infoPrefix          string   // "y" or "s" pressed in the overlay; a digit picks a feed
	fromCache           bool     // the page came from back/forward, not a load

	form       *formEditor
	pick       *picker           // open login picker, if any
	pickOrigin string            // origin the picker is for
	lastItem   map[string]string // origin -> login item last used there

	img *imageState // nil when images are off

	authReq   *AuthRequest   // challenge being answered
	authQueue []*AuthRequest // challenges waiting behind it
	authUser  string         // username typed so far (password prompt)
	authPass  string         // password held while awaiting http confirmation
	authNote  string         // blocked-challenge note to show once a load settles

	visual   visualSelection
	refsPage *render.Doc // temporary grouped LSP references listing
	clip     *clipCheck  // tmux clipboard check, made on the first copy under tmux

	compl completion // open-prompt history completion

	tourLen     int // queued tour items, as of the last read
	feedItems   []feeds.Entry
	feedPage    bool
	feedConfirm bool
	feedUnread  int

	pendingSeq []string    // pending key sequence, stored per tab
	cmdRun     *runningCmd // non-interactive command in flight
	cmdSeq     int

	pendingSource string // DOM source S will save, held while its prompt is open

	watch    *loginWatch     // watching a sign-in page; nil when not
	watchSeq int             // identifies the current watch
	prompts  []pendingPrompt // app link and local access questions waiting
	prompt   *pendingPrompt  // the question being asked
}

var (
	styleBar     = lipgloss.NewStyle().Reverse(true)
	styleErr     = lipgloss.NewStyle().Foreground(lipgloss.Color("#e5786d"))
	styleDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("#857b6f"))
	styleSel     = lipgloss.NewStyle().Reverse(true).Bold(true)
	styleMatch   = lipgloss.NewStyle().Background(lipgloss.Color("#cae682")).Foreground(lipgloss.Color("#242424")).Bold(true).Underline(true) // bold+underline keep matches visible with -colors none
	marginLeft   = 1
	defaultWidth = 80
)

// New creates the model.
func New(cfg Config) Model {
	if cfg.MaxWidth <= 0 {
		cfg.MaxWidth = defaultWidth
	}
	if cfg.Cache.Offline {
		// Offline mode makes no network requests: no images, no Wayback.
		cfg.Images = ImagesOff
		cfg.Archive = nil
	}
	ti := textinput.New()
	ti.Prompt = ""
	m := Model{
		cfg:          cfg,
		readingWidth: cfg.MaxWidth,
		centered:     cfg.Center,
		loader:       cfg.Loader,
		rootLoader:   cfg.Loader,
		vp:           viewport.New(),
		input:        ti,
		mode:         cfg.Mode,
		matchLine:    -1,
		lastItem:     map[string]string{},
		img:          newImageState(cfg.Images, cfg.ImageFetcher),
		tourLen:      cfg.Tour.Len(),
		resumeTabs:   append([]string(nil), cfg.ResumeTabs...),
	}
	m.nextTabID = 1
	_, rootTarget := cfg.Loader.(TabLoader)
	m.tabs = []tabState{{id: 1, mode: cfg.Mode, loader: cfg.Loader, rootTarget: rootTarget, input: ti}}
	m.img.setTabID(1)
	if len(cfg.ResumeTabs) > 0 {
		m.cfg.StartURL = cfg.ResumeTabs[0]
		m.tabs[0].pendingURL = cfg.ResumeTabs[0]
		for i, url := range cfg.ResumeTabs[1:] {
			id := uint64(i + 2)
			input := textinput.New()
			input.Prompt = ""
			m.tabs = append(m.tabs, tabState{id: id, mode: cfg.Mode, input: input, pendingURL: url})
			m.nextTabID = id
		}
	}
	if f, ok := cfg.StdinReader.(*os.File); ok && f == nil {
		cfg.StdinReader = nil // a typed nil is not a document
	}
	if cfg.StdinReader != nil && cfg.StartURL == "" {
		m.stdinReader, m.stdinDir, m.stdinPending = cfg.StdinReader, cfg.StdinDir, true
		m.loading, m.loadingTo = true, "reading from stdin"
	}
	if cfg.ResumeNotice != "" {
		m.setStatus(cfg.ResumeNotice, true)
	}
	m.vp.MouseWheelEnabled = true
	return m
}

// Init starts the first load, if any.
func (m Model) Init() tea.Cmd {
	probe := m.img.probe()
	if m.cfg.Auth != nil {
		probe = tea.Batch(probe, m.cfg.Auth.wait())
	}
	if m.cfg.Events != nil {
		probe = tea.Batch(probe, m.cfg.Events.wait())
	}
	if m.cfg.TerminalStatus && m.cfg.Private {
		if clear := termstatus.Clear(os.Getpid(), time.Now(), termstatus.DefaultToken()); clear != "" {
			probe = tea.Batch(tea.Raw(clear), probe)
		}
	}
	if m.cfg.StartTour {
		return tea.Batch(probe, func() tea.Msg { return tourStartMsg{} })
	}
	if m.stdinPending {
		return tea.Batch(probe, m.readStdin())
	}
	if m.cfg.StartURL == "" {
		return probe
	}
	return tea.Batch(probe, func() tea.Msg { return startMsg{} })
}

func (m Model) readStdin() tea.Cmd {
	return func() tea.Msg {
		defer m.stdinReader.Close()
		body, err := io.ReadAll(io.LimitReader(m.stdinReader, docs.MaxSize(docs.Diff)+1))
		if err == nil && int64(len(body)) > docs.MaxSize(docs.Diff) {
			err = fmt.Errorf("stdin over %d MiB", docs.MaxSize(docs.Diff)>>20)
		}
		return stdinReadMsg{body: body, err: err}
	}
}

type startMsg struct{}
type feedsOpenMsg struct {
	tabID  uint64
	filter string
}
type resumeStartMsg struct {
	tabID uint64
	url   string
}
type exportedMsg struct {
	tabID uint64
	path  string
	err   error
}

// capturedMsg reports a C run. The file at path was saved; err is the
// emacsclient failure, if any.
type capturedMsg struct {
	tabID uint64
	path  string
	err   error
}
type orgProtocolMsg struct {
	tabID    uint64
	err      error
	protocol string
}

func (m *Model) layout() {
	h := m.height - 2 // title bar + status line
	if len(m.tabs) > 1 {
		h-- // tab strip
	}
	if h < 1 {
		h = 1
	}
	m.vp.SetWidth(m.width)
	m.vp.SetHeight(h)
}

func (m *Model) saveTab() {
	if len(m.tabs) == 0 || m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return
	}
	t := &m.tabs[m.activeTab]
	t.cur, t.back, t.fwd, t.mode = m.cur, m.back, m.fwd, m.mode
	t.y, t.selected, t.matchLine, t.findTerm = m.vp.YOffset(), m.selected, m.matchLine, m.findTerm
	t.loading, t.loadingTo, t.seq, t.cancel = m.loading, m.loadingTo, m.seq, m.cancel
	t.watch, t.watchSeq = m.watch, m.watchSeq
	t.bracketKey, t.bracketUntil, t.bracketY = m.bracketKey, m.bracketUntil, m.bracketY
	t.followedPage, t.pdfToggle = m.followedPage, m.pdfToggle
	t.diffExpanded, t.diffUnified, t.diffHideWhitespace = m.diffExpanded, m.diffUnified, m.diffHideWhitespace
	t.status, t.statusErr, t.statusVersion = m.status, m.statusErr, m.statusVersion
	t.failedArchiveTarget, t.liveReloadSeq = m.failedArchiveTarget, m.liveReloadSeq
	t.showHelp, t.showInfo, t.overlayY, t.reflowOff = m.showHelp, m.showInfo, m.overlayY, m.reflowOff
	t.infoLines, t.infoPrefix, t.fromCache = m.infoLines, m.infoPrefix, m.fromCache
	t.input, t.inputKind, t.followCursor = m.input, m.inputKind, m.followCursor
	t.form, t.pick, t.pickOrigin = m.form, m.pick, m.pickOrigin
	t.visual, t.refsPage = m.visual, m.refsPage
	t.feedItems, t.feedPage, t.feedConfirm, t.feedUnread = m.feedItems, m.feedPage, m.feedConfirm, m.feedUnread
	t.pendingSource, t.prompts, t.prompt = m.pendingSource, m.prompts, m.prompt
	t.authReq, t.authQueue, t.authUser, t.authPass, t.authNote = m.authReq, m.authQueue, m.authUser, m.authPass, m.authNote
	t.statusReport, t.signingIn, t.completion = m.statusReport, m.signingIn, m.compl
	t.pendingSeq = append([]string(nil), m.pendingSeq...)
	t.cmdRun = m.cmdRun
}

func (m *Model) restoreTab(i int) {
	if i < 0 || i >= len(m.tabs) || i == m.activeTab {
		return
	}
	m.saveTab()
	m.activeTab = i
	m.img.setTabID(m.tabs[i].id)
	m.layout()
	t := m.tabs[i]
	m.cur, m.back, m.fwd, m.mode = t.cur, t.back, t.fwd, t.mode
	m.loader = t.loader
	if m.loader == nil {
		m.loader = m.rootLoader
	}
	m.selected, m.matchLine, m.findTerm = t.selected, t.matchLine, t.findTerm
	m.loading, m.loadingTo, m.seq, m.cancel = t.loading, t.loadingTo, t.seq, t.cancel
	m.watch, m.watchSeq = t.watch, t.watchSeq
	m.bracketKey, m.bracketUntil, m.bracketY = t.bracketKey, t.bracketUntil, t.bracketY
	m.followedPage, m.pdfToggle = t.followedPage, t.pdfToggle
	m.diffExpanded, m.diffUnified, m.diffHideWhitespace = t.diffExpanded, t.diffUnified, t.diffHideWhitespace
	m.status, m.statusErr, m.statusVersion = t.status, t.statusErr, t.statusVersion
	m.failedArchiveTarget, m.liveReloadSeq = t.failedArchiveTarget, t.liveReloadSeq
	m.showHelp, m.showInfo, m.overlayY, m.reflowOff = t.showHelp, t.showInfo, t.overlayY, t.reflowOff
	m.infoLines, m.infoPrefix, m.fromCache = t.infoLines, t.infoPrefix, t.fromCache
	m.input, m.inputKind, m.followCursor = t.input, t.inputKind, t.followCursor
	m.form, m.pick, m.pickOrigin = t.form, t.pick, t.pickOrigin
	m.visual, m.refsPage = t.visual, t.refsPage
	m.feedItems, m.feedPage, m.feedConfirm, m.feedUnread = t.feedItems, t.feedPage, t.feedConfirm, t.feedUnread
	m.pendingSource, m.prompts, m.prompt = t.pendingSource, t.prompts, t.prompt
	m.authReq, m.authQueue, m.authUser, m.authPass, m.authNote = t.authReq, t.authQueue, t.authUser, t.authPass, t.authNote
	m.statusReport, m.signingIn, m.compl = t.statusReport, t.signingIn, t.completion
	m.pendingSeq = append([]string(nil), t.pendingSeq...)
	m.cmdRun = t.cmdRun
	m.rerender()
	m.vp.SetYOffset(t.y)
}

func (m *Model) switchTab(i int) tea.Cmd {
	if i < 0 || i >= len(m.tabs) || i == m.activeTab {
		return nil
	}
	reload := m.tabs[i].loader == nil && m.tabs[i].cur != nil && m.rootLoader != nil
	m.tabs[i].changed = false
	m.restoreTab(i)
	if reload && m.cur != nil {
		return m.navigate(m.cur.url, true, false)
	}
	return nil
}

func (m *Model) newTab(url string) tea.Cmd {
	m.saveTab()
	m.nextTabID++
	newInput := textinput.New()
	newInput.Prompt = ""
	m.tabs = append(m.tabs, tabState{id: m.nextTabID, mode: m.cfg.Mode, input: newInput})
	m.tabClock++
	m.tabs[len(m.tabs)-1].used = m.tabClock
	m.restoreTab(len(m.tabs) - 1)
	m.seq++
	if url != "" {
		return m.load(url, false)
	}
	return m.startInput(inputOpen, "open: ", "")
}

func (m *Model) newBackgroundTab(url string) tea.Cmd {
	if url == "" {
		return nil
	}
	active := m.activeTab
	m.saveTab()
	m.nextTabID++
	input := textinput.New()
	input.Prompt = ""
	m.tabs = append(m.tabs, tabState{id: m.nextTabID, mode: m.cfg.Mode, input: input})
	index := len(m.tabs) - 1
	m.tabClock++
	m.tabs[index].used = m.tabClock
	m.restoreTab(index)
	cmd := m.load(url, false)
	m.saveTab()
	m.restoreTab(active)
	m.setStatus(fmt.Sprintf("opened in tab %d", index+1), false)
	return cmd
}

func (m *Model) ensureTabLoader(index int) error {
	if index < 0 || index >= len(m.tabs) {
		return errors.New("invalid tab")
	}
	if m.tabs[index].loader != nil {
		m.loader = m.tabs[index].loader
		return nil
	}
	factory, ok := m.rootLoader.(TabLoader)
	if !ok {
		return nil
	}
	if m.targetCount() >= maxBrowserTargets && !m.evictLRU(m.tabs[index].id) {
		return fmt.Errorf("all %d browser targets are in use", maxBrowserTargets)
	}
	loader, err := factory.NewTab(m.tabs[index].id)
	if err != nil {
		return err
	}
	m.tabs[index].loader = loader
	m.loader = loader
	return nil
}

func (m *Model) targetCount() int {
	n := 0
	rootInTabs := false
	for i := range m.tabs {
		if m.tabs[i].loader != nil {
			n++
		}
		if m.tabs[i].rootTarget {
			rootInTabs = true
		}
	}
	if !rootInTabs {
		for i := range m.closedTabs {
			if m.closedTabs[i].rootTarget {
				n++
				break
			}
		}
	}
	return n
}

func (m *Model) evictLRU(except uint64) bool {
	victim, age := -1, ^uint64(0)
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.id == except || t.rootTarget || t.loader == nil {
			continue
		}
		if t.used < age {
			victim, age = i, t.used
		}
	}
	if victim < 0 {
		return false
	}
	t := &m.tabs[victim]
	if t.watch != nil {
		t.watch.cancel()
		t.watch = nil
	}
	if closeable, ok := t.loader.(TabLoader); ok {
		closeable.Close()
	}
	t.loader = nil
	return true
}

func (m *Model) closeTab() tea.Cmd {
	if len(m.tabs) == 1 {
		if m.status == "close the last tab? press d again" {
			m.stopStdin()
			if m.cancel != nil {
				m.cancel()
			}
			if m.cmdRun != nil {
				m.cmdRun.cancel()
			}
			m.savePosition()
			m.img.deleteAll()
			if !m.cfg.Private && m.cfg.ResumeDir != "" && m.cfg.ResumeID != "" {
				_ = resumestore.New(m.cfg.ResumeDir).Delete(m.cfg.ResumeID)
			}
			return tea.Quit
		}
		m.setStatus("close the last tab? press d again", true)
		return nil
	}
	m.stopWatch()
	if m.cancel != nil {
		m.cancel()
	}
	closed := m.tabs[m.activeTab]
	if closed.watch != nil {
		closed.watch.cancel()
		closed.watch = nil
	}
	if !closed.rootTarget {
		if closeable, ok := closed.loader.(TabLoader); ok {
			closeable.Close()
		}
		closed.loader = nil
	}
	m.closedTabs = append(m.closedTabs, closed)
	m.tabs = append(m.tabs[:m.activeTab], m.tabs[m.activeTab+1:]...)
	if m.activeTab >= len(m.tabs) {
		m.activeTab = len(m.tabs) - 1
	}
	i := m.activeTab
	m.activeTab = -1
	m.restoreTab(i)
	m.saveResume(0, nil)
	if m.tabs[i].loader == nil && m.cur != nil && m.rootLoader != nil {
		return m.navigate(m.cur.url, true, false)
	}
	return nil
}

// load starts an asynchronous navigation to url.
func (m *Model) load(url string, reload bool) tea.Cmd {
	trimmed := strings.TrimSpace(url)
	if trimmed == "home:" {
		m.renderHome(!reload, m.vp.YOffset())
		return nil
	}
	if trimmed == "bookmarks:" {
		m.renderBookmarks(!reload, m.vp.YOffset())
		return nil
	}
	if strings.HasPrefix(strings.TrimSpace(url), "feeds:") {
		filter := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(url), "feeds:"))
		tabID := m.currentTabID()
		return func() tea.Msg { return feedsOpenMsg{tabID: tabID, filter: filter} }
	}
	m.feedPage = false
	if strings.HasPrefix(strings.ToLower(url), "view-source:") {
		return m.navigate(url, reload, false)
	}
	return m.navigate(Normalize(url), reload, false)
}

func (m *Model) navigate(url string, reload, lookup bool) tea.Cmd {
	servedView := strings.HasPrefix(strings.ToLower(url), "view-source:")
	if servedView {
		url = strings.TrimPrefix(url, "view-source:")
	}
	if url == "" {
		return nil
	}
	m.refsPage = nil
	m.stopStdin()
	if m.cancel != nil {
		m.cancel()
	}
	m.stopWatch()
	m.liveReloadSeq = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.seq++
	seq := m.seq
	tabID := m.currentTabID()
	m.loading = true
	if m.cfg.TerminalStatus {
		m.statusReport = true
	}
	m.loadingTo = url
	m.followedPage = ""
	m.failedArchiveTarget = ""
	m.authNote = ""
	m.setStatus("", false)
	loader := m.loader
	if idx := m.activeTab; idx >= 0 && idx < len(m.tabs) {
		if m.loader != nil && m.rootLoader != nil {
			if err := m.ensureTabLoader(idx); err != nil {
				m.loading = false
				m.setStatus("browser tab: "+err.Error(), true)
				return nil
			}
			loader = m.loader
		}
	}
	start := m.cfg.StartLoader
	mode, cache := m.mode, m.cfg.Cache
	pdfLayout := m.cfg.Documents.PDFLayout
	closest := m.cfg.Archive
	var snapshot archivedPage
	ruleTarget := url
	if reload && m.cur != nil {
		snapshot = m.cur.snapshot
		if m.cur.requested != "" {
			ruleTarget = m.cur.requested
		}
	}
	rule := m.cfg.SiteRules.Match(ruleTarget).WithOverrides(m.cfg.SiteOverrides)
	_, fragment := splitFragment(url)
	cmd := func() tea.Msg {
		msg := loadedMsg{tabID: tabID, seq: seq, reload: reload, fragment: fragment}
		destination := url
		if lookup {
			replay, timestamp, err := closest(ctx, url, "")
			if err != nil {
				msg.err, msg.target, msg.archiveLookup = err, url, true
				return msg
			}
			snapshot = archivedPage{source: url, url: replay, timestamp: timestamp}
			destination = replay
		}
		if snapshot.source == "" {
			msg.target = ruleTarget
			var err error
			destination, err = rule.Destination(ruleTarget)
			if err != nil {
				msg.err = err
				return msg
			}
		}
		// Forge documents are converted before Chromium, like local documents.
		parsedForge, isForge := forge.ParseURL(destination)
		isForge = isForge && parsedForge.Kind != forge.KindFile
		if u, e := neturl.Parse(destination); e == nil && u.Fragment == "bobo-web" {
			isForge = false
		}
		var page *browser.Page
		var local bool
		var err error
		if isForge {
			local = true
			if u, e := neturl.Parse(destination); e == nil && strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/files") {
				msg.fragment = "diff-file-0"
			}
			if !reload && !rule.Live {
				page, err = cache.Lookup(destination, rule.WaitFor, false)
			}
			if page == nil && err == nil {
				page, _, err = forge.Document(ctx, destination, m.cfg.Forge, m.cfg.ForgeClient)
				if err == nil && page != nil {
					page.FetchedAt = time.Now()
					page.HTTPStatus = 200
					cache.Save(destination, rule.WaitFor, page)
				}
			}
			if err != nil {
				page = forgeErrorPage(destination, err)
				err = nil
			}
		} else {
			page, local, err = browser.LocalDocumentWithOptions(ctx, destination, m.cfg.Documents)
		}
		if !local {
			// Forge URLs above are already resolved; other URLs may be local docs.
			if !isForge {
				page, local, err = browser.LocalDocumentWithOptions(ctx, destination, m.cfg.Documents)
			}
		}
		if !local {
			live, isBrowser := loader.(BrowserLoader)
			bypass := reload || rule.Live || servedView || (isBrowser && live.B.Private())
			page, err = cache.Lookup(destination, rule.WaitFor, bypass)
		}
		if !local && page == nil && err == nil {
			activeLoader := loader
			if loader == nil {
				if start == nil {
					msg.err = errors.New("no browser configured")
					return msg
				}
				l, err := start()
				if err != nil {
					msg.err = err
					return msg
				}
				activeLoader, msg.loader = l, l
				if bl, ok := l.(BrowserLoader); ok && bl.B != nil {
					bl.B.SetPDFLayout(pdfLayout)
				}
			}
			page, err = loadWithSiteRule(ctx, activeLoader, destination, rule, reload || servedView || rule.Live)
			if err == nil && ctx.Err() == nil {
				cache.Save(destination, rule.WaitFor, page)
			}
		}
		if err != nil {
			msg.err = err
			return msg
		}
		if snapshot.source != "" && page.HTTPStatus >= 400 {
			msg.err = fmt.Errorf("archived copy returned HTTP %d", page.HTTPStatus)
			return msg
		}
		msg.entry, msg.err = siteEntry(page, mode, rule)
		if msg.entry != nil {
			if servedView {
				msg.entry.served = true
				msg.entry.servedView = true
				msg.entry.source = true
				if page.ServedCaptured {
					msg.entry.servedText = servedSourceText(page)
					msg.entry.servedLinks = servedSourceLinks(page.ServedSource, page.URL)
				} else {
					msg.entry.servedView = false
					msg.entry.servedMissing = true
				}
			}
			msg.entry.snapshot = snapshot
			msg.entry.requested = ruleTarget
			if msg.entry.page.Doc.Kind == docs.Feed {
				if f, e := feeds.Parse([]byte(msg.entry.page.Doc.Source), msg.entry.page.URL, time.Now()); e == nil {
					f.Raw = msg.entry.page.Doc.Source
					msg.entry.feedSource = &f
					msg.entry.feedParsed = msg.entry.parsed
				}
			}
		}
		return msg
	}
	if m.cfg.TerminalStatus {
		return tea.Batch(tea.Raw(termstatus.Status("working", "loading page")), cmd)
	}
	return cmd
}

// rerender renders the current entry at the current width and mode.
func (m *Model) rerender() {
	m.visual = visualSelection{}
	if m.cur == nil {
		m.refresh()
		return
	}
	if m.refsPage != nil {
		m.cur.res = &reader.Result{Doc: m.refsPage, Mode: m.cur.mode}
	} else if m.cur.source {
		if m.cur.servedView {
			m.cur.res = reader.RenderRawSource(m.cur.servedText, m.cur.mode, m.textWidth(), m.cur.page.Title)
			m.cur.res.Links = m.cur.servedLinks
		} else {
			m.cur.res = m.cur.parsed.RenderSource(m.cur.mode, m.textWidth())
		}
	} else {
		var drawImage render.ImageFunc
		if m.img.on() {
			maxRows := min(max(m.vp.Height()-2, 4), 40)
			drawImage = m.img.fn(maxRows, m.cur.url)
		}
		width := m.textWidth()
		split := m.cur.parsed.DocType() == docs.Diff && !m.diffUnified && width >= 140
		m.cur.res = m.cur.parsed.RenderViewDiff(m.cur.mode, width, max(width, m.width-m.textLeft()), drawImage, m.profile, m.cfg.DiffPalette, m.diffExpanded, split, m.diffHideWhitespace)
	}
	if m.selected > len(m.cur.res.Links) {
		m.selected = 0
	}
	if m.cur.res.DocType == docs.Source && len(m.cur.res.SourceRows) > 0 {
		annotateSourceImports(m.cur.res.Doc, m.cur.res.Lang(), m.cur.res.Source())
	}
	m.matchLine = -1
	m.refresh()
}

// refresh pushes display lines into the viewport, applying link
// selection and search highlighting.
func (m *Model) refresh() {
	if m.form != nil {
		m.vp.SetContentLines(indent(m.form.lines()))
		return
	}
	if m.pick != nil {
		m.vp.SetContentLines(indent(m.pick.lines(m.pickOrigin)))
		return
	}
	if m.showHelp {
		m.vp.SetContentLines(indent(strings.Split(helpText+m.commandHelp(), "\n")))
		return
	}
	if m.showInfo {
		m.vp.SetContentLines(indent(m.infoLines))
		return
	}
	if m.cur == nil || m.cur.res == nil {
		m.vp.SetContentLines(indent(strings.Split(welcomeText, "\n")))
		return
	}
	res := m.cur.res
	lines := make([]string, 0, len(res.Lines)+3)
	if !res.TitleInBody() {
		lines = append(lines, styleBold(res.Title))
	}
	if res.Byline != "" {
		lines = append(lines, styleDim.Render(res.Byline))
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	header := len(lines)
	markFrom, markTo := m.markedLines()
	for i, l := range res.Lines {
		if i >= markFrom && i <= markTo {
			l = markGutter(l)
		}
		if m.selected > 0 && res.Links[m.selected-1].Line == i {
			l = strings.Replace(l, render.StyledRef(m.selected), styleSel.Render(render.RefMarker(m.selected)), 1)
		}
		// The plain text for a Kitty row is its alt text. Styling it would
		// replace the placeholder cells that display the image.
		if !strings.ContainsRune(l, kitty.Placeholder) {
			if i == m.matchLine && m.findTerm != "" {
				l = highlight(l, res.Plain[i], m.findTerm)
			}
			if m.visual.active {
				l = m.visualLine(i, l)
			}
		}
		lines = append(lines, l)
	}
	if headings := res.PageHeadings; len(headings) > 0 {
		last := header + headings[len(headings)-1]
		for len(lines) < last+m.vp.Height() {
			lines = append(lines, "")
		}
	}
	m.vp.SetContentLines(indentBy(lines, m.textLeft()))
}

// headerLines is the number of lines refresh prepends before the document.
func (m *Model) headerLines() int {
	if m.cur == nil || m.cur.res == nil {
		return 0
	}
	n := 0
	if !m.cur.res.TitleInBody() {
		n++
	}
	if m.cur.res.Byline != "" {
		n++
	}
	if n > 0 {
		n++ // blank line
	}
	return n
}

func styleBold(s string) string { return lipgloss.NewStyle().Bold(true).Render(s) }

func indent(lines []string) []string {
	return indentBy(lines, marginLeft)
}

func indentBy(lines []string, left int) []string {
	pad := strings.Repeat(" ", left)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = pad + l
	}
	return out
}

// highlight marks each case-insensitive match of term in plain. Offsets come
// from plain itself, so case mappings that change byte length cannot shift them.
func highlight(styled, plain, term string) string {
	if term == "" {
		return styled
	}
	var ranges []lipgloss.Range
	for i := 0; i < len(plain); {
		if end, ok := foldMatchAt(plain, i, term); ok {
			ranges = append(ranges, lipgloss.NewRange(ansi.StringWidth(plain[:i]), ansi.StringWidth(plain[:end]), styleMatch))
			i = end
			continue
		}
		_, size := utf8.DecodeRuneInString(plain[i:])
		i += size
	}
	return lipgloss.StyleRanges(styled, ranges...)
}

// foldMatchAt reports whether term matches plain starting at byte offset i,
// comparing rune by rune after unicode.ToLower. It returns the end offset in plain.
func foldMatchAt(plain string, i int, term string) (int, bool) {
	for _, tr := range term {
		if i >= len(plain) {
			return 0, false
		}
		pr, size := utf8.DecodeRuneInString(plain[i:])
		if unicode.ToLower(pr) != unicode.ToLower(tr) {
			return 0, false
		}
		i += size
	}
	return i, true
}

func (m *Model) setStatus(s string, isErr bool) {
	m.statusVersion++
	m.status, m.statusErr = s, isErr
}

// orgContent returns the Org document for the current view.
func (m *Model) orgContent() string {
	opts := export.OptionsFromEnv(os.Getenv)
	source := m.cur.url
	if snap := m.cur.snapshot; snap.source != "" {
		source, opts.Archived = snap.source, snap.url
	}
	return export.Org(m.cur.parsed.RenderOrg(m.cur.mode), source, time.Now(), opts)
}

func (m *Model) pushHistory(e *entry) {
	if m.cur != nil {
		m.savePosition()
		m.cur.y = m.vp.YOffset()
		m.back = append(m.back, m.cur)
		if len(m.back) > maxHistory {
			m.back = m.back[1:]
		}
	}
	m.fwd = nil
	m.cur = e
}

func (m *Model) show(e *entry, y int) {
	m.cur = e
	if m.activeTab >= 0 && m.activeTab < len(m.tabs) {
		m.tabs[m.activeTab].pendingURL = ""
	}
	m.showInfo, m.infoPrefix, m.infoLines = false, "", nil
	m.fromCache = false
	m.bracketKey = ""
	if m.inputKind == inputFollow || m.inputKind == inputDiffFiles {
		m.closeFollow()
	}
	m.failedArchiveTarget = ""
	m.selected = 0
	m.findTerm = ""
	m.rerender()
	m.vp.SetYOffset(y)
	m.overlayY = y
}

func (m *Model) startInput(k inputKind, prompt, value string) tea.Cmd {
	m.inputKind = k
	m.followCursor = 0
	m.input.EchoMode = textinput.EchoNormal
	m.input.Prompt = prompt
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.input.SetWidth(max(m.width-len(prompt)-1, 10))
	return m.input.Focus()
}

// Update handles messages. It wraps update to start image downloads for
// the page on screen and to emit pending graphics escape sequences before
// the next frame.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	originalTab := m.activeTab
	m.saveTab()
	routedTab := false
	if id := messageTabID(msg); id != 0 {
		i := m.tabIndex(id)
		if i < 0 {
			return m, nil
		}
		if i != m.activeTab {
			m.restoreTab(i)
			routedTab = true
		}
	}
	res, cmd := m.update(msg)
	mm := res.(Model)
	mm.saveTab()
	if routedTab {
		if watch, ok := msg.(watchMsg); ok && watch.err == nil && mm.activeTab >= 0 && mm.activeTab < len(mm.tabs) {
			mm.tabs[mm.activeTab].changed = true
		}
	}
	if _, ok := msg.(tea.KeyPressMsg); ok {
		mm.tabClock++
		if mm.activeTab >= 0 && mm.activeTab < len(mm.tabs) {
			mm.tabs[mm.activeTab].used = mm.tabClock
		}
	}
	if routedTab && originalTab != mm.activeTab && originalTab >= 0 && originalTab < len(mm.tabs) {
		mm.restoreTab(originalTab)
	}
	if routedTab && mm.img.on() {
		if i := mm.tabIndex(messageTabID(msg)); i >= 0 && mm.tabs[i].cur != nil && mm.tabs[i].cur.res != nil {
			e := mm.tabs[i].cur
			if f := mm.img.fetchesForTab(e.res.Images, e.url, max(mm.textWidth(), mm.width)*mm.img.cellW, mm.tabs[i].id); f != nil {
				cmd = tea.Batch(cmd, f)
			}
		}
	}
	if mm.img.on() && mm.cur != nil && mm.cur.res != nil {
		if f := mm.img.fetchesForTab(mm.cur.res.Images, mm.cur.url, max(mm.textWidth(), mm.width)*mm.img.cellW, mm.currentTabID()); f != nil {
			cmd = tea.Batch(cmd, f)
		}
	}
	if raw := mm.img.take(); raw != "" {
		cmd = tea.Sequence(tea.Raw(raw), cmd)
	}
	return mm, cmd
}

func (m *Model) currentTabID() uint64 {
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		return 0
	}
	return m.tabs[m.activeTab].id
}

func (m *Model) tabIndex(id uint64) int {
	for i := range m.tabs {
		if m.tabs[i].id == id {
			return i
		}
	}
	return -1
}

func (m *Model) startResumeTabs() tea.Cmd {
	if m.resumeStarted || len(m.tabs) < 2 || m.rootLoader == nil {
		return nil
	}
	m.resumeStarted = true
	cmds := make([]tea.Cmd, 0, len(m.tabs)-1)
	for _, tab := range m.tabs[1:] {
		id, url := tab.id, tab.pendingURL
		cmds = append(cmds, func() tea.Msg { return resumeStartMsg{tabID: id, url: url} })
	}
	return tea.Batch(cmds...)
}

func (m *Model) saveResume(currentID uint64, current *entry) {
	if m.cfg.Private || m.cfg.ResumeDir == "" || m.cfg.ResumeID == "" {
		return
	}
	urls := make([]string, 0, len(m.tabs))
	for _, tab := range m.tabs {
		url := tab.pendingURL
		if tab.id == currentID && current != nil {
			url = current.url
		} else if tab.cur != nil {
			url = tab.cur.url
		}
		if url != "" {
			urls = append(urls, termstatus.SafeURL(url))
		}
	}
	if len(urls) > 0 {
		_ = resumestore.New(m.cfg.ResumeDir).SaveTabs(m.cfg.ResumeID, urls)
	}
}

func messageTabID(msg tea.Msg) uint64 {
	switch msg := msg.(type) {
	case resumeStartMsg:
		return msg.tabID
	case feedsOpenMsg:
		return msg.tabID
	case loadedMsg:
		return msg.tabID
	case watchMsg:
		return msg.tabID
	case watchTickMsg:
		return msg.tabID
	case feedsLoadedMsg:
		return msg.tabID
	case imageMsg:
		return msg.tabID
	case sourceSavedMsg:
		return msg.tabID
	case inboxMsg:
		return msg.tabID
	case visibleLoginMsg:
		return msg.tabID
	case exportedMsg:
		return msg.tabID
	case capturedMsg:
		return msg.tabID
	case orgProtocolMsg:
		return msg.tabID
	case definitionMsg:
		return msg.tabID
	case referencesMsg:
		return msg.tabID
	case sourceImportMsg:
		return msg.tabID
	case cmdDoneMsg:
		return msg.tabID
	case openedMsg:
		return msg.tabID
	case loginLookupMsg:
		return msg.tabID
	case controlReadyMsg:
		return msg.tabID
	case authRequestMsg:
		if msg.req != nil {
			return msg.req.Challenge.TabID
		}
	case authLookupMsg:
		if msg.req != nil {
			return msg.req.Challenge.TabID
		}
	case authCredsMsg:
		if msg.req != nil {
			return msg.req.Challenge.TabID
		}
	case browserEventMsg:
		return msg.ev.TabID
	}
	return 0
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case uv.KittyGraphicsEvent, uv.PrimaryDeviceAttributesEvent:
		if m.img.handleTerminalReply(msg) {
			y := m.vp.YOffset()
			m.rerender()
			m.vp.SetYOffset(y)
		}
		return m, nil
	case resumeStartMsg:
		return m, m.load(msg.url, false)

	case imageMsg:
		if m.img.loaded(msg) && m.cur != nil && m.cur.res != nil {
			for _, ref := range m.cur.res.Images {
				if ref.URL == msg.url {
					y, sel := m.vp.YOffset(), m.selected
					m.rerender()
					m.selected = sel
					m.refresh()
					m.vp.SetYOffset(y)
					break
				}
			}
		}
		return m, nil

	case tea.ColorProfileMsg:
		if m.profile != msg.Profile {
			m.profile = msg.Profile
			if m.cur != nil && m.cur.res != nil && docs.HasSource(m.cur.res.DocType) {
				m.reflow(m.readingPosition())
			}
		}
		return m, nil

	case tea.WindowSizeMsg:
		pos := m.readingPosition()
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.reflow(pos)
		return m, nil

	case widthStatusExpired:
		if uint64(msg) == m.statusVersion {
			m.setStatus("", false)
		}
		return m, nil

	case sourceSavedMsg:
		if msg.err != nil {
			m.setStatus("save failed: "+msg.err.Error(), true)
		} else {
			m.setStatus("saved source to "+msg.path, false)
		}
		return m, nil
	case exportedMsg:
		if msg.err != nil {
			m.setStatus("export failed: "+msg.err.Error(), true)
		} else {
			m.setStatus("exported "+msg.path, false)
		}
		return m, nil
	case inboxMsg:
		m.inboxStatus(msg)
		return m, nil
	case capturedMsg:
		if msg.err != nil {
			m.setStatus("saved "+msg.path+"; "+msg.err.Error(), true)
		} else {
			m.setStatus("sent to Emacs: "+msg.path, false)
		}
		return m, nil
	case orgProtocolMsg:
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
		} else {
			m.setStatus("sent to org-protocol ("+msg.protocol+")", false)
		}
		return m, nil
	case cmdDoneMsg:
		m.commandDone(msg)
		return m, nil
	case openedMsg:
		if msg.err != nil {
			m.setStatus("opener: "+msg.err.Error(), true)
		} else {
			m.setStatus("opened "+msg.url, false)
		}
		return m, nil
	case startMsg:
		if m.cfg.StartURL == "home:" {
			m.renderHome(false, 0)
			return m, nil
		}
		if m.cfg.StartURL == "bookmarks:" {
			m.renderBookmarks(false, 0)
			return m, nil
		}
		if strings.HasPrefix(m.cfg.StartURL, "feeds:") {
			tabID := m.currentTabID()
			return m, func() tea.Msg {
				return feedsOpenMsg{tabID: tabID, filter: strings.TrimPrefix(m.cfg.StartURL, "feeds:")}
			}
		}
		return m, m.load(m.cfg.StartURL, false)
	case feedsOpenMsg:
		return m, m.loadFeeds(msg.filter, false, true, 0)
	case feedsLoadedMsg:
		if msg.err != nil {
			m.setStatus("feeds: "+msg.err.Error(), true)
			return m, nil
		}
		m.renderFeeds(msg.filter, msg.push, msg.y)
		return m, nil
	case stdinReadMsg:
		if !m.stdinPending {
			return m, nil
		}
		m.stdinPending = false
		m.stdinReader = nil // the read command closed it
		if msg.err != nil {
			m.loading = false
			m.setStatus("stdin: "+msg.err.Error(), true)
			return m, nil
		}
		ext := ".txt"
		if stdinLooksLikeDiff(msg.body) {
			ext = ".diff"
		}
		path := filepath.Join(m.stdinDir, "stdin"+ext)
		if err := os.WriteFile(path, msg.body, 0600); err != nil {
			m.loading = false
			m.setStatus("stdin: "+err.Error(), true)
			return m, nil
		}
		return m, m.load((&neturl.URL{Scheme: "file", Path: path}).String(), false)
	case tourStartMsg:
		return m, m.tourNext()

	case loadedMsg:
		if msg.seq != m.seq {
			return m, nil // superseded
		}
		startLive := m.liveReloadSeq != 0 && msg.seq == m.liveReloadSeq
		if startLive {
			m.liveReloadSeq = 0
		}
		if msg.loader != nil {
			m.rootLoader = msg.loader
			m.loader = msg.loader
			if i := m.tabIndex(msg.tabID); i >= 0 {
				m.tabs[i].loader = msg.loader
				m.tabs[i].rootTarget = true
			}
		}
		m.loading = false
		statusCmd := tea.Cmd(nil)
		if m.cfg.TerminalStatus {
			state := "idle"
			if msg.err != nil {
				state = "error"
			}
			statusCmd = tea.Raw(termstatus.Status(state, ""))
		}
		statusCmd = tea.Batch(statusCmd, m.startResumeTabs())
		m.tourLen = m.cfg.Tour.Len() // -later may have added items
		if msg.archiveLookup {
			m.failedArchiveTarget = msg.target
			m.setStatus(msg.err.Error(), true)
			return m, statusCmd
		}
		if msg.err != nil {
			if errors.Is(msg.err, secrets.ErrNotInstalled) || errors.Is(msg.err, secrets.ErrNotSignedIn) {
				m.setStatus(loginErrText(msg.err), true)
				return m, statusCmd
			}
			status := "load failed: " + msg.err.Error()
			if m.cfg.Archive != nil && archive.Eligible(msg.target) {
				m.failedArchiveTarget = msg.target
				m.selected = 0
				m.refresh()
				status = "A: archived copy · " + status
			}
			m.setStatus(status, true)
			return m, statusCmd
		}
		if m.cfg.TerminalStatus && !m.cfg.Private && msg.entry != nil && !m.stdinPending && !termstatus.IsTempFileURL(msg.entry.url, m.stdinDir) {
			if report := termstatus.Resume(m.cfg.ResumeArgs, os.Getpid(), time.Now(), termstatus.DefaultToken()); report != "" {
				statusCmd = tea.Batch(statusCmd, tea.Raw(report))
			}
		}
		y := 0
		resumed, toggleStatus := "", ""
		if msg.reload && m.cur != nil {
			y = m.vp.YOffset()
			sel := m.selected
			msg.entry.mode = m.cur.mode
			msg.entry.fragment = m.cur.fragment
			m.cur = msg.entry
			if t := m.pdfToggle; t != nil {
				m.pdfToggle = nil
				m.show(msg.entry, 0)
				m.vp.SetYOffset(int(t.frac * float64(max(0, m.vp.TotalLineCount()-m.vp.Height()))))
				y = m.vp.YOffset()
				toggleStatus = t.status
			} else {
				m.show(msg.entry, y)
			}
			if msg.fill && sel <= len(msg.entry.res.Links) {
				m.selected = sel
				m.refresh()
				m.vp.SetYOffset(y)
			}
		} else {
			msg.entry.fragment = msg.fragment
			m.pushHistory(msg.entry)
			m.show(msg.entry, y)
			resumed = m.resume()
		}
		if msg.entry != nil && !m.stdinPending && !termstatus.IsTempFileURL(msg.entry.url, m.stdinDir) {
			m.saveResume(m.currentTabID(), msg.entry)
		}
		switch {
		case msg.entry.servedMissing:
			m.setStatus("served source unavailable; showing captured DOM", true)
		case msg.fill && msg.reload:
			m.setStatus("form updated, not submitted", false)
		case msg.entry.page.Doc.Kind == docs.PDF:
			m.setStatus(resumed, false)
			resumed = ""
		case msg.entry.page.Doc.Kind == docs.HTML && botcheck.Looks(msg.entry.page.Title, msg.entry.res.Plain):
			m.setStatus("this page looks like a bot check; try another engine with -search URL or $BOBO_SEARCH", true)
		case m.cfg.Archive != nil && msg.entry.snapshot.source == "" && archive.Eligible(msg.entry.url) &&
			(msg.entry.page.HTTPStatus == http.StatusNotFound || msg.entry.page.HTTPStatus == http.StatusGone ||
				strings.TrimSpace(strings.Join(msg.entry.res.Plain, "\n")) == ""):
			m.setStatus("A: archived copy", false)
		case msg.entry.rule.Extraction.Select == nil && msg.entry.res.Mode != msg.entry.mode:
			m.setStatus("no article found; showing page view", false)
		case !msg.entry.page.Cached:
			m.setStatus(fmt.Sprintf("loaded in %s", msg.entry.page.Elapsed.Round(10*time.Millisecond)), false)
			if resumed != "" {
				m.setStatus(resumed, false)
				resumed = ""
			}
		}
		if resumed != "" {
			m.setStatus(joinStatus(m.status, resumed), m.statusErr)
		}
		if toggleStatus != "" {
			m.setStatus(toggleStatus, false)
		}
		if m.followedPage != "" {
			m.setStatus("followed "+m.followedPage+" · "+m.status, m.statusErr)
			m.followedPage = ""
		}
		if m.authNote != "" {
			m.setStatus(joinStatus(m.status, m.authNote), true)
			m.authNote = ""
		}
		m.jumpFragment()
		if msg.action || msg.entry.rule.Live || startLive {
			if msg.clientRoute {
				m.setStatus("client-side navigation captured", false)
			}
			// Sign-in pages go on by themselves: push approval, number
			// challenges, popups.
			if msg.entry.rule.Live || startLive {
				if _, ok := m.signIn(); !ok {
					m.setStatus("live requires an active browser page", true)
					return m, tea.Batch(statusCmd, m.nextPrompt())
				}
				return m, tea.Batch(statusCmd, m.toggleLive(), m.nextPrompt())
			}
			return m, tea.Batch(statusCmd, m.startWatch(), m.nextPrompt())
		}
		return m, tea.Batch(statusCmd, m.nextPrompt())

	case definitionMsg:
		cmd := m.showDefinition(msg)
		m.refresh()
		return m, cmd

	case referencesMsg:
		m.showReferences(msg)
		return m, nil

	case sourceImportMsg:
		cmd := m.showSourceImport(msg)
		m.refresh()
		return m, cmd

	case tea.MouseWheelMsg:
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		return m, cmd

	case tea.PasteMsg:
		if m.signingIn {
			return m, nil
		}
		m.bracketKey = ""
		return m.paste(msg)

	case controlReadyMsg:
		return m, m.controlReady(msg)

	case loginLookupMsg:
		return m, m.handleLookup(msg)

	case visibleLoginMsg:
		m.signingIn = false
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
			return m, nil
		}
		return m, m.load(msg.url, true)

	case browserEventMsg:
		return m, tea.Batch(m.browserEvent(msg.ev), m.cfg.Events.wait())
	case watchMsg:
		return m, m.watched(msg)
	case watchTickMsg:
		if m.watch == nil || msg.seq != m.watch.seq {
			return m, nil
		}
		m.watch.frame++
		if m.watch.live {
			label := "waiting for changes"
			if !m.watch.changed.IsZero() {
				label = "updated " + time.Since(m.watch.changed).Round(time.Second).String() + " ago"
			}
			m.setStatus("live · "+label, false)
		}
		return m, m.watchTick()

	case authRequestMsg:
		if m.signingIn {
			msg.req.answer(browser.AuthResponse{Cancel: true})
			return m, m.cfg.Auth.wait()
		}
		return m, tea.Batch(m.enqueueAuth(msg.req), m.cfg.Auth.wait())
	case authLookupMsg:
		return m, m.handleAuthLookup(msg)
	case authCredsMsg:
		return m, m.handleAuthCreds(msg)

	case tea.KeyPressMsg:
		if m.signingIn {
			switch msg.String() {
			case "q", "ctrl+c":
				return m.updateKey(msg)
			default:
				return m, nil
			}
		}
		if m.form != nil || m.pick != nil || m.inputKind != inputNone {
			m.bracketKey = ""
		}
		if m.form != nil {
			return m.updateForm(msg)
		}
		if m.pick != nil {
			return m.updatePick(msg)
		}
		if m.inputKind != inputNone {
			return m.updateInput(msg)
		}
		return m.updateKey(msg)
	}
	return m, nil
}

func joinStatus(current, addition string) string {
	if current == "" {
		return addition
	}
	if addition == "" {
		return current
	}
	return current + "; " + addition
}

func (m Model) updateInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.inputKind == inputConfirm {
		return m.updateConfirm(msg)
	}
	if m.inputKind == inputFollow || m.inputKind == inputDiffFiles {
		return m.updateFollow(msg)
	}
	if m.inputKind == inputAuthUser || m.inputKind == inputAuthPass || m.inputKind == inputAuthConfirm {
		if mm, cmd, handled := m.updateAuthInput(msg); handled {
			return mm, cmd
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	if m.inputKind == inputVaultPass {
		switch msg.String() {
		case "esc", "ctrl+g", "ctrl+c":
			m.input.SetValue("")
			m.inputKind = inputNone
			m.input.Blur()
			return m, nil
		case "enter":
			password := m.input.Value()
			m.input.SetValue("")
			m.inputKind = inputNone
			m.input.Blur()
			if vault, ok := m.cfg.Vault.(secrets.PasswordPromptVault); ok {
				vault.SetPassword(password)
			}
			return m, m.startLogin()
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	if m.inputKind == inputOpen {
		if m.completionKey(msg.String()) {
			return m, nil
		}
	}
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		m.inputKind = inputNone
		m.compl = completion{}
		m.pendingSource = ""
		m.input.Blur()
		return m, nil
	case "enter":
		kind, val := m.inputKind, strings.TrimSpace(m.input.Value())
		if kind == inputOpen {
			if u := m.compl.chosen(); u != "" {
				val = u
			}
			m.compl = completion{}
		}
		m.inputKind = inputNone
		m.input.Blur()
		switch kind {
		case inputOpen:
			if strings.HasPrefix(strings.TrimSpace(val), "feeds:") {
				return m, func() tea.Msg {
					return feedsOpenMsg{tabID: m.currentTabID(), filter: strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(val), "feeds:"))}
				}
			}
			return m, m.load(val, false)
		case inputFind:
			m.findTerm = val
			m.findNext(1, true)
		case inputTour:
			m.queueLinks(val)
		case inputPipe:
			return m, m.runPipe(val)
		case inputSaveSource:
			return m, m.saveSource(val)
		}
		return m, nil
	}
	var cmd tea.Cmd
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.inputKind == inputOpen && m.input.Value() != before {
		m.compl.update(m.input.Value())
	}
	return m, cmd
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.feedConfirm {
		m.feedConfirm = false
		if key == "y" {
			for i := range m.feedItems {
				if err := m.markFeedEntry(i, true); err != nil {
					m.setStatus("feeds: "+err.Error(), true)
					return m, nil
				}
			}
			m.setStatus("marked shown entries read", false)
			m.renderFeeds("all", false, 0)
		} else {
			m.setStatus("mark all cancelled", false)
		}
		return m, nil
	}
	now := time.Now()
	doubleBracket := m.bracketKey != "" && key == m.bracketKey && now.Before(m.bracketUntil)
	m.bracketKey = ""
	if key == "ctrl+c" && m.cancelCommand() {
		return m, nil
	}
	switch key {
	case "ctrl+t":
		return m, m.newTab("")
	case "z":
		if len(m.tabs) > 1 {
			return m, m.switchTab((m.activeTab + 1) % len(m.tabs))
		}
		return m, nil
	case "Z":
		if len(m.tabs) > 1 {
			return m, m.switchTab((m.activeTab + len(m.tabs) - 1) % len(m.tabs))
		}
		return m, nil
	case "u":
		if len(m.closedTabs) > 0 {
			t := m.closedTabs[len(m.closedTabs)-1]
			m.closedTabs = m.closedTabs[:len(m.closedTabs)-1]
			m.saveTab()
			m.tabs = append(m.tabs, t)
			i := len(m.tabs) - 1
			m.restoreTab(i)
			m.saveResume(0, nil)
			if m.tabs[i].loader == nil && m.cur != nil && m.rootLoader != nil {
				return m, m.navigate(m.cur.url, true, false)
			}
			return m, nil
		}
	case "I", "shift+enter", "alt+enter":
		if m.cur != nil && m.cur.res != nil && m.selected > 0 && m.selected <= len(m.cur.res.Links) {
			return m, m.newBackgroundTab(m.cur.res.Links[m.selected-1].URL)
		}
	case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7", "alt+8", "alt+9":
		i := int(key[len(key)-1] - '1')
		if i < len(m.tabs) {
			return m, m.switchTab(i)
		}
		return m, nil
	}
	if len(m.pendingSeq) > 0 && m.pendingSeq[0] == "," {
		m.pendingSeq = nil
		if key == "?" {
			m.saveOverlayY()
			m.showHelp = true
			m.refresh()
			m.vp.GotoTop()
			return m, nil
		}
		m.setStatus("", false)
		return m.updateKey(msg)
	}
	if key == "," && !m.visual.active {
		m.pendingSeq = []string{","}
		m.setStatus(",: ?: help", false)
		return m, nil
	}
	if key == "esc" && len(m.pendingSeq) > 0 {
		m.pendingSeq = nil
		m.setStatus("", false)
		return m, nil
	}
	if len(m.pendingSeq) > 0 && m.pendingSeq[0] == "g" {
		m.pendingSeq = nil
		if key == "c" {
			return m, m.orgProtocolCapture("", false)
		}
		if key == "h" {
			return m, m.load(m.cfg.Home, false)
		}
		if key == "d" && m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Source {
			m.ensureSourceCursor()
			return m, m.gotoDefinition()
		}
		if key == "r" && m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Source {
			m.ensureSourceCursor()
			return m, m.gotoReferences()
		}
		if key == "l" {
			return m, m.localGitURL(true)
		}
		if key == "g" {
			m.vp.GotoTop()
			return m, nil
		}
		m.setStatus("", false)
		return m.updateKey(msg)
	}
	if key == "d" && !m.visual.active {
		return m, m.closeTab()
	}
	if key == "g" && !m.visual.active {
		m.pendingSeq = []string{"g"}
		m.vp.GotoTop()
		return m, nil
	}
	if len(m.pendingSeq) > 0 && m.pendingSeq[0] == "!" {
		m.pendingSeq = nil
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			return m, m.runSlot(int(key[0] - '0'))
		}
		m.setStatus("", false)
		return m, nil
	}
	if m.showInfo && key != "ctrl+c" {
		return m.updateInfo(key)
	}
	if !m.showHelp {
		switch key {
		case "|":
			return m, m.startPipe()
		case "!":
			if len(m.cfg.Commands) == 0 {
				m.setStatus("no [commands] in the config file", true)
				return m, nil
			}
			m.pendingSeq = []string{"!"}
			m.setStatus("! 1-9 runs a command (? lists them)", false)
			return m, nil
		}
	}
	if !m.showHelp {
		switch key {
		case "+", "-", "=", "c":
			if key == "c" && (m.visual.active || len(m.pendingSeq) > 0 && m.pendingSeq[0] == "g") {
				break
			}
			cmd := m.changeReadingLayout(key)
			return m, cmd
		}
	}
	if m.visual.active {
		return m.updateVisual(key)
	}
	if m.showHelp {
		switch key {
		case "?", "q", "esc", "enter":
			m.showHelp = false
			m.refresh()
			m.vp.SetYOffset(m.overlayY)
			return m, nil
		}
	}
	switch key {
	case "T":
		return m, m.toggleLive()
	case "J", "K":
		if m.cur != nil && m.cur.page != nil {
			nav := m.cur.page.Doc.Meta
			if len(nav.Commits) > 0 {
				idx := nav.CommitIndex
				if idx < 0 {
					if key == "J" {
						idx = 0
					} else {
						m.setStatus("first page", false)
						return m, nil
					}
				} else if key == "J" {
					idx++
				} else {
					idx--
				}
				if idx >= len(nav.Commits) {
					m.setStatus("last commit", false)
					return m, nil
				}
				if idx < 0 {
					if nav.OverviewURL != "" {
						return m, m.load(nav.OverviewURL, false)
					}
					m.setStatus("first page", false)
					return m, nil
				}
				return m, m.load(nav.Commits[idx].URL, false)
			}
		}
	case "p":
		if m.cur != nil && m.cur.page != nil && len(m.cur.page.Doc.Meta.Commits) > 0 {
			return m, m.startInput(inputFollow, "commit: ", "")
		}
	case "v", "V", "shift+v":
		if !m.showHelp {
			m.startVisual(key != "v")
		}
	case "q", "ctrl+c":
		m.stopStdin()
		if m.cancel != nil {
			m.cancel()
		}
		if m.cmdRun != nil {
			m.cmdRun.cancel()
		}
		m.savePosition()
		m.img.deleteAll()
		if !m.cfg.Private && m.cfg.ResumeDir != "" && m.cfg.ResumeID != "" {
			_ = resumestore.New(m.cfg.ResumeDir).Delete(m.cfg.ResumeID)
		}
		return m, tea.Quit
	case "i":
		m.openInfo()
	case "m":
		if m.feedPage {
			idx := m.selected - 1
			if idx < 0 {
				idx = 0
			}
			if idx < len(m.feedItems) {
				err := m.markFeedEntry(idx, !m.feedItems[idx].Read)
				if err != nil {
					m.setStatus("feeds: "+err.Error(), true)
				} else {
					m.renderFeeds("all", false, 0)
				}
			}
		}
	case "M":
		if m.feedPage {
			m.feedConfirm = true
			m.setStatus("mark all shown entries read? y/n", false)
		}
	case "a":
		if m.cur != nil && m.cur.feedSource != nil {
			err := m.subscribeFeed(*m.cur.feedSource)
			if err != nil {
				m.setStatus("subscribe: "+err.Error(), true)
			} else {
				m.setStatus("subscribed to "+m.cur.feedSource.URL, false)
			}
		}
	case "*":
		m.toggleBookmark()
	case "D":
		return m, m.changesView()
	case "s":
		if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
			if m.textWidth() < 140 {
				m.setStatus("split view needs at least 140 columns", false)
			} else {
				m.diffUnified = !m.diffUnified
				y := m.vp.YOffset()
				m.rerender()
				m.refresh()
				m.vp.SetYOffset(y)
				if m.diffUnified {
					m.setStatus("unified diff view", false)
				} else {
					m.setStatus("split diff view", false)
				}
			}
		}
	case "W":
		if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
			m.diffHideWhitespace = !m.diffHideWhitespace
			y := m.vp.YOffset()
			m.rerender()
			m.refresh()
			m.vp.SetYOffset(y)
			if m.diffHideWhitespace {
				m.setStatus("whitespace-only changes hidden", false)
			} else {
				m.setStatus("whitespace-only changes shown", false)
			}
		}
	case "}", "{":
		if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
			m.jumpDiff(key, "hunk")
		}
	case "?":
		m.saveOverlayY()
		m.showHelp = true
		m.refresh()
		m.vp.GotoTop()
	case "esc":
		if len(m.tabs) > 1 && m.cur == nil && !m.loading {
			return m, m.closeTab()
		} else if m.loading {
			m.cancelPending()
			m.setStatus("cancelled", false)
		} else if m.watch != nil {
			wasLive := m.watch.live
			m.stopWatch()
			if wasLive {
				m.setStatus("live stopped", false)
			} else {
				m.setStatus("stopped waiting for sign-in", false)
			}
		}
		m.selected = 0
		m.refresh()

	// Scrolling.
	case "j", "down", "ctrl+n", "ctrl+e":
		m.vp.ScrollDown(1)
	case "k", "up", "ctrl+p", "ctrl+y":
		m.vp.ScrollUp(1)
	case "space", " ", "pgdown", "ctrl+f", "ctrl+v":
		m.vp.PageDown()
	case "b", "pgup", "ctrl+b", "alt+v":
		m.vp.PageUp()
	case "ctrl+d":
		m.vp.HalfPageDown()
	case "ctrl+u":
		m.vp.HalfPageUp()
	case "g", "home":
		m.vp.GotoTop()
	case "G", "shift+g", "end":
		m.vp.GotoBottom()

	// Navigation.
	case "o":
		m.compl = m.newCompletion()
		return m, m.startInput(inputOpen, "open: ", "")
	case "O", "shift+o", "ctrl+l":
		cur := ""
		if m.cur != nil {
			cur = m.cur.url
		}
		m.compl = m.newCompletion()
		return m, m.startInput(inputOpen, "open: ", cur)
	case "H", "shift+h", "backspace", "alt+left":
		if m.refsPage != nil {
			m.refsPage = nil
			m.rerender()
			m.setStatus("references closed", false)
			return m, nil
		}
		m.goBack()
	case "L", "shift+l", "alt+right":
		m.goForward()
	case "B", "shift+b":
		if !m.showHelp {
			return m, m.startVisibleLogin()
		}
	case "R", "shift+r", "ctrl+r":
		if m.feedPage || (m.cur != nil && strings.HasPrefix(m.cur.url, "feeds:")) {
			filter := ""
			if m.cur != nil && strings.HasPrefix(m.cur.url, "feeds:") {
				filter = strings.TrimPrefix(m.cur.url, "feeds:")
			}
			return m, m.loadFeeds(filter, true, false, m.vp.YOffset())
		}
		if m.cfg.Cache.Offline {
			m.setStatus("reload unavailable in offline mode", true)
			return m, nil
		}
		if m.cur != nil {
			return m, m.load(m.cur.url, true)
		}
	case "A", "shift+a":
		return m, m.openArchive()
	case "\\":
		if m.cur != nil && m.cur.served {
			m.cur.servedView = !m.cur.servedView
			m.cur.source = true
			m.rerender()
			m.refresh()
			m.vp.GotoTop()
		} else {
			m.toggleSource()
		}
	case "U", "shift+u":
		if m.cur != nil {
			return m, m.load("view-source:"+m.cur.url, false)
		}
	case "S", "shift+s":
		return m, m.startSaveSource()
	case "r":
		if m.cur != nil && m.cur.feedSource != nil {
			m.toggleFeedRaw()
			break
		}
		if m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Kind == docs.PDF && m.cur.snapshot.source == "" {
			return m, m.togglePDFLayout()
		}
		if m.cur != nil {
			forgeURL := m.cur.url
			if _, ok := forge.ParseURL(forgeURL); !ok && m.cur.requested != "" {
				forgeURL = m.cur.requested
			}
			if target, ok := toggleForgeURL(forgeURL); ok {
				return m, m.load(target, false)
			}
			if m.cur.rule.Extraction.Select != nil {
				m.setStatus("showing the site rule’s selection", false)
				break
			}
			if m.cur.mode == reader.Reader {
				m.cur.mode = reader.Page
			} else {
				m.cur.mode = reader.Reader
			}
			if m.cur.page == nil || m.cur.page.Doc.Kind == docs.HTML {
				m.mode = m.cur.mode // the source view of a document is not a page-view preference
			}
			m.selected = 0
			m.rerender()
			m.vp.GotoTop()
			if m.cur.res.DocType != docs.HTML {
				if m.cur.res.Mode == reader.Page {
					m.setStatus("source view", false)
				} else {
					m.setStatus("formatted view", false)
				}
			} else if m.cur.res.Mode != m.cur.mode {
				m.setStatus("no article found; showing page view", false)
			} else {
				m.setStatus(m.cur.mode.String()+" view", false)
			}
		}

	case "E", "shift+e":
		if m.cur == nil {
			m.setStatus("no page to export", true)
			return m, nil
		}
		content := m.orgContent()
		dir := firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR"))
		tabID := m.currentTabID()
		return m, func() tea.Msg { path, err := export.SaveOrg(dir, content); return exportedMsg{tabID, path, err} }

	case "C", "shift+c":
		client := ClientArgv(firstSet(m.cfg.EmacsClient, os.Getenv("BOBO_EMACSCLIENT")))
		if len(client) == 0 {
			m.setStatus("set BOBO_EMACSCLIENT to your emacsclient command, e.g. emacsclient, then press C", true)
			return m, nil
		}
		if m.cur == nil {
			m.setStatus("no page to export", true)
			return m, nil
		}
		content := m.orgContent()
		dir := firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR"))
		run := m.cfg.RunClient
		tabID := m.currentTabID()
		return m, func() tea.Msg {
			path, err := export.SaveOrg(dir, content)
			if err != nil {
				return exportedMsg{tabID, path, err}
			}
			return capturedMsg{tabID, path, Capture(run, client, path)}
		}

	// Links.
	case "]", "[":
		if !m.showHelp {
			if doubleBracket {
				return m, m.followPage(key)
			}
			m.bracketKey, m.bracketUntil = key, now.Add(bracketWindow)
			m.bracketY = m.vp.YOffset()
		}
		if key == "]" {
			m.selectLink(1)
		} else {
			m.selectLink(-1)
		}
	case "tab":
		m.selectLink(1)
	case "shift+tab":
		m.selectLink(-1)
	case "enter":
		if m.selected > 0 {
			return m, m.openLink(m.cur.res.Links[m.selected-1])
		}
	case "f":
		return m, m.startInput(inputFollow, "follow: ", "")
	case "F":
		if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
			return m, m.startInput(inputDiffFiles, "file: ", "")
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return m, m.startInput(inputFollow, "follow: ", key)
	case "P", "shift+p":
		return m, m.startLogin()
	case "ctrl+w":
		return m, m.togglePopup()
	case "t":
		return m, m.startTour()
	case ".":
		return m, m.tourNext()
	case "x":
		return m, m.openTarget()
	case "X":
		return m, m.reviewHandoff()
	case "y":
		if u := m.yankTarget(); u != "" {
			m.setStatus(m.copyStatus(u))
			return m, tea.SetClipboard(u)
		}

	// Search.
	case "/":
		return m, m.startInput(inputFind, "/", "")
	case "n":
		m.findNext(1, false)
	case "N", "shift+n":
		m.findNext(-1, false)
	}
	return m, nil
}

// ensureSourceCursor gives normal-mode gd the same cursor position as the
// first visible source row when cursor mode has not been entered.
func (m *Model) ensureSourceCursor() {
	if m.visual.active || m.cur == nil || m.cur.res == nil || m.cur.res.DocType != docs.Source {
		return
	}
	line := min(max(m.vp.YOffset()-m.headerLines(), 0), len(m.cur.res.Plain)-1)
	m.visual = visualSelection{active: true, cursor: textPoint{line: line, col: m.cur.res.SourceGutter}}
}

func (m *Model) yankTarget() string {
	if m.cur == nil {
		return ""
	}
	if m.selected > 0 {
		return m.linkLabel(m.cur.res.Links[m.selected-1])
	}
	return m.cur.url
}

// cancelPending cancels the in-flight operation and advances seq so any
// result it already queued is rejected as superseded.
func (m *Model) cancelPending() {
	m.stopStdin()
	if m.cancel != nil {
		m.cancel()
	}
	m.stopWatch()
	m.seq++
	m.loading = false
}

func (m *Model) stopStdin() {
	if !m.stdinPending {
		return
	}
	m.stdinPending = false
	if m.stdinReader != nil {
		_ = m.stdinReader.Close()
		m.stdinReader = nil
	}
}

func stdinLooksLikeDiff(body []byte) bool {
	s := string(body[:min(len(body), 64<<10)])
	if strings.Contains(s, "diff --git ") || regexp.MustCompile(`(?m)^From [0-9a-fA-F]{7,40}(?: |$)`).MatchString(s) {
		return true
	}
	return strings.Contains(s, "--- ") && strings.Contains(s, "+++ ") && strings.Contains(s, "@@")
}

func (m *Model) goBack() {
	if len(m.back) == 0 {
		m.setStatus("no previous page", false)
		return
	}
	m.cancelPending()
	prev := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	if m.cur != nil {
		m.savePosition()
		m.cur.y = m.vp.YOffset()
		m.fwd = append(m.fwd, m.cur)
	}
	if prev.url == "home:" {
		m.renderHome(false, prev.y)
	} else if prev.url == "bookmarks:" {
		m.renderBookmarks(false, prev.y)
	} else if strings.HasPrefix(prev.url, "feeds:") {
		m.renderFeeds(strings.TrimPrefix(prev.url, "feeds:"), false, prev.y)
	} else {
		m.feedPage = false
		m.show(prev, prev.y)
		m.fromCache = true
	}
	m.setStatus("", false)
}

func (m *Model) goForward() {
	if len(m.fwd) == 0 {
		m.setStatus("no next page", false)
		return
	}
	m.cancelPending()
	next := m.fwd[len(m.fwd)-1]
	m.fwd = m.fwd[:len(m.fwd)-1]
	if m.cur != nil {
		m.savePosition()
		m.cur.y = m.vp.YOffset()
		m.back = append(m.back, m.cur)
	}
	if next.url == "home:" {
		m.renderHome(false, next.y)
	} else if next.url == "bookmarks:" {
		m.renderBookmarks(false, next.y)
	} else if strings.HasPrefix(next.url, "feeds:") {
		m.renderFeeds(strings.TrimPrefix(next.url, "feeds:"), false, next.y)
	} else {
		m.feedPage = false
		m.show(next, next.y)
		m.fromCache = true
	}
	m.setStatus("", false)
}

func (m *Model) follow(n int) tea.Cmd {
	if m.cur != nil {
		links := m.cur.res.Links
		if i := linkIndex(links, n); i >= 0 {
			return m.openLink(links[i])
		}
	}
	m.setStatus(fmt.Sprintf("no link %d", n), true)
	return nil
}

func (m *Model) openLink(link render.Link) tea.Cmd {
	fromFeedList := m.feedPage
	fromHome := m.cur != nil && m.cur.url == "home:"
	if (m.feedPage || fromHome) && link.URL != "" {
		for i, e := range m.feedItems {
			if e.URL == link.URL {
				if err := m.markFeedEntry(i, true); err != nil {
					m.setStatus("feeds: "+err.Error(), true)
				}
				break
			}
		}
		if m.feedPage {
			m.feedPage = false
		}
	}
	if strings.HasPrefix(link.URL, "bobo-lsp-import:") {
		return m.followSourceImport(link)
	}
	if m.refsPage != nil {
		m.refsPage = nil
	}
	if strings.HasPrefix(link.URL, "bobo-diff-file:") {
		idx, _ := strconv.Atoi(strings.TrimPrefix(link.URL, "bobo-diff-file:"))
		if m.cur != nil && m.cur.res != nil && idx >= 0 && idx < len(m.cur.res.FileLines) {
			y := m.headerLines() + m.cur.res.FileLines[idx]
			m.selected = 0
			m.refresh()
			m.vp.SetYOffset(y)
		}
		return nil
	}
	if strings.HasPrefix(link.URL, "bobo-diff-expand:") {
		idx, _ := strconv.Atoi(strings.TrimPrefix(link.URL, "bobo-diff-expand:"))
		if m.diffExpanded == nil {
			m.diffExpanded = map[int]bool{}
		}
		m.diffExpanded[idx] = true
		y := m.vp.YOffset()
		m.rerender()
		m.refresh()
		m.vp.SetYOffset(y)
		m.setStatus("expanded generated file", false)
		return nil
	}
	if link.Selector != "" {
		return m.openControl(link.Selector)
	}
	if frag, ok := m.sameDocument(link.URL); ok {
		m.jumpWithin(frag)
		return nil
	}
	if fromFeedList {
		old := m.mode
		m.mode = reader.Reader
		cmd := m.load(link.URL, false)
		m.mode = old
		return cmd
	}
	return m.load(link.URL, false)
}

// selectLink moves the selection to the next/previous emitted link,
// starting from the visible area when nothing is selected.
func (m *Model) selectLink(dir int) {
	if m.cur == nil || len(m.cur.res.Links) == 0 {
		return
	}
	links := m.cur.res.Links
	hdr := m.headerLines()
	top := m.vp.YOffset() - hdr
	bottom := top + m.vp.Height()
	var order []int // one-based link positions sorted by line
	for i, l := range links {
		if l.Line >= 0 {
			order = append(order, i+1)
		}
	}
	if len(order) == 0 {
		return
	}
	sortByLine(order, links)
	pos := -1
	for i, n := range order {
		if n == m.selected {
			pos = i
		}
	}
	// If nothing is selected or the selection scrolled away, start from
	// the first link at or below the top of the screen.
	if pos < 0 || links[m.selected-1].Line < top || links[m.selected-1].Line >= bottom {
		pos = -1
		for i, n := range order {
			if links[n-1].Line >= top {
				pos = i
				break
			}
		}
		if pos < 0 {
			pos = len(order) - 1
		}
		if dir < 0 {
			pos = (pos - 1 + len(order)) % len(order)
		}
	} else {
		pos = (pos + dir + len(order)) % len(order)
	}
	m.selected = order[pos]
	l := links[m.selected-1]
	if l.Line < top || l.Line >= bottom {
		m.vp.SetYOffset(max(l.Line+hdr-m.vp.Height()/3, 0))
	}
	m.refresh()
	m.setStatus(fmt.Sprintf("[%d] %s", l.N, m.linkLabel(l)), false)
}

func (m *Model) linkLabel(l render.Link) string {
	for _, prefix := range []string{"bobo-diff-file:", "bobo-diff-expand:"} {
		if strings.HasPrefix(l.URL, prefix) {
			idx, err := strconv.Atoi(strings.TrimPrefix(l.URL, prefix))
			if err == nil && m.cur != nil && m.cur.res != nil {
				if p := m.cur.res.Diff(); p != nil && idx >= 0 && idx < len(p.Files) {
					f := p.Files[idx]
					if f.NewPath != "" {
						return f.NewPath
					}
					return f.OldPath
				}
			}
			return l.Text
		}
	}
	return l.URL
}

func sortByLine(order []int, links []render.Link) {
	// Insertion sort: links are mostly in line order already.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && links[order[j]-1].Line < links[order[j-1]-1].Line; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
}

// findNext moves to the next line containing the search term.
func (m *Model) findNext(dir int, fromTop bool) {
	if m.cur == nil || m.findTerm == "" {
		return
	}
	plain := m.cur.res.Plain
	term := strings.ToLower(m.findTerm)
	hdr := m.headerLines()
	start := m.matchLine
	if fromTop || start < 0 {
		start = m.vp.YOffset() - hdr - dir
		if fromTop {
			start = -1
			if dir < 0 {
				start = len(plain)
			}
		}
	}
	for i := 1; i <= len(plain); i++ {
		idx := ((start+dir*i)%len(plain) + len(plain)) % len(plain)
		if strings.Contains(strings.ToLower(plain[idx]), term) {
			m.matchLine = idx
			if m.visual.active {
				m.visual.cursor = textPoint{idx, 0}
				for pos := range plain[idx] {
					if _, ok := foldMatchAt(plain[idx], pos, m.findTerm); ok {
						m.visual.cursor.col = utf8.RuneCountInString(plain[idx][:pos])
						break
					}
				}
			}
			m.refresh()
			m.vp.SetYOffset(max(idx+hdr-m.vp.Height()/3, 0))
			m.setStatus(fmt.Sprintf("/%s  line %d", m.findTerm, idx+1), false)
			return
		}
	}
	m.matchLine = -1
	m.refresh()
	m.setStatus("not found: "+m.findTerm, true)
}

// View renders the screen.
func (m Model) View() tea.View {
	if m.width == 0 {
		v := tea.NewView("")
		v.AltScreen = true
		return v
	}
	title := "bobo"
	if m.cur != nil && m.cur.res != nil {
		view := m.cur.res.Mode.String()
		if m.cur.source {
			view = "source (DOM)"
			if m.cur.servedView {
				view = "source (served)"
			}
		}
		title = fmt.Sprintf("bobo · %s%s · %s", view, m.cur.snapshot.label(), m.cur.url)
		if m.feedPage {
			title = fmt.Sprintf("bobo · feeds · %d unread", m.feedUnread)
		}
	}
	bar := styleBar.Width(m.width).Render(truncate(" "+title, m.width))
	rows := []string{bar}
	if len(m.tabs) > 1 {
		rows = append(rows, styleBar.Width(m.width).Render(truncate(m.tabStrip(m.width), m.width)))
	}

	var bottom string
	vp := m.vp
	switch {
	case m.signingIn:
		bottom = styleDim.Render(truncate("signing in in Chrome window…", m.width))
	case m.inputKind != inputNone:
		bottom = m.input.View()
		if m.inputKind == inputOpen {
			if list := m.compl.lines(m.width); len(list) > 0 {
				vp.SetHeight(max(vp.Height()-len(list), 1))
				bottom = lipgloss.JoinVertical(lipgloss.Left, append([]string{bottom}, list...)...)
			}
		}
	case m.loading:
		target := m.loadingTo
		if m.followedPage != "" {
			target = m.followedPage
		}
		text := "loading " + target
		if target == formUpdate {
			text = "updating form"
		}
		bottom = styleDim.Render(truncate(text+" … (esc cancels)", m.width))
	default:
		right := ""
		if m.tourLen > 0 {
			right = fmt.Sprintf(" tour %d", m.tourLen)
		}
		if m.cur != nil {
			right += fmt.Sprintf(" %3.0f%%", m.vp.ScrollPercent()*100)
		}
		left := m.status
		if repo := m.localGitStatus(); repo != "" {
			left = repo + " · " + left
		}
		if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.PDF && !m.statusErr {
			pages := fmt.Sprintf("PDF · %d pages", m.cur.res.Pages)
			if left != "" {
				pages += " · " + left
			}
			left = pages
		}
		if m.cur != nil && m.cur.page != nil && m.cur.page.Cached {
			badge := "cached " + cacheAge(m.cur.page.FetchedAt) + " ago"
			if left != "" {
				left = badge + " · " + left
			} else {
				left = badge
			}
		}
		if left == "" {
			left = "? help"
		}
		if m.watch != nil && !m.watch.live {
			left = spinnerFrames[m.watch.frame%len(spinnerFrames)] + " waiting for sign-in… (esc stops) · " + left
		}
		left = m.popupLabel() + left
		if m.cur != nil && m.cur.rule.ID != "" {
			left = "[rule: " + render.Sanitize(m.cur.rule.ID) + "] " + left
		}
		left = truncate(left, max(m.width-len(right), 0))
		if m.statusErr {
			left = styleErr.Render(left)
		} else {
			left = styleDim.Render(left)
		}
		gap := max(m.width-lipgloss.Width(left)-len(right), 0)
		bottom = left + strings.Repeat(" ", gap) + styleDim.Render(right)
	}

	var body string
	if m.stdinPending && m.cur == nil {
		body = styleDim.Render("reading from stdin…")
	} else if m.inputKind == inputFollow || m.inputKind == inputDiffFiles {
		body = m.followView()
	} else {
		body = vp.View()
	}
	rows = append(rows, body, bottom)
	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, rows...))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.cur != nil && m.cur.res != nil {
		v.WindowTitle = "bobo: " + m.cur.res.Title
	}
	return v
}

func (m Model) tabStrip(width int) string {
	if len(m.tabs) < 2 || width < 1 {
		return ""
	}
	fixed := 2 * (len(m.tabs) - 1)
	for i, tab := range m.tabs {
		fixed += lipgloss.Width(fmt.Sprintf("%d:", i+1))
		if i == m.activeTab {
			fixed += 2
		}
		if tab.changed {
			fixed += lipgloss.Width("•")
		}
	}
	budget := max((width-fixed)/len(m.tabs), 1)
	labels := m.tabLabels(budget)
	if lipgloss.Width(strings.Join(labels, "  ")) <= width {
		return strings.Join(labels, "  ")
	}

	labels = m.tabLabels(1)
	active := m.activeTab
	if active < 0 || active >= len(labels) {
		active = 0
	}
	start, end := active, active+1
	windowWidth := func(from, to int) int {
		parts := make([]string, 0, to-from+2)
		if from > 0 {
			parts = append(parts, "‹")
		}
		parts = append(parts, labels[from:to]...)
		if to < len(labels) {
			parts = append(parts, "›")
		}
		return lipgloss.Width(strings.Join(parts, " "))
	}
	for {
		grew := false
		if start > 0 && windowWidth(start-1, end) <= width {
			start--
			grew = true
		}
		if end < len(labels) && windowWidth(start, end+1) <= width {
			end++
			grew = true
		}
		if !grew {
			break
		}
	}
	parts := make([]string, 0, end-start+2)
	if start > 0 {
		parts = append(parts, "‹")
	}
	parts = append(parts, labels[start:end]...)
	if end < len(labels) {
		parts = append(parts, "›")
	}
	return strings.Join(parts, " ")
}

func (m Model) tabLabels(titleWidth int) []string {
	labels := make([]string, 0, len(m.tabs))
	for i, tab := range m.tabs {
		title := "new"
		if tab.cur != nil && tab.cur.res != nil {
			title = singleLine(tab.cur.res.Title)
			if title == "" {
				title = tab.cur.url
			}
		}
		label := fmt.Sprintf("%d:%s", i+1, truncate(title, titleWidth))
		if tab.changed {
			label += "•"
		}
		if i == m.activeTab {
			label = "[" + label + "]"
		}
		labels = append(labels, label)
	}
	return labels
}

func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

const welcomeText = `bobo — a reader-mode terminal browser

Press o to open a URL, a file path, or a search.
Press ? for keys, q to quit.`

const helpText = `Keys

  ctrl+t           open a new tab with the URL prompt
  I / shift+enter  open the selected link in a new background tab (or alt+enter)
  d                close tab    u   reopen closed tab
  z / Z            next / previous tab
  alt+1 / alt+9    select tab by number
  o / O / ctrl+l   open URL, existing path or search (O and ctrl+l prefill)
                   up/down or tab pick from history; enter opens it
  gh               go to the configured home page (home: by default)
  H  backspace     back            L   forward
  R                fetch fresh     r   toggle reader / page view
                   (online only)   (Markdown, Org, source, diff: formatted / raw; forge URLs toggle to web;
                                   PDF: reflowed / kept columns)
  T                toggle live updates for this page
  J / K            next / previous commit in a pull request
  p                pick all changes, a commit, or changes since a version
  X                hand off a pull request review to gh or the web page
  A                open Wayback copy of selected link or current page
  U                open source as served by the server
  E                export current view as Org, with publication date and site when known
  C                export and open in Emacs (BOBO_EMACSCLIENT)
  \                switch between served source and captured DOM (search with /)
  S                save the captured DOM as HTML (asks for the path)
  esc              cancel load, stop live updates or sign-in wait, clear selection

  j k  ↑ ↓         scroll a line
  space  b         page down / up   ctrl+d ctrl+u   half page
  g  G             top / bottom
  +  -  =          widen / narrow by 4 columns / reset width
  c                toggle centered text (-center, BOBO_CENTER, general.center)

  tab  shift+tab   select next / previous link or control (also ] and [)
  ]] / [[          next / previous page (repeat the bracket within 500 ms)
                   in PDFs, jump to the next / previous page heading
                   in diffs, jump to the next / previous file
  } / {            next / previous change hunk in a diff
  F                filter and jump to a file in a diff
  s                toggle split / unified diff view (split needs 140 columns)
  W                hide / show whitespace-only diff changes
  J / K            next / previous commit in a git range or file history
  p                pick a local commit or PR version
  D                show local changes or forge file history; on directories, all repo changes
  gl               open local file or directory history
  gc               send current web page to org-protocol
  enter            open the selected link or control
  *                toggle current-page bookmark; on home: or bookmarks:, remove selected
  f  or a digit    follow by number or filter by link text or URL
                   tab or up/down selects a match; enter opens; esc cancels
  y                copy the selected link, or the page URL
  i                page info: URL, canonical, date, words, status, feeds
                   in it, a subscribes; y copies; s runs the external command
  -feeds           open the feed reader; feeds:all includes read entries
  home:            start page; bookmarks: lists saved pages
  -feeds-import    import OPML; -feeds-export exports OPML
  -dump feeds:     print unread entries; -json emits JSON
  t                queue links to read later: 3, 3-5, 3,7 or * for all
  .                open the next queued link and remove it from the tour
  x                open the selected link or page URL with BOBO_OPENER
  |                pipe the view (or visual selection) to a shell command
  ! then 1-9       run a command from [commands]; ctrl+c cancels one
  v                cursor: move without selecting; v again selects text, V lines
  V                select whole lines; esc drops a selection, esc again exits
  h j k l          move the cursor; w b e words; 0 $ line edges
  gg G             cursor to top / bottom; ctrl+d ctrl+u half page; / moves to a find
  gd               in source code, go to the definition under the cursor (normal mode uses the first visible line)
  gr               in source code, show references grouped by file; follow a link, H returns
  gb               open the commit that last changed a local source line
  y / Y / M        yank selection as text / Org quote / Markdown quote
                   strips link markers unless -yank-markers is set
  a                append selection as an Org quote to the inbox file
  c                send selection to org-protocol as the body
  paste            insert into prompt; without a prompt, open an http(s) URL
  ctrl+s           fill only in form editor (enter submits)
  ctrl+enter       submit textarea (enter adds newline)
  P                log in with a password manager (fills and submits the form)
  B                sign in in visible Chrome with a persistent profile
  ctrl+w           switch between a sign-in popup and the page that opened it
                   [popup] in the status line marks the popup

  /                find on page    n  N   next / previous match
  ?                toggle help     q      quit

Input that is not a URL or file opens a web search.
"wk: typewriter" searches with a keyword (ddg wk gh go, or your config).
Markdown and Org format headings, tables and code. -colors controls highlighting.
PDFs need Poppler. Use -pdf-layout to keep columns.
Reopened pages resume where you stopped; -private turns history off.
Supporting terminals show page loading and can reopen the last page after restart.
Set [general] terminal_status = false to turn terminal reports off.
A [rule: …] label shows the matching [[site]] rule from config.toml.

CLI dumps
  -dump -format md    unwrapped Markdown with numbered link references
  -dump -format html  the captured DOM after scripts; -select limits it
  -dump -json         Markdown, plain text, links, and page metadata
  -max-chars N        cap each dump body at a line boundary
  -offset K           resume at a character offset`

// firstSet returns a if it is not empty, else b.
func firstSet(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
