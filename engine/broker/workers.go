package broker

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
)

// A worker has its own authority, but no frame. Only the broker may make it
// ready for requests, after checking the final URL and the response.
type worker struct {
	owner, root *Page
	depth       int
	number      uint32
	page        *Page
	starting    bool
	cancel      context.CancelFunc
	expire      *time.Timer
}

func (ps *process) newWorker(p *Page, params json.RawMessage) (any, io.ReadCloser, error) {
	if err := ipc.Decode(params, &struct{}{}); err != nil {
		return nil, nil, err
	}
	ps.g.mu.Lock()
	defer ps.g.mu.Unlock()
	if p.ctx.Err() != nil {
		return nil, nil, errGone
	}
	x := &worker{owner: p, root: p, depth: 1}
	if p.worker != nil {
		x.root, x.depth = p.worker.root, p.worker.depth+1
	}
	count := 0
	for _, y := range ps.workers {
		if y.root == x.root {
			count++
		}
	}
	if count >= 16 || len(ps.workers) >= 32 || x.depth > 4 {
		return nil, nil, &ipc.Error{Code: "worker", Message: "too many workers or workers nested too deeply"}
	}
	ps.lastDoc++
	x.number = ps.lastDoc
	ps.workers[x.number] = x
	x.expire = time.AfterFunc(time.Minute, func() {
		ps.g.mu.Lock()
		defer ps.g.mu.Unlock()
		if !x.starting {
			ps.endWorkers(x.number)
		}
	})
	return ipc.DocumentID{Document: x.number}, nil, nil
}

func (ps *process) endWorkers(number uint32) {
	for id, x := range ps.workers {
		if id != number && x.owner.number != number {
			continue
		}
		delete(ps.workers, id)
		x.expire.Stop()
		if x.cancel != nil {
			x.cancel()
		}
		if x.page != nil {
			x.page.cancel()
			go ps.b.databases.close(x.page)
		}
		ps.endWorkers(id)
	}
}

func (ps *process) workerRequest(ctx context.Context, number uint32, method string, params json.RawMessage) (any, io.ReadCloser, error) {
	ps.g.mu.Lock()
	x := ps.workers[number]
	if x == nil {
		ps.g.mu.Unlock()
		return nil, nil, errGone
	}
	if method == ipc.WorkerEnd {
		defer ps.g.mu.Unlock()
		if err := ipc.Decode(params, &struct{}{}); err != nil {
			return nil, nil, err
		}
		ps.endWorkers(number)
		return nil, nil, nil
	}
	if x.starting {
		ps.g.mu.Unlock()
		return nil, nil, ipc.Violation("worker started twice")
	}
	x.starting = true
	x.expire.Stop()
	ctx, x.cancel = context.WithCancel(ctx)
	ps.g.mu.Unlock()
	// The fetch context lives through the response body.
	p, head, err := x.load(ctx, params)
	ps.g.mu.Lock()
	defer ps.g.mu.Unlock()
	if err != nil {
		ps.endWorkers(number)
		return nil, nil, err
	}
	if ps.workers[number] != x || ctx.Err() != nil {
		if p.body != nil {
			p.body.Close()
		}
		p.cancel()
		ps.endWorkers(number)
		return nil, nil, errGone
	}
	x.page = p
	return head, p.body, nil
}

func (x *worker) load(ctx context.Context, params json.RawMessage) (*Page, ipc.WorkerResult, error) {
	var a ipc.WorkerParams
	var head ipc.WorkerResult
	if err := ipc.Decode(params, &a); err != nil {
		return nil, head, err
	}
	owner := x.owner
	u, err := url.Parse(a.URL, owner.base())
	if err != nil || !owner.policies.Allows(csp.Request{URL: u, Self: owner.base(), Destination: "worker"}) {
		return nil, head, errRequest
	}
	if a.Credentials != "same-origin" && a.Credentials != "include" && a.Credentials != "omit" {
		return nil, head, errRequest
	}
	if u.Protocol() != "data:" && (owner.origin == "null" || u.Origin() != owner.origin) {
		return nil, head, errRequest
	}
	p := owner.b.newPage()
	p.process, p.worker, p.number = owner.process, x, x.number
	p.dbID = p.b.databases.next.Add(1)
	p.tab, p.topSite, p.foreign, p.tls, p.insecure = owner.tab, owner.topSite, owner.foreign, owner.tls, owner.insecure
	p.url, p.space, p.origin, p.policy = u, owner.space, owner.origin, owner.policy
	switch u.Protocol() {
	case "data:", "blob:":
		p.policies = owner.policies
		p.self = owner.base()
		if u.Protocol() == "data:" {
			p.origin = "null"
		}
	case "http:", "https:":
		r := fetch.Request{URL: u, Mode: fetch.SameOrigin, Credentials: fetch.Credentials(a.Credentials), Destination: "worker",
			Origin: owner.origin, InitiatorAddressSpace: owner.space, SecureContext: owner.tls, Referrer: owner.base(), ReferrerPolicy: owner.policy,
			TopLevelSite: owner.topSite, CrossSite: owner.foreign,
			Allow: func(u *url.URL, redirected bool) bool {
				return u.Origin() == owner.origin && owner.policies.Allows(csp.Request{URL: u, Self: owner.base(), Destination: "worker", Redirected: redirected})
			}}
		res, err := p.b.config.Client.Do(owner.login(ctx), r)
		if err != nil {
			p.cancel()
			return nil, head, errRequest
		}
		if res.Status/100 != 2 || !fetch.JavaScriptMIME(res.Header.Get("Content-Type")) || res.URL.Origin() != owner.origin {
			res.Body.Close()
			p.cancel()
			return nil, head, errRequest
		}
		if err = p.received(res, r); err != nil {
			res.Body.Close()
			p.cancel()
			return nil, head, err
		}
		head.Status = p.status
		head.Headers = [][2]string{{"Content-Type", p.content.ContentType}}
		head.Policies = p.content.Policies
	default:
		p.cancel()
		return nil, head, errRequest
	}
	head.URL, head.Origin, head.Self, head.Secure = p.URL(), p.origin, p.base().Href(), owner.secure()
	return p, head, nil
}
