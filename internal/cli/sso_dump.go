package cli

import (
	"fmt"
	"io"
	"sync"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/render"
)

// dumpEvents reports browser events on a dump's stderr. Events arrive on
// browser goroutines, so every write to the stream goes through it. After
// close it drops events, so a daemon response is not written to late.
type dumpEvents struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func newDumpEvents(w io.Writer) *dumpEvents { return &dumpEvents{w: w} }

func (d *dumpEvents) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.w.Write(p)
}

// handle is the engine.Options.OnEvent hook. It never prints a full app
// link, which can carry a token.
func (d *dumpEvents) handle(e engine.Event) {
	var line string
	switch e.Kind {
	case engine.EventAppLink:
		line = "bobo: app link: " + render.Sanitize(engine.AppLinkLabel(e.URL))
	case engine.EventPopupIgnored:
		line = "bobo: popup ignored: a popup opened another popup"
	case engine.EventLocalAccess:
		line = fmt.Sprintf("bobo: %s wants to reach apps on this computer (Okta FastPass); add it to [sso] local_access to allow it", render.Sanitize(e.URL))
	default:
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		fmt.Fprintln(d.w, line)
	}
}

func (d *dumpEvents) close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
}
