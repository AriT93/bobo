package broker

import (
	"context"
	"io"
	"sort"
	"strings"

	"github.com/AriT93/bobo/engine/ipc"
)

// Only the host can address a document by its lifetime ID. Do not use
// the frame number, which survives navigation.
func (p *Page) frames() []ipc.FrameDoc {
	if p.frame == nil {
		return nil
	}
	g := p.frame.g
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []ipc.FrameDoc
	if !p.current() {
		return nil
	}
	for _, f := range g.frames {
		if f.top() == p.frame && f.doc != nil && f.doc != p && f.doc.origin != "null" {
			out = append(out, ipc.FrameDoc{ID: f.doc.dbID, Origin: f.doc.origin})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out[:min(32, len(out))]
}

func (p *Page) document(id uint64) *Page {
	if p.frame == nil {
		return nil
	}
	g := p.frame.g
	g.mu.Lock()
	defer g.mu.Unlock()
	return p.documentLocked(id)
}

func (p *Page) documentLocked(id uint64) *Page {
	if !p.current() {
		return nil
	}
	if id == 0 {
		return p
	}
	for _, f := range p.frame.g.frames {
		if f.top() == p.frame && f.doc != nil && f.doc.dbID == id {
			return f.doc
		}
	}
	return nil
}

func (p *Page) files(ctx context.Context, a ipc.Files, body io.Reader) error {
	bad := &ipc.Error{Code: ipc.CodeClosed, Message: "document changed"}
	if p.frame == nil || p.static {
		return bad
	}
	var total int64
	for _, f := range a.Files {
		if f.Size < 0 || f.Name == "" || strings.ContainsAny(f.Name, "/\\") {
			return ipc.Violationf("invalid file")
		}
		if f.Size > ipc.MaxUpload-total {
			return &ipc.Error{Code: ipc.CodeTooLarge, Message: "document upload limit"}
		}
		total += f.Size
	}
	g := p.frame.g
	g.mu.Lock()
	q := p.documentLocked(a.Document)
	if q == nil || q.origin == "null" || q.origin != a.Origin {
		g.mu.Unlock()
		return bad
	}
	g.mu.Unlock()
	// Serialize changes to this document. Only the host can replace a
	// selection in the accounting, even if the content process claims a reset.
	q.uploadMu.Lock()
	defer q.uploadMu.Unlock()
	used := total
	for selector, size := range q.uploads {
		if selector != a.Selector {
			used += size
		}
	}
	if used > ipc.MaxUpload {
		return &ipc.Error{Code: ipc.CodeTooLarge, Message: "document upload limit"}
	}
	_, err := q.conn.Call(ctx, ipc.SetFiles, a, io.LimitReader(body, total), nil)
	if err == nil {
		if total == 0 {
			delete(q.uploads, a.Selector)
		} else {
			if q.uploads == nil {
				q.uploads = make(map[string]int64)
			}
			q.uploads[a.Selector] = total
		}
	}
	return err
}

func (p *Page) child(document uint64, index int) uint64 {
	if p.frame == nil {
		return 0
	}
	g := p.frame.g
	g.mu.Lock()
	defer g.mu.Unlock()
	parent := p.documentLocked(document)
	if parent == nil || index < 0 || index >= len(parent.frame.children) {
		return 0
	}
	if child := parent.frame.children[index].doc; child != nil {
		return child.dbID
	}
	return 0
}
