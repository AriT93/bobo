package content

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web"
)

// This file has the documents of the process and what they ask of the broker
// about frames. A document has a number from the broker.

// newPage makes a document. Its window comes later, in the loop.
func (ps *process) newPage(number uint32) *page {
	p := &page{process: ps, number: number, begun: make(chan struct{}), made: make(chan struct{})}
	p.conn = ipc.DocumentConn{Conn: ps.link, Document: number}
	ps.mu.Lock()
	ps.docs[number] = p
	ps.mu.Unlock()
	return p
}

func (ps *process) page(number uint32) *page {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.docs[number]
}

// blank makes an empty document, which is there at once.
func (ps *process) blank(number uint32) {
	p := ps.newPage(number)
	loaded := make(chan struct{})
	close(loaded)
	p.loaded, p.empty = loaded, true
	close(p.begun)
	close(p.made)
}

// window makes the window of an empty document that has none, in a task.
func (p *page) window() *web.Page {
	if p.web == nil && p.empty {
		p.web = p.first.web.Blank(p.number)
	}
	return p.web
}

var errGone = &ipc.Error{Code: ipc.CodeFrame, Message: "the document is gone"}

func (ps *process) event(method string, params json.RawMessage) error {
	post := func(f func() error) { ps.loop.Post(js.SourceNetwork, f) }
	switch method {
	case ipc.FrameCommit:
		var a ipc.FrameDocument
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		p := ps.first
		if a.Document != 1 {
			p = ps.newPage(a.Document)
		}
		post(func() error {
			info := web.FrameInfo{Parent: a.Parent, Top: a.Top, Opener: a.Opener}
			w, err := ps.first.web.Commit(a.Document, a.Frame, a.Name, info)
			if err != nil {
				return err
			}
			p.web = w
			if a.Document != 1 {
				close(p.made)
			}
			return nil
		})
	case ipc.FrameUnload:
		var a ipc.DocumentID
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		ps.mu.Lock()
		p := ps.docs[a.Document]
		delete(ps.docs, a.Document)
		ps.mu.Unlock()
		if p != nil {
			post(func() error {
				ps.first.web.Forget(a.Document)
				if p.web != nil {
					p.web.Unload()
				}
				return nil
			})
		}
	case ipc.FrameDone:
		var a ipc.FrameID
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		post(func() error { ps.first.web.FrameDone(a.Frame); return nil })
	case ipc.FrameFragment:
		var a ipc.Fragment
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		if p := ps.page(a.Document); p != nil {
			post(func() error {
				if p.window() != nil {
					p.web.Fragment(a.URL, a.Replace)
				}
				return nil
			})
		}
	case ipc.PortClose:
		var a ipc.PortParams
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		post(func() error { return ps.first.web.PortClosed(a.Port) })
	default:
		return ipc.Violationf("event %.40q", method)
	}
	return nil
}

// receive takes a message. The reply says only that it is here.
func (p *page) receive(method string, params json.RawMessage, body io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(body, ipc.MaxPostMessage+1))
	if err != nil {
		return err
	}
	if method == ipc.PortMessage {
		var a ipc.PortParams
		if err := ipc.Decode(params, &a); err != nil {
			return err
		}
		p.loop.Post(js.SourceNetwork, func() error { return p.first.web.PortMessage(a.Port, string(data), a.Ports) })
		return nil
	}
	var a ipc.Delivery
	if err := ipc.Decode(params, &a); err != nil {
		return err
	}
	p.loop.Post(js.SourceNetwork, func() error {
		if w := p.window(); w != nil {
			return w.Deliver(a.Frame, a.Origin, string(data), a.Ports)
		}
		return nil
	})
	return nil
}

// orders are the requests about frames. They go one after another, so that the
// broker sees them in the order of the scripts.
type orders struct {
	mu      sync.Mutex
	room    *sync.Cond
	list    []order
	size    int
	running bool
}

type order struct {
	size int
	run  func()
}

const maxOrders = 32 << 20 // bytes that wait

func (q *orders) add(size int, run func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.room == nil {
		q.room = sync.NewCond(&q.mu)
	}
	for q.size > 0 && q.size+size > maxOrders {
		q.room.Wait()
	}
	q.list = append(q.list, order{size, run})
	q.size += size
	if !q.running {
		q.running = true
		go q.serve()
	}
}

func (q *orders) serve() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.list) > 0 {
		o := q.list[0]
		q.list[0] = order{}
		q.list = q.list[1:]
		q.mu.Unlock()
		o.run()
		q.mu.Lock()
		q.size -= o.size
		q.room.Broadcast()
	}
	q.running = false
}

// tell sends a request about frames whose answer does not matter.
func (p *page) tell(method string, params any, body string) {
	p.orders.add(len(body)+100, func() {
		ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
		defer cancel()
		var in io.Reader
		if body != "" {
			in = strings.NewReader(body)
		}
		p.conn.Call(ctx, method, params, in, nil)
	})
}

// ask sends one and waits for the answer.
func (p *page) ask(method string, params, result any) error {
	done := make(chan error, 1)
	p.orders.add(100, func() {
		ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
		defer cancel()
		_, err := p.conn.Call(ctx, method, params, nil, result)
		done <- err
	})
	return <-done
}

// The methods of web.FrameHost.

func (p *page) create(method string, params any) (uint64, uint32, error) {
	var a ipc.FrameMade
	if err := p.ask(method, params, &a); err != nil {
		var e *ipc.Error
		if errors.As(err, &e) {
			return 0, 0, errors.New(e.Message)
		}
		return 0, 0, err
	}
	if a.Document != 0 {
		p.blank(a.Document)
	}
	return a.Frame, a.Document, nil
}

func (p *page) NewFrame(name string, sandbox csp.Sandbox) (uint64, uint32, error) {
	flags := uint16(sandbox)
	return p.create(ipc.FrameNew, ipc.FrameParams{Name: &name, Sandbox: &flags})
}

func (p *page) SetFrame(id uint64, name *string, sandbox *csp.Sandbox) {
	p.tell(ipc.FrameSet, ipc.FrameParams{Frame: id, Name: name, Sandbox: (*uint16)(sandbox)}, "")
}

func (p *page) RemoveFrame(id uint64) { p.tell(ipc.FrameRemove, ipc.FrameID{Frame: id}, "") }

func (p *page) NavigateFrame(n web.FrameNavigation) {
	size := 0
	for _, v := range n.Policies {
		size += len(v)
	}
	if len(n.URL) > ipc.MaxNavigationURL || len(n.Body) > ipc.MaxNavigationBody || len(n.Data) > ipc.MaxFrameText ||
		len(n.Base) > ipc.MaxNavigationURL || len(n.Policies) > 32 || size > 64<<10 || len(n.Type) > 1<<10 {
		p.say("error", "a navigation with too much data was ignored")
		p.loop.Post(js.SourceDOM, func() error { p.first.web.FrameDone(n.Frame); return nil })
		return
	}
	policy := n.ReferrerPolicy
	if len(policy) > 100 {
		policy = ""
	}
	p.tell(ipc.FrameNavigate, ipc.FrameNavigation{Frame: n.Frame, Navigation: navigation(n.Navigation), Text: n.Text, Type: n.Type,
		Base: n.Base, Policies: n.Policies, ReferrerPolicy: policy}, js.USVString(n.Data))
}

func navigation(n web.Navigation) ipc.Navigation {
	out := ipc.Navigation{URL: n.URL, Method: n.Method, ContentType: n.ContentType, Replace: n.Replace}
	if n.Method == "POST" {
		out.Body = []byte(n.Body)
		if out.ContentType == "" {
			out.ContentType = "application/x-www-form-urlencoded"
		}
	}
	return out
}

func (p *page) FrameInfo(id uint64) web.FrameInfo {
	var s ipc.FrameState
	if p.ask(ipc.FrameInfo, ipc.FrameID{Frame: id}, &s) != nil {
		return web.FrameInfo{Closed: true}
	}
	return web.FrameInfo{Closed: s.Closed, Parent: s.Parent, Top: s.Top, Opener: s.Opener, Children: s.Children}
}

func (p *page) FindFrame(name string) uint64 {
	var a ipc.FrameID
	p.ask(ipc.FrameFind, ipc.FrameName{Name: name}, &a)
	return a.Frame
}

func (p *page) OpenWindow(o web.OpenWindow) (uint64, uint32, error) {
	if len(o.URL) > ipc.MaxNavigationURL || len(o.Base) > ipc.MaxNavigationURL {
		return 0, 0, errors.New("the address is too long")
	}
	return p.create(ipc.FrameOpen, ipc.FrameOpenParams{URL: o.URL, Name: o.Name, NoOpener: o.NoOpener, NoReferrer: o.NoReferrer, Base: o.Base})
}

func (p *page) CloseWindow(id uint64) { p.tell(ipc.FrameClose, ipc.FrameID{Frame: id}, "") }
func (p *page) Loaded()               { p.tell(ipc.FrameLoaded, nil, "") }

func (p *page) PostMessage(id uint64, target, data string, ports []uint32) {
	if len(data) > ipc.MaxPostMessage || len(target) > 1<<10 {
		p.say("error", "a message with too much data was not sent")
		return
	}
	p.tell(ipc.FrameMessage, ipc.MessageParams{Frame: id, Target: target, Ports: ports}, data)
}

func (p *page) PostPort(port uint32, data string, ports []uint32) {
	if len(data) > ipc.MaxPostMessage {
		p.say("error", "a message with too much data was not sent")
		return
	}
	p.tell(ipc.PortMessage, ipc.PortParams{Port: port, Ports: ports}, data)
}

func (p *page) ClosePort(port uint32) { p.tell(ipc.PortClose, ipc.PortParams{Port: port}, "") }

func (p *page) Document(number uint32) (web.Host, func(*web.Page) error) {
	d := p.page(number)
	if d == nil { // it has left again
		d = &page{process: p.process, number: number, begun: make(chan struct{}), made: make(chan struct{}), conn: ipc.DocumentConn{Conn: p.link, Document: number}}
	}
	return d, d.setup
}

const brokerTime = 10 * time.Second
