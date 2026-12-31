// Package web gives a page its DOM, its window and its event loop: it
// implements the interfaces of package api, which package binding shows to
// scripts, on engine/dom and engine/html. README.md has the design.
package web

//go:generate go run ../webidl/webidlgen -package binding -o binding/binding.go -types github.com/AriT93/bobo/engine/web/api -types-o api/api.go idl/dom.idl idl/html.idl idl/uievents.idl idl/other.idl idl/layout.idl idl/selection.idl idl/cssom.idl idl/forms.idl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// Host is what a page needs from outside. The methods are called on the
// goroutine that runs scripts, except Fetch.
type Host interface {
	// Fetch gets a resource. It runs on a goroutine of its own.
	Fetch(ctx context.Context, r Request) (*Response, error)
	// Cookie and SetCookie are document.cookie. HttpOnly cookies never show.
	Cookie() string
	SetCookie(line string)
	// Console shows a message.
	Console(level, text string)
	// Navigate gets the wish of the page to go somewhere else.
	Navigate(n Navigation)
}

// Request is a request for a subresource. The host decides what is allowed.
type Request struct {
	URL, Destination, Mode, Credentials, Integrity, Nonce, ReferrerPolicy string
	Referrer                                                              *string
	ParserInserted                                                        bool
	WorkerURL                                                             string // for in-process hosts, which do not have a broker number
	// The rest is only set for requests of scripts, which have no Destination.
	Method, Cache, Redirect string
	Header                  [][2]string
	Body                    []byte
	Keepalive               bool
}

// Response is the answer to a Request.
type Response struct {
	URL, ContentType         string
	WorkerOrigin, WorkerSelf string
	WorkerPolicies           []string
	WorkerSecure             bool
	Status                   int
	// CrossOrigin tells that the page may not see details of errors in it.
	CrossOrigin bool
	Body        io.ReadCloser
	// For requests of scripts. Type is that of the Fetch Standard, and a
	// missing Header has the content type only.
	Type, StatusText string
	Redirected       bool
	Header           [][2]string
}

// Navigation is a wish to load another document.
type Navigation struct {
	URL, Method string
	Body        string // of a form, not always text
	ContentType string // of the body
	Replace     bool

	ReferrerPolicy string // of an element, only for frames
}

// Options configure a page.
type Options struct {
	AllowHeavyResources bool
	Host                Host
	JS                  js.Options // Loader, OnError and OnRejection are set by New
	Loop                js.LoopOptions
	WorkerTaskLimit     time.Duration // of one task of a worker, 60 seconds by default
	// Setup adds to the realm before the first script. It may be nil.
	Setup func(*Page) error
	// Layout makes the layout of a document, as Rendered does. Without it
	// nothing has a size.
	Layout func(LayoutContext) Layout
	// PaintImages retains bytes from image requests so a later display-list
	// request can decode them without another request. Disabled by default.
	PaintImages bool
	UserAgent   string
	Languages   []string
}

// Limits of a page that do not depend on the options.
const (
	maxScript = 16 << 20 // bytes of an external script
	maxWrites = 21       // document.write inside each other

	maxEvents = 200 // dispatches inside each other
)

// Page is a document with its window and event loop. Those of a process share
// the runtime and the loop. See frames.go.
type Page struct {
	RT     *js.Runtime
	Loop   *js.Loop
	Realm  *js.Realm
	w      *Window
	opt    Options
	all    *agent
	worker *worker
}

// New makes a page with the document about:blank.
func New(opt Options) (*Page, error) {
	p := &Page{opt: opt}
	return p.start()
}

func (p *Page) start() (*Page, error) {
	opt := p.opt
	if p.opt.UserAgent == "" {
		p.opt.UserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) bobo/1.0"
	}
	if len(p.opt.Languages) == 0 {
		p.opt.Languages = []string{"en-US", "en"}
	}
	all := newAgent(p)
	if opt.JS.Budget == nil {
		opt.JS.Budget = js.NewBudget(opt.JS.MemoryLimit)
	}
	p.opt.JS = opt.JS
	jo := opt.JS
	if p.worker == nil {
		closeHost := jo.OnClose
		jo.OnClose = func() {
			all.pool.close()
			if closeHost != nil {
				closeHost()
			}
		}
	}
	jo.Loader = loader{all}
	jo.OnError = func(rl *js.Realm, err error) { all.of(rl).report(err) }
	jo.OnRejection = func(rl *js.Realm, r js.Rejection) { all.of(rl).rejection(rl, r) }
	var err error
	if p.RT, err = js.New(jo); err != nil {
		return nil, err
	}
	lo := opt.Loop
	lo.Render = all.render
	if p.worker != nil {
		lo.Render = nil
		lo.TaskLimit = cmp.Or(opt.WorkerTaskLimit, time.Minute)
		lo.Parent = p.worker.pool.loop
	}
	p.Loop = js.NewLoop(p.RT, lo)
	if p.worker == nil {
		all.pool.loop = p.Loop
	}
	if err = p.RT.Do(p.Context(), p.open); err != nil {
		p.Loop.Detach()
		p.RT.Close()
		return nil, err
	}
	return p, nil
}

// open makes the window of a page and its realm. It runs in Runtime.Do.
func (p *Page) open() error {
	w := newWindow(p)
	p.w, w.frame.win = w, w
	w.rt, w.loop = p.RT, p.Loop
	rl, err := p.RT.NewRealm()
	if err != nil {
		return err
	}
	p.Realm, w.rl = rl, rl
	p.all.windows[rl] = w
	rl.Exposure, rl.Secure = "Window", true
	if p.worker != nil {
		return w.openWorker()
	}
	rl.Data = &bind.Host{Statics: w.statics(), Reactions: &w.reactions, Construct: w.construct}
	if err := w.install(); err != nil {
		return err
	}
	if p.opt.Setup != nil {
		return p.opt.Setup(p)
	}
	return nil
}

// install makes the window the global object.
func (w *Window) install() error {
	rl := w.rl
	if err := binding.Install(rl); err != nil {
		return err
	}
	if err := rl.SetGlobal(binding.Classes["Window"], w); err != nil {
		return err
	}
	if err := w.rt.Pin(w); err != nil {
		return err
	}
	if err := w.installNamed(); err != nil {
		return err
	}
	if err := w.setDocument(dom.NewDocument()); err != nil {
		return err
	}
	return w.installExtras()
}

// setDocument makes d the document of the window.
func (w *Window) setDocument(d *dom.Document) error {
	old := w.doc
	w.stopWorkers()
	w.adoptDocument(d)
	d.Info.View = &w.own
	w.hook(d)
	w.doc = w.obj(d).(*document)
	w.resetSheets()
	if _, err := binding.Classes.Wrap(w.rl, w.doc); err != nil {
		return err
	}
	if err := w.rt.Pin(w.doc); err != nil {
		return err
	}
	if old != nil {
		old.n.Info.View = nil
		w.rt.Unpin(old)
	}
	return nil
}

// adoptDocument ties a document without a window to the page.
func (w *Window) adoptDocument(d *dom.Document) *dom.Document {
	d.Info.Host = w
	d.Info.InitInertDocument = func(inert *dom.Document) { w.adoptDocument(inert) }
	w.hookInert(d)
	return d
}

// ex makes a DOMException of an error of the DOM.
func ex(err error) error {
	var e dom.Exception
	if errors.As(err, &e) {
		return idl.NewDOMException(string(e), "%s", messages[e])
	}
	return err
}

var messages = map[dom.Exception]string{
	dom.HierarchyRequestError: "the node cannot be inserted there",
	dom.NotFoundError:         "the node is not a child of this one",
	dom.InvalidCharacterError: "the name or data has an invalid character",
	dom.NamespaceError:        "the namespace does not allow this name",
	dom.NotSupportedError:     "the operation is not supported",
	dom.InUseAttributeError:   "the attribute belongs to another element",
	dom.IndexSizeError:        "the offset is out of range",
	dom.InvalidStateError:     "the object is in the wrong state",
	dom.InvalidNodeTypeError:  "the node has the wrong type",
	dom.WrongDocumentError:    "the nodes are in different trees",
}

func syntaxError(format string, args ...any) error {
	return idl.NewDOMException("SyntaxError", format, args...)
}

func notSupported(what string) error {
	return idl.NewDOMException("NotSupportedError", "%s is not supported", what)
}

// Describe is the text of an error for people.
func Describe(err error) string {
	var e *js.Exception
	if errors.As(err, &e) && e.Stack != "" {
		return e.Error() + "\n" + strings.TrimRight(e.Stack, "\n")
	}
	return strings.TrimPrefix(err.Error(), "uncaught ")
}

// position finds the place of an error in a stack.
func position(stack string) (file string, line, col uint32) {
	for l := range strings.Lines(stack) {
		l = strings.TrimSpace(l)
		if i := strings.LastIndexByte(l, '('); i >= 0 {
			l = strings.TrimSuffix(l[i+1:], ")")
		} else {
			l = strings.TrimPrefix(l, "at ")
		}
		var c, n uint32
		i := strings.LastIndexByte(l, ':')
		if i < 0 {
			continue
		}
		if _, err := fmt.Sscan(l[i+1:], &c); err != nil {
			continue
		}
		rest := l[:i]
		if j := strings.LastIndexByte(rest, ':'); j >= 0 {
			if _, err := fmt.Sscan(rest[j+1:], &n); err == nil {
				return rest[:j], n, c
			}
		}
		return rest, c, 0
	}
	return "", 0, 0
}

// base is the document base URL.
func (w *Window) base(d *dom.Document) *url.URL {
	fallback, err := url.Parse(cmp.Or(d.Info.Base, d.Info.URL), nil)
	if err != nil {
		fallback, _ = url.Parse("about:blank", nil)
	}
	if b := w.baseElement(d); b != nil {
		href, _ := b.GetAttributeNS("", "href")
		if u, err := url.Parse(js.USVString(href), fallback); err == nil && u.Protocol() != "data:" && u.Protocol() != "javascript:" {
			return u
		}
	}
	return fallback
}

func (w *Window) resolve(d *dom.Document, ref string) (*url.URL, error) {
	return url.Parse(js.USVString(ref), w.base(d))
}

func ptr[T any](v T) *T { return &v }

// opt gives nil for an empty string, as for namespaces.
func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
