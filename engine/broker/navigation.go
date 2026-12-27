package broker

import (
	"encoding/json"
	"io"
	"regexp"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// The content types of the three encodings of a form, as engine/web writes
// them.
var formType = regexp.MustCompile(`^(application/x-www-form-urlencoded|text/plain|multipart/form-data; boundary=----BoboFormBoundary[0-9a-z]{1,32})$`)

// checkNavigation refuses what no honest process sends.
func checkNavigation(n ipc.Navigation) error {
	switch {
	case n.Method != "GET" && n.Method != "POST":
		return ipc.Violation("navigation method")
	case len(n.URL) > ipc.MaxNavigationURL || len(n.Body) > ipc.MaxNavigationBody:
		return ipc.Violation("navigation size")
	case n.Method == "GET" && (len(n.Body) > 0 || n.ContentType != ""):
		return ipc.Violation("navigation body")
	case n.TooLarge && (n.Method != "POST" || len(n.Body) > 0):
		return ipc.Violation("navigation body")
	case n.Method == "POST" && !formType.MatchString(n.ContentType):
		return ipc.Violation("navigation content type")
	}
	return nil
}

// navigate hands a checked navigation on. That of a document in a frame is up to
// the group.
func (p *Page) navigate(n ipc.Navigation) {
	if p.main() != p {
		if !n.TooLarge {
			p.frame.g.navigate(p, ipc.FrameNavigation{Frame: p.frame.id, Navigation: n}, nil)
		}
		return
	}
	p.wish(p, n)
}

// postNavigation takes a form that is too long for an event. A process sends
// one at a time and waits for the reply.
func (p *Page) postNavigation(params json.RawMessage, body io.Reader) error {
	var n ipc.Navigation
	if err := ipc.Decode(params, &n); err != nil {
		return err
	}
	if n.Method != "POST" || n.Body != nil || n.TooLarge {
		return ipc.Violation("form navigation")
	}
	if err := checkNavigation(n); err != nil {
		return err
	}
	if !p.posting.CompareAndSwap(false, true) {
		return ipc.Violation("two forms at one time")
	}
	defer p.posting.Store(false)
	if !p.posts.take() {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(body, ipc.MaxFormBody+1))
	if err != nil {
		return err
	}
	if len(b) > ipc.MaxFormBody {
		return ipc.Violation("navigation size")
	}
	n.Body = b
	p.navigate(n)
	return nil
}

// bucket bounds how often something happens: rate times each second after a
// burst. The zero value is for 20 after 100.
type bucket struct {
	mu          sync.Mutex
	rate, burst float64
	used        float64
	at          time.Time
}

func (b *bucket) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.burst == 0 {
		b.rate, b.burst = 20, 100
	}
	now := time.Now()
	if !b.at.IsZero() {
		b.used = max(b.used-now.Sub(b.at).Seconds()*b.rate, 0)
	}
	b.at = now
	if b.used >= b.burst {
		return false
	}
	b.used++
	return true
}
