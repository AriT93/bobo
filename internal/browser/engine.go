package browser

import "github.com/AriT93/bobo/internal/engine"

// The engine's neutral types, under the names this package uses.
type (
	Options           = engine.Options
	Page              = engine.Page
	Field             = engine.Field
	Option            = engine.Option
	AuthChallenge     = engine.AuthChallenge
	AuthResponse      = engine.AuthResponse
	AuthHandler       = engine.AuthHandler
	Event             = engine.Event
	Change            = engine.Change
	WaitForError      = engine.WaitForError
	NavWaitError      = engine.NavWaitError
	ProfileInUseError = engine.ProfileInUseError
)

const (
	Navigated       = engine.Navigated
	TextChanged     = engine.TextChanged
	TabChanged      = engine.TabChanged
	ClientNavigated = engine.ClientNavigated

	EventPopupOpened  = engine.EventPopupOpened
	EventPopupClosed  = engine.EventPopupClosed
	EventPopupIgnored = engine.EventPopupIgnored
	EventAppLink      = engine.EventAppLink
	EventLocalAccess  = engine.EventLocalAccess
)

var (
	ErrBadSelector = engine.ErrBadSelector
	ErrFillAborted = engine.ErrFillAborted
)

var (
	_ engine.Engine        = (*Host)(nil)
	_ engine.Session       = (*Browser)(nil)
	_ engine.Tabs          = (*Browser)(nil)
	_ engine.Forms         = (*Browser)(nil)
	_ engine.Waiter        = (*Browser)(nil)
	_ engine.Popups        = (*Browser)(nil)
	_ engine.LocalAccess   = (*Browser)(nil)
	_ engine.SVGRasterizer = (*Browser)(nil)
	_ engine.PDFLayout     = (*Browser)(nil)
)

// Backend is the "chrome" engine.
func Backend() engine.Backend {
	return engine.Backend{
		Name:      "chrome",
		UserAgent: DefaultUserAgent(),
		Open: func(opts Options) (engine.Session, error) {
			b, err := New(opts)
			if err != nil {
				return nil, err // not b: a nil *Browser is a non-nil Session
			}
			return b, nil
		},
		Start: func(opts Options) (engine.Engine, error) {
			h, err := NewHost(opts)
			if err != nil {
				return nil, err
			}
			return h, nil
		},
		ResolveProfile:    ResolveProfile,
		CheckProfileInUse: CheckProfileInUse,
		VisibleLogin:      VisibleLogin,
	}
}
