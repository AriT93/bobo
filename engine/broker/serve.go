package broker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// server is the broker as bobo sees it.
type server struct {
	b    *Broker
	conn *ipc.Conn

	mu    sync.Mutex
	pages map[uint64]*Page // nil while a page opens
	ids   map[*Page]uint64
	wake  *sync.Cond
	queue []event
	ended bool
}

type event struct {
	method string
	params any
}

// Serve runs a broker for bobo on a pair of pipes until bobo closes them. Then
// all pages end. The caller should exit after that, which closes out.
func Serve(c Config, in io.ReadCloser, out io.Writer) error {
	s := &server{pages: map[uint64]*Page{}, ids: map[*Page]uint64{}}
	s.wake = sync.NewCond(&s.mu)
	c.OnConsole = func(p *Page, m ipc.ConsoleMessage) {
		s.push(p, func(id uint64) event { return event{ipc.PageConsole, ipc.PageMessage{Page: id, ConsoleMessage: m}} })
	}
	c.OnGone = func(p *Page, err *PageError) {
		s.push(p, func(id uint64) event {
			return event{ipc.PageGone, ipc.PageEnd{Page: id, Error: ipc.Error{Code: err.Code, Message: err.Error()}}}
		})
	}
	var err error
	if s.b, err = New(c); err != nil {
		return err
	}
	defer s.b.Close()
	// There is no write timeout, since the user may have stopped bobo with ^Z.
	s.conn = ipc.New(in, out, ipc.Options{Handler: s.handle, OnFail: func(error) { in.Close() }})
	if _, err := s.conn.Handshake(ipc.Hello{Version: c.Version, Role: ipc.RoleBroker}); err != nil {
		return err
	}
	go s.send()
	go s.conn.Serve() // it may go on waiting for input after a failure
	<-s.conn.Done()
	err = s.conn.Err()
	s.mu.Lock()
	s.ended = true
	s.wake.Broadcast()
	s.mu.Unlock()
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// push queues an event. When bobo does not read, console messages are lost,
// but not the end of a page.
func (s *server) push(p *Page, build func(id uint64) event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.ids[p]
	if !ok {
		return // it is still opening, and Open reports the error
	}
	e := build(id)
	if e.method == ipc.PageGone {
		delete(s.pages, id)
		delete(s.ids, p)
	} else if len(s.queue) >= 1000 {
		return
	}
	s.queue = append(s.queue, e)
	s.wake.Signal()
}

func (s *server) send() {
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.ended {
			s.wake.Wait()
		}
		q := s.queue
		s.queue = nil
		s.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, e := range q {
			if s.conn.Emit(e.method, e.params) != nil {
				return
			}
		}
	}
}

func (s *server) page(id uint64) (*Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pages[id]; p != nil {
		return p, nil
	}
	return nil, &ipc.Error{Code: ipc.CodeClosed, Message: "no such page"}
}

func (s *server) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	switch method {
	case ipc.PageOpen:
		var a ipc.PageOpenParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		v, err := s.open(ctx, a)
		return v, nil, asError(err)
	case ipc.PageEval:
		var a ipc.PageEvalParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		src, err := io.ReadAll(io.LimitReader(body, 17<<20)) // the process refuses more than 16
		if err != nil {
			return nil, nil, err
		}
		if a.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
			defer cancel()
		}
		v, err := p.Eval(ctx, a.Name, string(src))
		return v, nil, asError(err)
	case ipc.PageClose:
		var a ipc.PageID
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, nil // it went by itself
		}
		p.Close()
		s.mu.Lock()
		delete(s.pages, a.Page)
		delete(s.ids, p)
		s.mu.Unlock()
		return nil, nil, nil
	}
	return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "unknown method"}
}

func (s *server) open(ctx context.Context, a ipc.PageOpenParams) (*ipc.PageOpened, error) {
	s.mu.Lock()
	_, used := s.pages[a.Page]
	if !used {
		s.pages[a.Page] = nil
	}
	s.mu.Unlock()
	if used {
		return nil, ipc.Violation("page number in use")
	}
	p, err := s.b.Open(ctx, a.URL)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		err = p.Err() // it may have gone before we could tell its number
	}
	if err != nil {
		delete(s.pages, a.Page)
		return nil, err
	}
	s.pages[a.Page], s.ids[p] = p, a.Page
	return &ipc.PageOpened{URL: p.URL(), Origin: p.Origin(), Sandbox: p.Sandbox()}, nil
}

// asError gives a PageError the form that crosses the connection.
func asError(err error) error {
	var p *PageError
	if errors.As(err, &p) {
		return &ipc.Error{Code: p.Code, Message: p.Error()}
	}
	return err
}
