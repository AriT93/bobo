// Package warm lets short-lived bobo processes share one warm Chromium.
//
// A daemon (bobo -serve) owns the browser and listens on a Unix socket in a
// per-user 0700 directory. A -dump client sends one size-limited JSON
// Request and reads one JSON Response. Live loads use a fresh browser
// context per request, with no retained credentials. Chromium's DevTools
// port is never exposed.
package warm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/siterules"
)

const (
	// MaxRequest caps the bytes the daemon reads for one request.
	MaxRequest = 1 << 20
	// MaxResponse caps the bytes a client reads for one response.
	MaxResponse = 256 << 20
	// DefaultIdle is how long the daemon waits with no requests before it exits.
	DefaultIdle = 10 * time.Minute

	socketName = "bobo.sock"
	lockName   = "bobo.lock"
)

// ErrNoDaemon means no usable daemon answered. The caller should fall back
// to a private browser.
var ErrNoDaemon = errors.New("no warm browser daemon")

// Request is one dump or a profile release check. Credentials are present only when the client
// process has them in its environment, and apply only to that request.
type Request struct {
	URLs       []string      `json:"urls"`
	Batch      bool          `json:"batch"`
	Page       bool          `json:"page"`
	Width      int           `json:"width"`
	Timeout    time.Duration `json:"timeout"`
	Settle     time.Duration `json:"settle"`
	WaitFor    string        `json:"wait_for,omitempty"`
	Archive    string        `json:"archive,omitempty"`
	Links      bool          `json:"links"`
	LinksOnly  bool          `json:"links_only"`
	HasSelect  bool          `json:"has_select"`
	Select     string        `json:"select,omitempty"`
	JSON       bool          `json:"json"`
	Markdown   bool          `json:"markdown,omitempty"`
	HTML       bool          `json:"html,omitempty"`
	MaxChars   int           `json:"max_chars,omitempty"`
	Offset     int           `json:"offset,omitempty"`
	AllowHeavy bool          `json:"allow_heavy"`
	AuthUser   *string       `json:"auth_user,omitempty"`
	AuthPass   *string       `json:"auth_pass,omitempty"`
	// AuthOrigins (protocol 10) lists extra origins, or plain-HTTP
	// origins, that may receive AuthUser/AuthPass.
	AuthOrigins []string     `json:"auth_origins,omitempty"`
	ProtocolVer int          `json:"v"`
	Site        *SiteOptions `json:"site,omitempty"`
	// Disk cache fields (protocol 5).
	MaxAge        time.Duration `json:"max_age,omitempty"`
	Offline       bool          `json:"offline,omitempty"`
	CacheDir      string        `json:"cache_dir,omitempty"`
	CacheMaxBytes int64         `json:"cache_max_bytes,omitempty"`

	// PDF conversion fields (protocol 6).
	PDFLayout bool    `json:"pdf_layout,omitempty"`
	Pages     *string `json:"pages,omitempty"`
	PDFToText *string `json:"pdftotext,omitempty"`

	// Control fields (protocol 7).
	Controls bool   `json:"controls,omitempty"`
	Do       string `json:"do,omitempty"`

	// ReleaseProfile (protocol 8) asks the daemon to release any held
	// persistent profile before the client starts visible Chrome.
	ReleaseProfile bool `json:"release_profile,omitempty"`

	// Sign-in fields (protocol 9). WaitLogin is the default for the -do
	// action waitnav; 0 means the built-in default. LocalAccess lists the
	// origins that may reach apps on this computer.
	WaitLogin   time.Duration `json:"wait_login,omitempty"`
	LocalAccess []string      `json:"local_access,omitempty"`

	// Engine (protocol 11) names the engine the client wants. Empty means
	// engine.Default, as in every older request.
	Engine string `json:"engine,omitempty"`
}

// SiteOptions carries the client configuration and flag precedence.
type SiteOptions struct {
	Rules     []siterules.Spec    `json:"rules"`
	Overrides siterules.Overrides `json:"overrides"`
}

// usesCache reports whether any disk cache field is set; those need
// protocol 5.
func (r Request) usesCache() bool {
	return r.MaxAge != 0 || r.Offline || r.CacheDir != "" || r.CacheMaxBytes != 0
}

// usesSignIn reports whether any sign-in field is set; those need
// protocol 9.
func (r Request) usesSignIn() bool {
	return r.WaitLogin != 0 || len(r.LocalAccess) > 0
}

// usesAuth reports whether the request carries credentials. Protocol 10
// daemons refuse Basic auth over plain HTTP and keep it to the batch's first
// origin, so credentials are never sent to an older daemon.
func (r Request) usesAuth() bool {
	return r.AuthUser != nil || r.AuthPass != nil || len(r.AuthOrigins) > 0
}

// ProtocolVersion is bumped when Request or Response change shape.
const ProtocolVersion = 11

// checkEngine refuses a dump meant for another engine than the daemon's. The
// prefix makes clients of any version fall back to a private browser.
func (r Request) checkEngine(daemon string) error {
	want, have := engine.NameOrDefault(r.Engine), engine.NameOrDefault(daemon)
	if r.ReleaseProfile || want == have {
		return nil
	}
	return fmt.Errorf("protocol version %d daemon runs the %s engine, not %s", ProtocolVersion, have, want)
}

// Response carries what the dump would have written, and how it ended.
type Response struct {
	Stdout   []byte `json:"stdout"`
	Stderr   []byte `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	// Error is the message main prints after "bobo:" when ExitCode is not 0.
	Error string `json:"error,omitempty"`
}

// Handler runs one request. It must not retain req after returning.
type Handler func(ctx context.Context, req Request) Response

// Dir returns the per-user runtime directory for the socket:
// $XDG_RUNTIME_DIR/bobo, else $XDG_STATE_HOME/bobo/run, else
// ~/.local/state/bobo/run.
func Dir() (string, error) {
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		return filepath.Join(x, "bobo"), nil
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "bobo", "run"), nil
}

// SocketPath is the daemon socket inside dir.
func SocketPath(dir string) string { return filepath.Join(dir, socketName) }

func errInsecure(path, why string) error {
	return fmt.Errorf("%s is not private (%s)", path, why)
}
