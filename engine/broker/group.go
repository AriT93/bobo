package broker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
)

// group is a page with its frames and the popups that can reach it. See
// README.md.
type group struct {
	b *Broker

	mu     sync.Mutex
	frames map[uint64]*frame
	last   uint64 // number of a frame
	opaque int    // origins so far
	procs  map[string]*process
	ports  map[port]port // the two ends of each channel between processes
}

// frame is a place for documents: a page, a popup, or an element of a page. The
// lock of the group guards all of it.
type frame struct {
	g        *group
	id       uint64
	parent   *frame
	opener   *frame
	children []*frame
	name     string
	flags    csp.Sandbox // of the element, or handed down to a popup
	doc      *Page       // nil for an empty document of an opaque origin
	gone     bool

	loads  int // navigations so far
	cancel context.CancelFunc

	// Of a page or popup.
	acted  time.Time // until when an action of the user counts
	popup  bool
	closed bool
	waits  *wish // a popup that bobo has not opened
}

// wish is a navigation with the document that asked for it.
type wish struct {
	source *Page
	nav    ipc.Navigation
	policy fetch.ReferrerPolicy // if it is not that of the source
	from   *Page                // the page to replace
	popup  *frame
}

func (b *Broker) newGroup() *group {
	return &group{b: b, frames: map[uint64]*frame{}, procs: map[string]*process{}}
}

func (g *group) add(parent, opener *frame) *frame {
	g.last++
	f := &frame{g: g, id: g.last, parent: parent, opener: opener}
	g.frames[f.id] = f
	if parent != nil {
		parent.children = append(parent.children, f)
	}
	return f
}

func (f *frame) top() *frame {
	for f.parent != nil {
		f = f.parent
	}
	return f
}

func (f *frame) depth() (n int) {
	for ; f.parent != nil; f = f.parent {
		n++
	}
	return n
}

// main is the page of bobo that the document is in. It is nil while that is not
// known.
func (p *Page) main() *Page {
	if p.worker != nil {
		return p.worker.root.main()
	}
	if p.frame == nil {
		return nil
	}
	p.frame.g.mu.Lock()
	defer p.frame.g.mu.Unlock()
	return p.frame.top().doc
}

var errProcesses = errors.New("too many processes")

// key names the process for an origin.
func (g *group) key(origin string) string {
	if origin != "null" {
		return origin
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.opaque++
	return fmt.Sprintf("null %d", g.opaque)
}

// process gives the process of an origin and starts it if need be. The caller
// has to let go of it.
func (g *group) process(ctx context.Context, origin string) (*process, error) {
	key := g.key(origin)
	g.mu.Lock()
	if ps := g.procs[key]; ps != nil && !ps.dead {
		ps.held++
		g.mu.Unlock()
		select {
		case <-ps.begun:
		case <-ctx.Done():
			ps.release()
			return nil, ctx.Err()
		}
		g.mu.Lock()
		dead := ps.dead
		g.mu.Unlock()
		if dead {
			ps.release()
			return nil, ps.err
		}
		return ps, nil
	}
	if len(g.procs) >= g.b.config.Limits.Processes || !g.b.reserveProcess() {
		g.mu.Unlock()
		return nil, errProcesses
	}
	ps := newProcess(g, key)
	ps.held = 1
	g.procs[key] = ps
	g.mu.Unlock()
	if err := ps.start(ctx); err != nil {
		return nil, err
	}
	return ps, nil
}

func (ps *process) release() {
	ps.g.mu.Lock()
	ps.held--
	idle := ps.idle()
	ps.g.mu.Unlock()
	if idle {
		ps.fail(ipc.CodeClosed, "")
	}
}

// idle tells whether nobody needs the process. It needs the lock.
func (ps *process) idle() bool { return len(ps.docs) == 0 && ps.held == 0 }

func (ps *process) empty() bool {
	ps.g.mu.Lock()
	defer ps.g.mu.Unlock()
	return ps.idle()
}

var errReplaced = errors.New("another navigation came")

// commit puts a document into a frame. The caller holds the process. load is
// the number of the navigation.
func (g *group) commit(f *frame, p *Page, ps *process, load int) error {
	g.mu.Lock()
	if f.gone || f.loads != load || ps.dead {
		g.mu.Unlock()
		return errReplaced
	}
	old := f.doc
	idle := g.leave(f)
	f.doc = p
	ps.enter(f, p)
	if p.number > 1 || f.parent != nil || f.opener != nil {
		d := ipc.FrameDocument{Document: p.number, Frame: f.id, Top: f.top().id, Name: f.name}
		if f.parent != nil {
			d.Parent = f.parent.id
		}
		if f.opener != nil && !f.opener.gone {
			d.Opener = f.opener.id
		}
		ps.emit(ipc.FrameCommit, d)
		ps.post(func() { go p.send() })
	} else {
		go p.send()
	}
	g.mu.Unlock()
	if old != nil && f.parent == nil {
		g.b.forget(old)
	}
	stop(idle)
	return nil
}

// has tells whether p is still a document of the process.
func (ps *process) has(p *Page) bool {
	ps.g.mu.Lock()
	defer ps.g.mu.Unlock()
	return ps.docs[p.number] == p
}

// enter makes p a document of the process. It needs the lock.
func (ps *process) enter(f *frame, p *Page) {
	ps.lastDoc++
	p.frame, p.process, p.number = f, ps, ps.lastDoc
	p.dbID = ps.b.databases.next.Add(1)
	p.conn = ipc.DocumentConn{Conn: ps.link, Document: p.number}
	ps.docs[p.number] = p
	ps.b.storage.register(p)
}

// leave empties a frame. It needs the lock and returns processes to stop.
func (g *group) leave(f *frame) (idle []*process) {
	for len(f.children) > 0 {
		idle = append(idle, g.drop(f.children[0])...)
	}
	if p := f.doc; p != nil {
		f.doc = nil
		idle = append(idle, p.retire(&PageError{Code: ipc.CodeClosed})...)
	}
	return idle
}

// drop takes a frame out of the tree. It needs the lock.
func (g *group) drop(f *frame) []*process {
	f.gone = true
	f.loads++
	if f.cancel != nil {
		f.cancel()
	}
	idle := g.leave(f)
	delete(g.frames, f.id)
	if f.parent != nil {
		f.parent.children = slices.DeleteFunc(f.parent.children, func(c *frame) bool { return c == f })
	}
	return idle
}

// retire ends a document. It needs the lock.
func (p *Page) retire(why *PageError) []*process {
	ps := p.process
	delete(ps.docs, p.number)
	ps.endWorkers(p.number)
	p.cancel()
	ps.b.storage.unregister(p)
	go ps.b.databases.close(p) // it may have to wait for the disk
	p.reason = why
	close(p.done)
	if ps.dead {
		return nil
	}
	if ps.idle() {
		return []*process{ps}
	}
	if len(ps.docs) > 0 {
		ps.emit(ipc.FrameUnload, ipc.DocumentID{Document: p.number})
	}
	return nil
}

func stop(idle []*process) {
	for _, ps := range idle {
		// Something may have come since, but then it holds the process.
		if ps.empty() {
			ps.fail(ipc.CodeClosed, "")
		}
	}
}

// close ends a page with its frames. Popups of it stay. It returns the processes
// that end by that.
func (g *group) close(p *Page) []*process {
	g.mu.Lock()
	if p.frame.doc != p {
		g.mu.Unlock()
		return nil
	}
	idle := g.drop(p.frame)
	var popups []*frame
	for _, f := range g.frames {
		if f.waits != nil && f.opener == p.frame {
			popups = append(popups, f)
		}
	}
	for _, f := range popups {
		idle = append(idle, g.drop(f)...)
	}
	g.mu.Unlock()
	stop(idle)
	g.b.forget(p)
	return idle
}

// processEnded empties the frames of a process that has ended, and returns the
// pages that went with it.
func (g *group) processEnded(ps *process) (tops []*Page) {
	g.mu.Lock()
	ps.dead = true
	if g.procs[ps.key] == ps {
		delete(g.procs, ps.key)
	}
	for a, b := range g.ports {
		if a.ps == ps {
			delete(g.ports, a)
			delete(g.ports, b)
			if b.ps != ps {
				b.ps.emit(ipc.PortClose, ipc.PortParams{Port: b.number})
			}
		}
	}
	docs := make([]*Page, 0, len(ps.docs))
	for _, p := range ps.docs {
		docs = append(docs, p)
	}
	slices.SortFunc(docs, func(a, b *Page) int { return int(a.number) - int(b.number) })
	var idle []*process
	for _, p := range docs {
		f := p.frame
		if f.doc != p {
			continue // it went with one around it
		}
		if f.parent == nil && f.waits == nil {
			tops = append(tops, p)
		}
		for len(f.children) > 0 {
			idle = append(idle, g.drop(f.children[0])...)
		}
		f.doc = nil
		p.retire(ps.err)
		if f.parent == nil {
			idle = append(idle, g.drop(f)...)
		} else {
			f.finished()
		}
	}
	g.mu.Unlock()
	for _, p := range tops {
		g.b.forget(p)
	}
	stop(idle)
	return tops
}

// finished tells the process of the element that the frame has loaded. It needs
// the lock.
func (f *frame) finished() {
	if f.parent != nil && f.parent.doc != nil {
		f.parent.doc.process.emit(ipc.FrameDone, ipc.FrameID{Frame: f.id})
	}
}

// weigh keeps the processes of a group within the memory of one page. The
// largest that has no main document ends first.
func (g *group) weigh() {
	limit := g.b.config.Limits.Memory
	g.mu.Lock()
	if len(g.procs) < 2 {
		g.mu.Unlock()
		return
	}
	var total int64
	var worst *process
	for _, ps := range g.procs {
		total += ps.size.Load()
		if !ps.hasMain() && (worst == nil || ps.size.Load() > worst.size.Load()) {
			worst = ps
		}
	}
	g.mu.Unlock()
	if total > limit && worst != nil {
		worst.fail(ipc.CodeMemory, fmt.Sprintf("%d MiB with the rest of the page", total>>20))
	}
}

// hasMain needs the lock.
func (ps *process) hasMain() bool {
	for _, p := range ps.docs {
		if p.frame.parent == nil {
			return true
		}
	}
	return false
}

// openerPolicy is Cross-Origin-Opener-Policy.
type openerPolicy string

func parseOpenerPolicy(v string) openerPolicy {
	v, _, _ = strings.Cut(v, ";")
	switch v := openerPolicy(strings.TrimSpace(v)); v {
	case "same-origin", "same-origin-allow-popups", "noopener-allow-popups":
		return v
	}
	return ""
}

// severs tells whether p must not stay in the group of the page before it.
func (p *Page) severs(old *Page, popup bool) bool {
	switch {
	case p.opened == "" && old.opened == "":
		return false
	case p.opened == "noopener-allow-popups":
		return true
	case p.opened == old.opened && p.sameOrigin(old):
		return false
	}
	// What a popup had was the empty document of its opener.
	return !(popup && p.opened == "" && old.opened == "same-origin-allow-popups")
}
