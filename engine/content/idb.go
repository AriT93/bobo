package content

import (
	"bytes"
	"context"
	"io"

	"github.com/AriT93/bobo/engine/idb"
	"github.com/AriT93/bobo/engine/ipc"
)

func (p *page) IndexedDB(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) > idb.MaxMessage {
		return nil, idb.ErrQuota
	}
	ctx, cancel := context.WithTimeout(ctx, brokerTime)
	defer cancel()
	body, err := p.conn.Call(ctx, ipc.IDB, struct{}{}, bytes.NewReader(data), nil)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, io.ErrUnexpectedEOF
	}
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { body.Close() })
	defer stop()
	return io.ReadAll(io.LimitReader(body, idb.MaxMessage))
}
