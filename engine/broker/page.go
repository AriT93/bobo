package broker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
)

// Page is a document: the main one of a page of bobo, or one in a frame. It
// shares its process with others of its origin.
type Page struct {
	uploadMu sync.Mutex
	uploads  map[string]int64
	dbID     uint64
	worker   *worker
	dbBusy   atomic.Bool
	static   bool
	source   []byte
	headers  map[string]string
	noStore  bool
	b        *Broker

	// Facts about the document. The content process has no say in them. They do
	// not change once the document is in a frame.
	url    *url.URL
	self   *url.URL // that gave the origin, if it is not url
	origin string
	space  fetch.AddressSpace
	policy fetch.ReferrerPolicy
	flags  csp.Sandbox
	opened openerPolicy

	// About the documents around it.
	topSite  string // "" for one without a site
	foreign  bool   // the document, or one around it, is not of the site of the top
	tls      bool   // it, or one around it, came by https
	insecure bool   // one around it is not a secure context

	policies csp.List
	status   int
	tab      uint64
	content  ipc.LoadParams
	body     io.ReadCloser   // of the document
	ctx      context.Context // ends with the document
	cancel   context.CancelFunc

	*process
	conn   ipc.DocumentConn
	number uint32 // of the document in its process
	frame  *frame
	done   chan struct{} // closed when the document is gone
	reason *PageError    // set before that

	changes changes // guarded by the lock of the store
	storing atomic.Bool
	posting atomic.Bool
	posts   bucket // guarded by posting
	sockets sockets

	kept atomic.Int32 // requests that may outlive the page
}

func (b *Broker) newPage() *Page {
	p := &Page{b: b, done: make(chan struct{}), origin: "null"}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	return p
}

// URL is the address of the document after redirects.
func (p *Page) URL() string { return p.url.Href() }

// Origin is the serialized origin of the document.
func (p *Page) Origin() string { return p.origin }

// Sandbox describes the isolation of the process.
func (p *Page) Sandbox() string {
	if p.process == nil {
		return ""
	}
	return p.process.sandbox
}

// base is the URL that the origin is from. An about:blank document has that of
// the one that made it.
func (p *Page) base() *url.URL {
	if p.self != nil {
		return p.self
	}
	return p.url
}

// area names the storage of the document. Under the site of another top it is
// a separate one.
func (p *Page) area() string {
	if !p.foreign || p.origin == "null" {
		return p.origin
	}
	return p.origin + "^" + p.topSite
}

// sameOrigin compares origins. An opaque one is equal to no other.
func (p *Page) sameOrigin(q *Page) bool {
	return p == q || p != nil && q != nil && p.origin != "null" && p.origin == q.origin
}

// Done is closed when the page is gone.
func (p *Page) Done() <-chan struct{} { return p.done }

// Err tells why the page is gone, or nil.
func (p *Page) Err() error {
	select {
	case <-p.done:
		if p.reason != nil {
			return p.reason
		}
		return nil
	default:
		return nil
	}
}

// Close ends the page, with its frames.
func (p *Page) Close() {
	if p.static {
		p.cancel()
		p.b.forget(p)
		return
	}
	for _, ps := range append(p.frame.g.close(p), p.process) {
		if ps.empty() {
			<-ps.ended
		}
	}
}

// say writes to the console of the page around the document.
func (p *Page) say(level, text string) {
	if top := p.main(); top != nil && p.b.config.OnConsole != nil {
		p.b.config.OnConsole(top, ipc.ConsoleMessage{Level: level, Text: clean(text)})
	}
}

// refused tells that an origin may not reach the local network.
func (p *Page) refused(err error) {
	var local *fetch.LocalError
	if top := p.main(); top != nil && errors.As(err, &local) && p.b.config.OnLocal != nil {
		p.b.config.OnLocal(top, local.Origin)
	}
}

// Eval runs a script and returns its value. A script that throws gives an
// *ipc.Error with the code ipc.CodeException, one that takes too long gives
// ipc.CodeDeadline, and a page that is gone gives a *PageError.
func (p *Page) Eval(ctx context.Context, name, source string) (ipc.Value, error) {
	timeout := p.b.config.Limits.Eval
	if at, ok := ctx.Deadline(); ok {
		timeout = max(time.Until(at), time.Millisecond)
	}
	// An honest process answers at the deadline, so wait a little longer.
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout+p.b.config.Limits.Answer)
	defer cancel()
	defer context.AfterFunc(ctx, func() {
		if ctx.Err() == context.Canceled {
			cancel()
		}
	})()
	var v ipc.Value
	body, err := p.conn.Call(call, ipc.Eval, ipc.EvalParams{Name: name, Timeout: max(timeout.Milliseconds(), 1)}, strings.NewReader(source), &v)
	if body != nil {
		body.Close()
	}
	var e *ipc.Error
	switch {
	case err == nil:
		return v, nil
	case ctx.Err() == context.Canceled:
		return v, ctx.Err()
	case errors.As(err, &e):
		return v, e
	case call.Err() == context.DeadlineExceeded:
		p.fail(ipc.CodeSilent, "")
		<-p.done
		return v, p.reason
	case errors.Is(err, context.DeadlineExceeded): // the process said so
		return v, &ipc.Error{Code: ipc.CodeDeadline, Message: "the script took too long"}
	}
	return v, p.why(err) // for example a script name that is too long
}

func (p *Page) event(method string, params json.RawMessage) error {
	switch method {
	case ipc.Console:
	case ipc.Navigate:
		var n ipc.Navigation
		if err := ipc.Decode(params, &n); err != nil {
			return err
		}
		if err := checkNavigation(n); err != nil {
			return err
		}
		if p.main() != p || p.navigations.take() {
			p.navigate(n)
		}
		return nil
	default:
		return ipc.Violationf("event %.40q", method)
	}
	var m ipc.ConsoleMessage
	if err := ipc.Decode(params, &m); err != nil {
		return err
	}
	switch m.Level {
	case "debug", "error", "info", "log", "warn":
	default:
		return ipc.Violation("console level")
	}
	if top := p.main(); top != nil && p.b.config.OnConsole != nil {
		p.b.config.OnConsole(top, m)
	}
	return nil
}

// wish tells bobo that the main document should go somewhere else, as source
// asks. Nothing else happens.
func (p *Page) wish(source *Page, n ipc.Navigation) {
	u, err := url.Parse(n.URL, source.url)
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
		p.b.config.OnNavigate(p, source, n)
	}
}

func (p *Page) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	if strings.HasPrefix(method, "frame.") {
		v, err := p.frameRequest(method, params, body)
		return v, nil, err
	}
	switch method {
	case ipc.IDB:
		return p.databaseRequest(params, body)
	case ipc.NavigatePost:
		return nil, nil, p.postNavigation(params, body)
	case ipc.StorageRead, ipc.StorageWrite:
		return p.storageRequest(method, params, body)
	case ipc.Fetch:
		return p.fetch(ctx, params, body)
	case ipc.SocketOpen:
		return p.openSocket(ctx, params)
	case ipc.SocketSend:
		return p.sendSocket(params, body)
	case ipc.Cookie, ipc.SetCookie:
		var c ipc.CookieText
		if method == ipc.SetCookie {
			if err := ipc.Decode(params, &c); err != nil {
				return nil, nil, err
			}
		}
		if p.origin == "null" {
			return ipc.CookieText{}, nil, nil
		}
		jar := p.b.config.Client.Jar()
		if method == ipc.SetCookie {
			jar.SetDocumentCookie(p.base(), c.Text, p.cookies()) // the page is not told about a bad one
			return nil, nil, nil
		}
		return ipc.CookieText{Text: jar.DocumentCookie(p.base(), p.cookies())}, nil, nil
	}
	return nil, nil, ipc.Violationf("request %.40q", method)
}

// clean makes text of a content process safe for a terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == ' ' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.ReplaceAll(s, "\t", " "))
}
