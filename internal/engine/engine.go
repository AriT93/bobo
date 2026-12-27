// Package engine defines what bobo needs from a web engine. It holds only
// neutral types and interfaces; each backend lives in its own package and is
// listed in a Registry.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/docs"
)

// Default is the engine used when none is chosen. Warm requests and cache
// entries that name no engine belong to it.
const Default = "chrome"

// NameOrDefault returns name, or Default when name is empty.
func NameOrDefault(name string) string {
	if name == "" {
		return Default
	}
	return name
}

// Backend describes an engine that can be started. Nil functions mark
// features the engine lacks. These are fields, not methods of a running
// engine, because bobo needs them while no engine runs.
type Backend struct {
	Name string
	// UserAgent is sent when bobo fetches inline images itself.
	UserAgent string
	// Open starts a private engine with one session. Closing the session
	// stops the engine. On error the Session must be a nil interface.
	Open func(Options) (Session, error)
	// Start starts an engine for the warm server. Nil: no -serve.
	Start func(Options) (Engine, error)
	// ResolveProfile turns a -profile value into a private directory; ""
	// stays "". Engines must not share a directory. Nil: no profiles.
	ResolveProfile func(string) (string, error)
	// CheckProfileInUse names the process holding a profile, if any.
	CheckProfileInUse func(dir string) (*ProfileInUseError, error)
	// LoginNotice describes a borrowed browser before launch.
	LoginNotice func(Options) (string, error)
	// VisibleLogin waits for the window to close. No other engine may hold
	// the profile. Nil means no -login.
	VisibleLogin func(ctx context.Context, opts Options, url string) error
}

// Engine is a running engine that hands out isolated sessions.
type Engine interface {
	// NewSession opens a session that shares no cookies, cache or storage
	// with any other session.
	NewSession(Options) (Session, error)
	Alive() bool
	Close()
}

// Session is one page target. Every backend supports these methods. Calls
// can come from several goroutines. Features beyond these are the optional
// interfaces below; find them with a type assertion on the Session itself,
// not on a wrapper.
type Session interface {
	// LoadWaitFor navigates to url and captures the page once it settles,
	// or once waitFor, a CSS selector, matches when it is not empty. No
	// match within timeout gives a *WaitForError; a selector that is not
	// valid CSS gives ErrBadSelector.
	LoadWaitFor(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*Page, error)
	// LoadFresh is LoadWaitFor without the engine's own caches.
	LoadFresh(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*Page, error)
	// Snapshot captures the result of an action. It waits for a navigation
	// the action began.
	Snapshot(ctx context.Context, timeout, settle time.Duration) (*Page, error)
	// Capture captures the current page without waiting for a navigation.
	Capture(ctx context.Context, settle time.Duration) (*Page, error)
	// CurrentURL is the live URL, which can differ from the last Page.
	CurrentURL(ctx context.Context) (string, error)
	// Private reports whether the session may carry state from a profile,
	// sign-in or form. Its pages must not come from the disk cache.
	Private() bool
	Close()
}

// Tabs opens more targets that share cookies and storage with the session.
type Tabs interface {
	NewTab(id uint64) (Session, error)
}

// Forms reads and changes the controls of the live page.
type Forms interface {
	FormFields(ctx context.Context) ([]Field, error)
	// FillField writes only into the document f was scanned in, and only
	// when its origin is origin. Otherwise it returns ErrFillAborted.
	// Errors never contain text.
	FillField(ctx context.Context, origin string, f Field, text string) error
	// Submit submits the form owning f under the same document check.
	Submit(ctx context.Context, origin string, f Field) error
	// Activate clicks a control or selects an option.
	Activate(ctx context.Context, f Field, option *string) error
}

// Waiter waits for changes on the live page without navigating.
type Waiter interface {
	// WaitChange returns at the next navigation, tab change or, from
	// textAfter on, change of the visible text.
	WaitChange(ctx context.Context, textAfter time.Time) (Change, error)
	// WaitNavigation ignores text changes and gives up after timeout.
	WaitNavigation(ctx context.Context, timeout time.Duration) (Change, error)
	// WaitFor waits until an element matches selector.
	WaitFor(ctx context.Context, selector string, timeout time.Duration) error
}

// Popups follows windows that a page opens.
type Popups interface {
	HasPopup() bool
	InPopup() bool
	// TogglePopup switches between the newest popup and its opener and
	// reports whether the popup is now active.
	TogglePopup() bool
	// SetTabID sets the UI tab named in this session's later events.
	SetTabID(id uint64)
}

// LocalAccess lets an origin reach this computer for the rest of the session.
type LocalAccess interface {
	AllowLocalAccess(origin string) error
}

// SVGRasterizer draws an SVG as PNG without running its scripts or loading
// anything it refers to.
type SVGRasterizer interface {
	RasterizeSVG(ctx context.Context, data []byte) ([]byte, error)
}

// PDFLayout chooses, for later loads, whether PDFs keep their columns.
type PDFLayout interface {
	SetPDFLayout(on bool)
}

// Options configures an engine process or a session.
type Options struct {
	LoginCapture *LoginCapture
	LoginBrowser string
	LoginReport  func(string)
	Version      string // bobo version for an external helper
	TabID        uint64
	Documents    docs.Options
	// AllowHeavyResources disables default blocking of image, media and
	// font requests. It does not affect bobo's own inline image fetching.
	AllowHeavyResources bool
	// ExecPath is the engine's binary. Empty means auto-detect.
	ExecPath string
	// NoSandbox turns off the engine's sandbox (needed when running as root).
	NoSandbox bool
	// UserAgent overrides the default user agent when non-empty.
	UserAgent string
	// ProfileDir keeps cookies and storage between runs. Empty means an
	// ephemeral profile. Use Backend.ResolveProfile.
	ProfileDir string
	// Log receives engine diagnostics. Nil discards them, which keeps
	// stray output from corrupting the terminal UI.
	Log io.Writer
	// Auth answers HTTP authentication challenges. Nil cancels them.
	Auth AuthHandler
	// AuthBlocked is told about challenges refused without a prompt because
	// they did not come from the top-level page's own document request.
	// Only used together with Auth.
	AuthBlocked func(AuthChallenge)
	// LocalAccess lists origin patterns, such as "https://*.okta.com",
	// that may reach services on this computer (Okta FastPass). Empty
	// allows none unless the user approves one (AllowLocalAccess).
	LocalAccess []string
	// OnEvent is told about popups, app links and blocked local access. It
	// is called from an engine goroutine and must not block for long. Nil
	// drops events.
	OnEvent func(Event)
}

// Page is the post-script state of a loaded page.
type Page struct {
	Fields          []Field // Controls bound to the captured document; passwords carry no value.
	URL             string  // final URL after redirects
	Title           string
	HTML            string // serialized DOM after scripts ran
	ServedSource    string // main document response body before scripts ran
	ServedCaptured  bool
	ServedTruncated bool
	ResponseHeaders map[string]string // safe main document response headers
	ViewSource      bool
	// Elapsed is the time from navigation start to DOM capture.
	Elapsed time.Duration
	// HTTPStatus is the status of the main document response; 0 if unknown.
	HTTPStatus int
	// Settled reports that the DOM-stability wait ended because the DOM was
	// stable, not because the settle window expired. True when a WaitFor
	// selector matched.
	Settled bool
	// ClientNavigated reports a URL change made through the History API
	// while Snapshot waited for an action result without a document load.
	ClientNavigated bool
	// NeedsScript reports that an engine which runs no script saw a page
	// that looks built by scripts.
	NeedsScript bool
	// Doc describes a Markdown, Org or other converted document; HTML holds
	// the converted page. The zero value is a web page.
	Doc docs.Info
	// FetchedAt records the time of the capture, even when read from disk.
	FetchedAt time.Time
	Cached    bool
	// CacheExcluded marks captures from private sessions or browser actions.
	CacheExcluded bool
}

// ErrBadSelector marks a WaitFor selector that is not valid CSS.
var ErrBadSelector = errors.New("invalid CSS selector")

// WaitForError reports that the WaitFor selector never matched.
type WaitForError struct {
	Selector string
	Timeout  time.Duration
}

func (e *WaitForError) Error() string {
	return fmt.Sprintf("selector %q did not appear within %s", e.Selector, e.Timeout)
}

// ProfileInUseError identifies the process holding a persistent profile.
type ProfileInUseError struct {
	Dir, Command string
	PID          int
}

func (e *ProfileInUseError) Error() string {
	name := e.Command
	if name == "" {
		name = "another process"
	}
	return fmt.Sprintf("the profile %s is in use by %s (pid %d). Close it, or run with -profile \"\" for a temporary profile", e.Dir, name, e.PID)
}

// Registry lists the engines a bobo binary contains.
type Registry []Backend

// Names returns the engine names in order.
func (r Registry) Names() []string {
	names := make([]string, len(r))
	for i, b := range r {
		names[i] = b.Name
	}
	slices.Sort(names)
	return names
}

// Lookup returns the named engine. The error lists the valid names.
func (r Registry) Lookup(name string) (Backend, error) {
	for _, b := range r {
		if b.Name == name {
			return b, nil
		}
	}
	return Backend{}, fmt.Errorf("unknown engine %q; valid engines: %s", name, strings.Join(r.Names(), ", "))
}

// UserAgent identifies bobo to sites.
const UserAgent = "Mozilla/5.0 (compatible; bobo)"
