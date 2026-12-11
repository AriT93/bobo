package browser

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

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

// textHashJS hashes the visible text so a change can be seen without
// copying the text out of the page.
const textHashJS = `(() => {
 const t = document.body ? document.body.innerText : "";
 let h = 0;
 for (let i = 0; i < t.length; i++) h = (Math.imul(h, 31) + t.charCodeAt(i)) | 0;
 return t.length + ":" + h;
})()`

// routeAndTextJS gives the URL, the document's time origin and the text
// hash, one per line. The time origin is new for every document, so a
// reload shows up even before its navigation event is seen.
const routeAndTextJS = `location.href + "\n" + performance.timeOrigin + "\n" + ` + textHashJS

// changeTick is how often WaitChange looks at the page.
var changeTick = 250 * time.Millisecond

// WaitChange watches the active tab without acting on it. It returns when
// a main-frame navigation finishes, when the active tab changes, or when
// the visible text differs from the text at the start. Text changes count
// only from textAfter on, so a caller can limit how often it re-captures a
// page that keeps changing. A navigation counts at once. The error is
// ctx's when it ends first.
func (b *Browser) WaitChange(ctx context.Context, textAfter time.Time) (Change, error) {
	r := b.root()
	switched := r.watchChange()
	a := r.active()
	starts, _ := a.nav.snapshot()
	probe := func() (string, bool) {
		pctx, cancel := context.WithTimeout(a.tab, 2*time.Second)
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		h, err := chromedp.Run(pctx, chromedp.Evaluate[string](routeAndTextJS))
		return h, err == nil
	}
	base, baseOK := probe()
	baseURL := base
	if i := strings.IndexByte(baseURL, '\n'); i >= 0 {
		baseURL = baseURL[:i]
	}
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-switched:
			return TabChanged, nil
		case <-a.tab.Done():
			// The popup closed; the switch follows.
			select {
			case <-switched:
				return TabChanged, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Second):
				return TabChanged, nil
			}
		case <-time.After(changeTick):
		}
		if s, _ := a.nav.snapshot(); s > starts {
			a.waitNavigation(ctx, starts)
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			return Navigated, nil
		}
		if time.Now().Before(textAfter) {
			continue
		}
		h, ok := probe()
		switch {
		case !ok:
		case !baseOK:
			base, baseOK = h, true
		case docID(h) != docID(base):
			a.waitNavigation(ctx, starts)
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			return Navigated, nil
		case routeURL(h) != baseURL:
			return ClientNavigated, nil
		case h != base:
			return TextChanged, nil
		}
	}
}

// docID is the time origin line of a routeAndTextJS result.
func docID(v string) string {
	parts := strings.SplitN(v, "\n", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[1]
}

func routeURL(v string) string {
	if i := strings.IndexByte(v, '\n'); i >= 0 {
		return v[:i]
	}
	return v
}

// NavWaitError reports that no navigation came within the wait.
type NavWaitError struct{ Timeout time.Duration }

func (e *NavWaitError) Error() string {
	return fmt.Sprintf("no navigation within %s", e.Timeout)
}

// WaitNavigation waits up to timeout for the active tab to finish a
// main-frame navigation, or for a popup to open or close. Text changes do
// not count. A timeout gives a *NavWaitError.
func (b *Browser) WaitNavigation(ctx context.Context, timeout time.Duration) (Change, error) {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	never := time.Now().Add(100 * 365 * 24 * time.Hour)
	c, err := b.WaitChange(wctx, never)
	if err != nil {
		if ctx.Err() == nil {
			return 0, &NavWaitError{Timeout: timeout}
		}
		return 0, err
	}
	return c, nil
}
