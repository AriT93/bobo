package broker

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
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

// navigate resolves a checked navigation and hands it on.
func (p *Page) navigate(n ipc.Navigation) {
	u, err := url.Parse(n.URL, p.url)
	if err != nil || len(u.Href()) > ipc.MaxNavigationURL {
		return
	}
	if u.Protocol() != "http:" && u.Protocol() != "https:" {
		if n.Method != "GET" || !engine.AppScheme(n.URL) || strings.IndexFunc(n.URL, unicode.IsControl) >= 0 {
			return
		}
	}
	n.URL = u.Href()
	if p.b.config.OnNavigate != nil {
		p.b.config.OnNavigate(p, n)
	}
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

// bucket bounds how often something happens: 20 times each second after a
// burst of 100.
type bucket struct {
	used float64
	at   time.Time
}

func (b *bucket) take() bool {
	now := time.Now()
	if !b.at.IsZero() {
		b.used = max(b.used-now.Sub(b.at).Seconds()*20, 0)
	}
	b.at = now
	if b.used >= 100 {
		return false
	}
	b.used++
	return true
}
