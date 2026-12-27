package content

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/web"
)

// socket is a WebSocket connection that the broker holds.
type socket struct {
	p        *page
	id       uint32
	protocol string
	body     *ipc.Body
}

// OpenSocket asks the broker for a connection.
func (p *page) OpenSocket(ctx context.Context, url string, protocols []string) (web.Socket, error) {
	id := p.socketID.Add(1)
	var out ipc.SocketOpened
	body, err := p.conn.Call(ctx, ipc.SocketOpen, ipc.SocketParams{ID: id, URL: url, Protocols: protocols}, nil, &out)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errors.New("a socket without messages")
	}
	return &socket{p, id, out.Protocol, body}, nil
}

func (s *socket) Protocol() string { return s.protocol }
func (s *socket) Close() error     { return s.body.Close() }

func (s *socket) Receive() (byte, int, []byte, error) {
	var head [ipc.SocketFrame]byte
	if _, err := io.ReadFull(s.body, head[:]); err != nil {
		return 0, 0, nil, err
	}
	size := binary.BigEndian.Uint32(head[3:])
	if size > ipc.MaxSocketMessage {
		return 0, 0, nil, errors.New("a message that is too large")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(s.body, data); err != nil {
		return 0, 0, nil, err
	}
	return head[0], int(binary.BigEndian.Uint16(head[1:])), data, nil
}

func (s *socket) Send(ctx context.Context, kind byte, code int, data []byte) error {
	if len(data) > ipc.MaxSocketMessage {
		s.body.Close()
		return errors.New("a message that is too large")
	}
	_, err := s.p.conn.Call(ctx, ipc.SocketSend, ipc.SocketMessage{ID: s.id, Kind: kind, Code: code}, bytes.NewReader(data), nil)
	return err
}
