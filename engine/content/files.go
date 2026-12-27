package content

import (
	"context"
	"io"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web"
)

func (p *page) files(ctx context.Context, a ipc.Files, body io.Reader) error {
	if err := p.whole(ctx); err != nil {
		return err
	}
	files := make([]web.Upload, len(a.Files))
	for i, f := range a.Files {
		data := make([]byte, f.Size)
		if _, err := io.ReadFull(body, data); err != nil {
			return &ipc.Error{Code: ipc.CodeUnreadable, Message: "cannot read file"}
		}
		files[i] = web.Upload{File: f, Data: data}
	}
	done := make(chan error, 1)
	p.loop.Post(js.SourceUser, func() error {
		if ctx.Err() == nil {
			done <- p.web.SetFiles(a.Selector, files)
		}
		return nil
	})
	select {
	case err := <-done:
		if err != nil {
			return scriptError(err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
