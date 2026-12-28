package broker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

const (
	allSockets     = 256 // of all pages at a time
	maxSocketURL   = 8 << 10
	maxProtocols   = 1 << 10 // bytes of all names
	socketOpening  = 30 * time.Second
	socketClosing  = 10 * time.Second // for the answer to a close
	socketStuck    = 60 * time.Second // for a server that does not read
	codeNoStatus   = 1005
	codeAbnormal   = 1006
	codeTooLarge   = 1009
	codeBadMessage = 1007
)

// sockets are the WebSocket connections of a page.
type sockets struct {
	mu    sync.Mutex
	open  map[uint32]*socket // nil while it connects
	opens bucket
}

type socket struct {
	owner   *Page
	conn    io.ReadWriteCloser
	mu      sync.Mutex // of writes, and of closing
	closing bool       // a close frame went out
}

// write sends a frame. A server that does not take it loses the connection.
func (s *socket) write(op ws.OpCode, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return errClosing
	}
	if op == ws.OpClose {
		s.closing = true
		time.AfterFunc(socketClosing, func() { s.conn.Close() })
	}
	t := time.AfterFunc(socketStuck, func() { s.conn.Close() })
	defer t.Stop()
	return wsutil.WriteClientMessage(s.conn, op, data)
}

var errClosing = errors.New("the socket is closing")

func (p *Page) openSocket(ctx context.Context, params json.RawMessage) (any, io.ReadCloser, error) {
	if p.worker != nil && p.origin == "null" {
		return nil, nil, errRequest
	}
	var a ipc.SocketParams
	if err := ipc.Decode(params, &a); err != nil {
		return nil, nil, err
	}
	if len(a.URL) > maxSocketURL || len(a.Protocols) > 32 || len(strings.Join(a.Protocols, "")) > maxProtocols {
		return nil, nil, ipc.Violation("socket size")
	}
	u, err := url.Parse(a.URL, p.base())
	if err != nil || u.Protocol() != "ws:" && u.Protocol() != "wss:" || strings.Contains(u.Href(), "#") {
		return nil, nil, errRequest
	}
	// Fetch does the handshake as http.
	h, err := url.Parse("http"+strings.TrimPrefix(u.Href(), "ws"), nil)
	if err != nil {
		return nil, nil, errRequest
	}
	list := &p.sockets
	if p.worker != nil {
		list = &p.worker.root.sockets
	}
	list.mu.Lock()
	_, used := list.open[a.ID]
	full := len(list.open) >= ipc.MaxSockets || !list.opens.take()
	if !used && !full {
		if list.open == nil {
			list.open = map[uint32]*socket{}
		}
		list.open[a.ID] = nil
	}
	list.mu.Unlock()
	if used {
		return nil, nil, ipc.Violation("socket number in use")
	}
	forget := func() {
		list.mu.Lock()
		delete(list.open, a.ID)
		list.mu.Unlock()
	}
	if full {
		return nil, nil, errRequest
	}
	select {
	case p.b.socket <- struct{}{}:
	default:
		forget()
		return nil, nil, errRequest
	}
	release := func() {
		forget()
		<-p.b.socket
	}
	r := fetch.Request{
		URL: h, Initiator: "fetch", Origin: p.origin, InitiatorAddressSpace: p.space, SecureContext: p.tls, CrossSite: p.foreign,
		Allow: func(*url.URL, bool) bool {
			return p.policies.Allows(csp.Request{URL: u, Self: p.base()})
		},
	}
	r.TopLevelSite = p.topSite
	// The connection lasts as long as this context, the time to open it less.
	life, end := context.WithCancel(ctx)
	timer := time.AfterFunc(socketOpening, end)
	conn, protocol, err := p.b.config.Client.Upgrade(life, r, slices.Clone(a.Protocols))
	if !timer.Stop() && err == nil {
		conn.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		end()
		release()
		p.refused(err)
		if ctx.Err() == nil {
			p.say("error", u.Href()+": "+err.Error())
		}
		return nil, nil, &ipc.Error{Code: "fetch", Message: "network error"}
	}
	s := &socket{conn: conn, owner: p}
	list.mu.Lock()
	list.open[a.ID] = s
	list.mu.Unlock()
	drop := func() { conn.Close() }
	stopCall, stopPage := context.AfterFunc(ctx, drop), context.AfterFunc(p.ctx, drop)
	stream := &messages{s: s, done: sync.OnceFunc(func() {
		stopCall()
		stopPage()
		conn.Close()
		end()
		release()
	})}
	stream.r = &wsutil.Reader{Source: conn, State: ws.StateClientSide, CheckUTF8: true,
		MaxFrameSize: ipc.MaxSocketMessage, OnIntermediate: stream.control}
	return ipc.SocketOpened{Protocol: protocol}, stream, nil
}

func (p *Page) sendSocket(params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	var a ipc.SocketMessage
	if err := ipc.Decode(params, &a); err != nil {
		return nil, nil, err
	}
	if a.Kind < ipc.SocketText || a.Kind > ipc.SocketClose || a.Code != 0 && a.Code != 1000 && (a.Code < 3000 || a.Code > 4999) ||
		a.Code != 0 && a.Kind != ipc.SocketClose {
		return nil, nil, ipc.Violation("socket message")
	}
	data, err := io.ReadAll(io.LimitReader(body, ipc.MaxSocketMessage+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > ipc.MaxSocketMessage || a.Kind == ipc.SocketClose && (len(data) > 123 || a.Code == 0 && len(data) > 0) {
		return nil, nil, ipc.Violation("socket message size")
	}
	list := &p.sockets
	if p.worker != nil {
		list = &p.worker.root.sockets
	}
	list.mu.Lock()
	s := list.open[a.ID]
	list.mu.Unlock()
	if s == nil || s.owner != p {
		return nil, nil, errRequest // it may just have closed
	}
	op := ws.OpText
	switch a.Kind {
	case ipc.SocketBinary:
		op = ws.OpBinary
	case ipc.SocketClose:
		op = ws.OpClose
		if a.Code != 0 {
			data = ws.NewCloseFrameBody(ws.StatusCode(a.Code), string(data))
		}
	}
	if err := s.write(op, data); err != nil {
		return nil, nil, errRequest
	}
	return nil, nil, nil
}

// messages is what a server sends, as the body of the reply to SocketOpen.
type messages struct {
	s       *socket
	r       *wsutil.Reader
	pending []byte
	closed  bool // the close record was made
	done    func()
}

func (m *messages) Close() error {
	m.done()
	return nil
}

func (m *messages) Read(p []byte) (int, error) {
	for len(m.pending) == 0 {
		if m.closed {
			m.done()
			return 0, io.EOF
		}
		m.next()
	}
	n := copy(p, m.pending)
	m.pending = m.pending[n:]
	return n, nil
}

func (m *messages) record(kind byte, code int, data []byte) {
	head := []byte{kind, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(head[1:], uint16(code))
	binary.BigEndian.PutUint32(head[3:], uint32(len(data)))
	m.pending = append(append(m.pending, head...), data...)
}

// finish ends the connection with a code. send is the code of the close frame
// to answer with, or 0 for none.
func (m *messages) finish(code, send int, reason string) {
	if m.closed {
		return
	}
	m.closed = true
	var body []byte
	if send == codeNoStatus {
		body = []byte{}
	} else if send != 0 {
		body = ws.NewCloseFrameBody(ws.StatusCode(send), "")
	}
	if body != nil {
		m.s.write(ws.OpClose, body)
	}
	m.record(ipc.SocketClose, code, []byte(reason))
}

var errClosed = errors.New("closed by the server")

// control handles ping, pong and close frames.
func (m *messages) control(h ws.Header, r io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(r, 125))
	if err != nil {
		return err
	}
	switch h.OpCode {
	case ws.OpPing:
		m.s.write(ws.OpPong, data) // a closing socket sends none
	case ws.OpClose:
		code, reason := codeNoStatus, ""
		if len(data) == 1 {
			m.finish(codeAbnormal, 1002, "")
			return errClosed
		}
		if len(data) >= 2 {
			c, text := ws.ParseCloseFrameData(data)
			if err := ws.CheckCloseFrameData(c, text); err != nil {
				m.finish(codeAbnormal, 1002, "")
				return errClosed
			}
			code, reason = int(c), text
		}
		m.finish(code, code, reason)
		return errClosed
	}
	return nil
}

// next reads until there is something to tell the process.
func (m *messages) next() {
	h, err := m.r.NextFrame()
	if err == nil && h.OpCode.IsControl() {
		if err = m.control(h, m.r); err == nil {
			return
		}
	}
	var data []byte
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(m.r, ipc.MaxSocketMessage+1))
	}
	switch {
	case m.closed:
	case errors.Is(err, wsutil.ErrFrameTooLarge) || len(data) > ipc.MaxSocketMessage:
		m.finish(codeAbnormal, codeTooLarge, "")
	case errors.Is(err, wsutil.ErrInvalidUTF8):
		m.finish(codeAbnormal, codeBadMessage, "")
	case err != nil:
		m.finish(codeAbnormal, 0, "")
	case h.OpCode == ws.OpText:
		m.record(ipc.SocketText, 0, data)
	case h.OpCode == ws.OpBinary:
		m.record(ipc.SocketBinary, 0, data)
	default:
		m.finish(codeAbnormal, 1002, "")
	}
}
