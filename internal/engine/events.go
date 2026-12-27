package engine

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// EventKind names a browser event that the caller may want to report.
type EventKind int

const (
	// EventPopupOpened: a page opened a popup after an action, and the
	// browser now works in the popup.
	EventPopupOpened EventKind = iota + 1
	// EventPopupClosed: the popup closed; the browser works in the opener.
	EventPopupClosed
	// EventPopupIgnored: a popup opened by a popup. bobo follows one level.
	EventPopupIgnored
	// EventAppLink: the page tried to open a link in another app, such as
	// com-okta-authenticator: or msauth:. URL is the full link.
	EventAppLink
	// EventLocalAccess: the engine refused a request from a page to this
	// computer or the local network. URL is the page's origin. Reported
	// once per origin. Approve it with AllowLocalAccess.
	EventLocalAccess
)

// Event is delivered to Options.OnEvent from a browser goroutine.
type Event struct {
	Kind  EventKind
	URL   string
	TabID uint64
	// Session is the popup, for popup events that have one.
	Session Session
}

// AppLinkLabel shortens an app link for display: the scheme and host, or
// the scheme and the first 40 characters after it. The query and fragment,
// which can carry tokens, are dropped. Control characters are removed.
func AppLinkLabel(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, raw)
	scheme, rest, _ := strings.Cut(raw, ":")
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(scheme) + "://" + u.Host
	}
	if utf8.RuneCountInString(rest) > 40 {
		rest = string([]rune(rest)[:40])
	}
	return strings.ToLower(scheme) + ":" + rest
}

// Scheme returns the lower-case scheme of raw, or "".
func Scheme(raw string) string {
	s, _, ok := strings.Cut(raw, ":")
	if !ok {
		return ""
	}
	return strings.ToLower(s)
}

// Change is what WaitChange saw on the page.
type Change int

const (
	// Navigated: a main-frame navigation finished loading.
	Navigated Change = iota + 1
	// TextChanged: the visible text changed in place.
	TextChanged
	// TabChanged: a popup opened or closed, or the user switched tabs.
	TabChanged
	// ClientNavigated: history changed the URL without a document load.
	ClientNavigated
)

func (c Change) String() string {
	switch c {
	case Navigated:
		return "navigated"
	case TextChanged:
		return "text changed"
	case TabChanged:
		return "tab changed"
	case ClientNavigated:
		return "client navigation"
	}
	return "none"
}

// NavWaitError reports that no navigation came within the wait.
type NavWaitError struct{ Timeout time.Duration }

func (e *NavWaitError) Error() string {
	return fmt.Sprintf("no navigation within %s", e.Timeout)
}

// AppScheme reports whether raw navigates outside the browser: anything but
// http(s), data, about, and the browser's own schemes.
func AppScheme(raw string) bool {
	i := strings.IndexByte(raw, ':')
	if i <= 0 {
		return false
	}
	scheme := strings.ToLower(raw[:i])
	for j, r := range scheme {
		if !(r >= 'a' && r <= 'z' || j > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	switch scheme {
	case "http", "https", "data", "about", "blob", "javascript", "file", "filesystem",
		"chrome", "chrome-error", "chrome-extension", "chrome-untrusted", "devtools", "ws", "wss":
		return false
	}
	return true
}
