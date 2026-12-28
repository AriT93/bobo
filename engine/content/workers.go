package content

import (
	"context"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/engine/web"
)

func (p *page) OpenWorker(ctx context.Context, address, credentials string) (web.Host, *web.Response, error) {
	var id ipc.DocumentID
	// Always collect the number, even when termination races with creation.
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), brokerTime)
	defer cancel()
	if _, err := p.conn.Call(call, ipc.WorkerNew, struct{}{}, nil, &id); err != nil {
		return nil, nil, err
	}
	x := &page{process: p.process, number: id.Document, conn: ipc.DocumentConn{Conn: p.link, Document: id.Document}}
	var head ipc.WorkerResult
	body, err := x.conn.Call(ctx, ipc.WorkerStart, ipc.WorkerParams{URL: address, Credentials: credentials}, nil, &head)
	if err != nil {
		x.CloseWorker()
		return nil, nil, err
	}
	res := &web.Response{URL: head.URL, Status: head.Status, ContentType: header(head.Headers, "Content-Type"),
		WorkerOrigin: head.Origin, WorkerSelf: head.Self, WorkerPolicies: head.Policies, WorkerSecure: head.Secure}
	if body != nil {
		res.Body = body
	}
	return x, res, nil
}

func (p *page) CloseWorker() {
	if p.workerWasm != nil {
		p.workerWasm.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
	defer cancel()
	p.conn.Call(ctx, ipc.WorkerEnd, struct{}{}, nil, nil)
}

func (p *page) SetupWorker(w *web.Page) error {
	p.web, p.realm = w, w.Realm
	if err := p.install(); err != nil {
		return err
	}
	e, err := wasm.New(w.RT, wasm.Options{Context: w.Context(), Loop: w.Loop, Budget: p.wasmMemory, Response: p.wasmResponse})
	if err != nil {
		return err
	}
	p.workerWasm = e
	return e.Install(w.Realm)
}
