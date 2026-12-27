package content

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/storage"
)

func (p *page) ReadStorage(session bool) (storage.Snapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
	defer cancel()
	var s storage.Snapshot
	body, err := p.conn.Call(ctx, ipc.StorageRead, ipc.StorageParams{Session: session}, nil, nil)
	if err != nil {
		return s, err
	}
	if body == nil {
		return s, io.ErrUnexpectedEOF
	}
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { body.Close() })
	defer stop()
	raw, err := io.ReadAll(io.LimitReader(body, storage.MaxMessage+1))
	if err != nil {
		return s, err
	}
	if len(raw) > storage.MaxMessage {
		return s, storage.ErrQuota
	}
	return s, ipc.Decode(raw, &s)
}

func (p *page) WriteStorage(session bool, c storage.Change) (uint64, error) {
	if len(c.Key) > storage.MaxKey || len(c.Key)+len(c.Value) > storage.MaxSize {
		return 0, storage.ErrQuota
	}
	data, err := json.Marshal(c)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
	defer cancel()
	var rev uint64
	_, err = p.conn.Call(ctx, ipc.StorageWrite, ipc.StorageParams{Session: session}, bytes.NewReader(data), &rev)
	return rev, err
}

func (p *page) storageEvent(ctx context.Context, params json.RawMessage, body io.Reader) error {
	var a ipc.StorageParams
	if err := ipc.Decode(params, &a); err != nil {
		return err
	}
	if a.Session {
		return ipc.Violation("session storage event")
	}
	data, err := io.ReadAll(io.LimitReader(body, 2*storage.MaxMessage+1))
	if err != nil {
		return err
	}
	if len(data) > 2*storage.MaxMessage {
		return ipc.Violation("storage event size")
	}
	var c storage.Change
	if err := ipc.Decode(data, &c); err != nil {
		return err
	}
	if err := p.whole(ctx); err != nil {
		return err
	}
	done := make(chan struct{})
	p.loop.Post(js.SourceNetwork, func() error { defer close(done); return p.web.StorageChanged(c) })
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
