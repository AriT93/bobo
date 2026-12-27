// Package broker is the trusted side of bobo-engine. It holds the cookies, does
// all requests and starts one confined content process for each page. It takes
// nothing for granted that a content process says. README.md has the design.
package broker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
)

// Limits bound the content processes. Zero values get the defaults.
type Limits struct {
	content.Limits
	Pages  int           // default 64
	Memory int64         // of one process, as the system counts it; default 1.5 GiB
	Start  time.Duration // until the greeting; default 20 s
	Eval   time.Duration // of a script without a deadline; default 30 s
	// Answer is how long a process may take to answer when an honest one would
	// do so at once. The default is 10 s.
	Answer time.Duration
}

func (l Limits) defaults() Limits {
	def(&l.JSMemory, 512<<20)
	def(&l.WasmMemory, 512<<20)
	def(&l.Memory, 1536<<20)
	def(&l.Kernel, 2*l.Memory)
	def(&l.Task, 10*time.Second)
	def(&l.Overdue, 3*time.Second)
	def(&l.Compile, time.Minute)
	def(&l.Pages, 64)
	def(&l.Start, 20*time.Second)
	def(&l.Eval, 30*time.Second)
	def(&l.Answer, 10*time.Second)
	return l
}

func def[T int | int64 | time.Duration](p *T, v T) {
	if *p <= 0 {
		*p = v
	}
}

// Config configures a Broker.
type Config struct {
	capture bool
	profile string
	Version string
	// Program and Args start a content process. The default is this program with
	// the argument "content".
	Program string
	Args    []string
	// AllowNoSandbox lets pages run without isolation, for development.
	AllowNoSandbox bool
	Client         *fetch.Client
	Limits         Limits
	// OnConsole and OnGone are called for a page in order, on its own
	// goroutines. OnGone comes last, and not for pages that Close ended. They
	// must not block.
	OnConsole func(*Page, ipc.ConsoleMessage)
	OnGone    func(*Page, *PageError)
	// OnNavigate gets the wish of a page to load another document. Nothing
	// else happens. It must not block.
	OnNavigate func(*Page, ipc.Navigation)
	OnLocal    func(*Page, string)
}

// PageError tells why a page is gone. Its code is one of ipc.CodeSandbox and
// the ones after it.
type PageError struct {
	Code   string
	Detail string // for people; it may have text from the content process
}

func (e *PageError) Error() string {
	what := map[string]string{
		ipc.CodeSandbox:  "the page has no sandbox",
		ipc.CodeStart:    "the page's process did not start",
		ipc.CodeScript:   "a script of the page could not be stopped",
		ipc.CodeCompile:  "a WebAssembly module of the page took too long to compile",
		ipc.CodeMemory:   "the page used too much memory",
		ipc.CodeBroken:   "the JavaScript engine failed",
		ipc.CodeCrash:    "the page crashed",
		ipc.CodeSilent:   "the page stopped answering",
		ipc.CodeProtocol: "the page's process broke the protocol",
		ipc.CodeFlood:    "the page's process sent too much",
		ipc.CodeClosed:   "the page was closed",
	}[e.Code]
	if e.Detail != "" {
		what += ": " + e.Detail
	}
	return what
}

// Broker runs pages.
type Broker struct {
	databases databasePool
	storage   *store
	config    Config

	mu     sync.Mutex
	pages  map[*Page]bool
	closed bool

	ctx    context.Context // ends with the broker
	cancel context.CancelFunc
	keep   chan struct{} // one for each request that may outlive its page
	socket chan struct{} // one for each WebSocket of all pages
}

// New makes a broker.
func New(c Config) (*Broker, error) {
	c.Limits = c.Limits.defaults()
	if c.Program == "" {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		c.Program, c.Args = self, []string{"content"}
	}
	if c.Client == nil {
		c.Client = fetch.New(fetch.Config{Private: true, UserAgent: engine.UserAgent})
	}
	b := &Broker{config: c, pages: map[*Page]bool{}, keep: make(chan struct{}, allKeepalives), socket: make(chan struct{}, allSockets)}
	var err error
	b.storage, err = newStore(c.profile)
	if err != nil {
		return nil, err
	}
	if err := b.databases.init(c.profile); err != nil {
		b.storage.close()
		return nil, err
	}
	b.ctx, b.cancel = context.WithCancel(context.Background())
	return b, nil
}

// Open asks for a document and starts a process for it, in which it loads while
// the page can be used already. See Page.Settle.
// "about:blank" is a page with an opaque origin.
func (b *Broker) Open(ctx context.Context, address string) (*Page, error) {
	return b.open(ctx, nil, ipc.Navigation{URL: address})
}
func (b *Broker) open(ctx context.Context, source *Page, n ipc.Navigation) (*Page, error) {
	if n.TooLarge {
		return nil, &ipc.Error{Code: ipc.CodeTooLarge, Message: "the form has too much data to be sent: the limit is 16 MiB"}
	}
	p := &Page{b: b, done: make(chan struct{}), origin: "null"}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	u, err := url.Parse(n.URL, nil)
	if err != nil {
		return nil, &ipc.Error{Code: ipc.CodeBadURL, Message: "bad address"}
	}
	b.mu.Lock()
	switch {
	case b.closed:
		err = errors.New("broker closed")
	case len(b.pages) >= b.config.Limits.Pages:
		err = &ipc.Error{Code: ipc.CodeTooMany, Message: fmt.Sprintf("more than %d pages", b.config.Limits.Pages)}
	default:
		b.pages[p] = true
	}
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err = p.load(ctx, u, source, n); err == nil && !p.static {
		err = p.start(ctx)
	}
	if err != nil {
		p.cancel()
		if p.body != nil {
			p.body.Close()
		}
		b.forget(p)
		return nil, err
	}
	return p, nil
}

func (b *Broker) forget(p *Page) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.pages, p)
}

// Close ends all pages and waits for their processes.
func (b *Broker) Close() {
	defer b.cancel()
	defer b.storage.close()
	b.mu.Lock()
	b.closed = true
	var pages []*Page
	for p := range b.pages {
		pages = append(pages, p)
	}
	b.mu.Unlock()
	for _, p := range pages {
		p.fail(ipc.CodeClosed, "")
	}
	for _, p := range pages {
		p.mu.Lock()
		running := p.proc != nil
		p.mu.Unlock()
		if running {
			<-p.done
		}
	}
}
