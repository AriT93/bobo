package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/storage"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/safefile"
)

const (
	maxAreas        = 512
	maxTotal        = 32 << 20
	maxQueued       = 32 << 20
	maxFile         = 64 << 20
	maxOriginLength = 1024
)

var errStorage = errors.New("invalid or unsafe storage.json in profile")

type areaID struct {
	origin  string
	tab     uint64
	session bool
}

type store struct {
	mu      sync.Mutex
	areas   map[areaID]*storage.Area
	pages   map[*Page]bool
	size    int
	queued  int
	path    string
	dirty   bool
	done    chan struct{}
	stopped chan struct{}
}

type diskStore struct {
	Version int
	Origins map[string]storage.Snapshot
}

func newStore(profile string) (*store, error) {
	s := &store{areas: map[areaID]*storage.Area{}, pages: map[*Page]bool{}}
	if profile == "" {
		return s, nil
	}
	s.path = filepath.Join(profile, "storage.json")
	if err := s.read(); err != nil {
		return nil, errStorage
	}
	s.done, s.stopped = make(chan struct{}), make(chan struct{})
	go s.saveLoop()
	return s, nil
}

func (s *store) read() error {
	if err := privatedir.CheckFile(s.path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.Open(s.path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(data) > maxFile {
		return errStorage
	}
	var file diskStore
	if ipc.Decode(data, &file) != nil || file.Version != 1 || file.Origins == nil || len(file.Origins) > maxAreas {
		return errStorage
	}
	for origin, snap := range file.Origins {
		u, err := url.Parse(origin, nil)
		if err != nil || origin == "null" || u.Origin() != origin || len(origin) > maxOriginLength {
			return errStorage
		}
		a := &storage.Area{}
		if a.Restore(snap) != nil || len(a.Keys) == 0 {
			return errStorage
		}
		s.size += a.Size
		if s.size > maxTotal {
			return errStorage
		}
		s.areas[areaID{origin: origin}] = a
	}
	return nil
}

// Only the writer touches disk. A busy page cannot queue a write per change.
func (s *store) saveLoop() {
	defer close(s.stopped)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			s.save()
			return
		case <-tick.C:
			s.save()
		}
	}
}

func (s *store) save() {
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return
	}
	file := diskStore{Version: 1, Origins: map[string]storage.Snapshot{}}
	for id, a := range s.areas {
		if !id.session && len(a.Keys) > 0 {
			file.Origins[id.origin] = a.Snapshot()
		}
	}
	s.dirty = false
	s.mu.Unlock()
	err := privatedir.CheckFile(s.path)
	if err == nil || os.IsNotExist(err) {
		err = safefile.Replace(s.path, func(w io.Writer) error { return json.NewEncoder(w).Encode(file) })
	}
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
	}
}

func (s *store) close() {
	if s.done != nil {
		close(s.done)
		<-s.stopped
	}
}

func (s *store) dropTab(tab uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, a := range s.areas {
		if id.session && id.tab == tab {
			delete(s.areas, id)
			s.size -= a.Size
		}
	}
}

func (s *store) register(p *Page) {
	if p.origin == "null" {
		return
	}
	p.changes = make(chan storage.Change, 16)
	s.mu.Lock()
	s.pages[p] = true
	s.mu.Unlock()
	go p.sendChanges()
}

func (s *store) unregister(p *Page) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pages, p)
	for {
		select {
		case c := <-p.changes:
			s.queued -= weight(c)
		default:
			return
		}
	}
}

func (p *Page) sendChanges() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case c := <-p.changes:
			p.b.storage.mu.Lock()
			p.b.storage.queued -= weight(c)
			p.b.storage.mu.Unlock()
			data, err := json.Marshal(c)
			if err != nil {
				p.fail(ipc.CodeProtocol, "storage event")
				return
			}
			ctx, cancel := context.WithTimeout(p.ctx, p.b.config.Limits.Answer)
			_, err = p.conn.Call(ctx, ipc.StorageEvent, ipc.StorageParams{}, bytes.NewReader(data), nil)
			cancel()
			if err != nil {
				p.fail(ipc.CodeSilent, "storage event")
				return
			}
		}
	}
}

func (p *Page) storageRequest(method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	var a ipc.StorageParams
	if ipc.Decode(params, &a) != nil || p.origin == "null" || len(p.origin) > maxOriginLength {
		return nil, nil, ipc.Violation("storage access")
	}
	if !p.storing.CompareAndSwap(false, true) {
		return nil, nil, ipc.Violation("concurrent storage calls")
	}
	release := true
	defer func() {
		if release {
			p.storing.Store(false)
		}
	}()
	id := areaID{origin: p.origin, session: a.Session}
	if a.Session {
		id.tab = p.tab
	}
	s := p.b.storage
	if method == ipc.StorageRead {
		s.mu.Lock()
		var snap storage.Snapshot
		if area := s.areas[id]; area != nil {
			snap = area.Snapshot()
		}
		s.mu.Unlock()
		data, err := json.Marshal(snap)
		if err != nil {
			return nil, nil, err
		}
		release = false
		return nil, &storageReply{Reader: bytes.NewReader(data), page: p}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(body, storage.MaxMessage+1))
	if err != nil {
		return nil, nil, ipc.Violation("storage body")
	}
	var c storage.Change
	if len(raw) > storage.MaxMessage || ipc.Decode(raw, &c) != nil || c.Old != nil || c.Revision != 0 || c.URL != "" || c.Key == nil && c.Value != nil {
		return nil, nil, ipc.Violation("storage change")
	}
	rev, err := s.apply(p, id, c)
	return rev, nil, err
}

func (s *store) apply(p *Page, id areaID, c storage.Change) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pages[p] {
		return 0, ipc.Violation("closed storage")
	}
	a := s.areas[id]
	if a == nil {
		if len(s.areas) >= maxAreas {
			return 0, storage.ErrQuota
		}
		a = &storage.Area{}
	}
	old, exists := a.Values[string(c.Key)]
	if exists {
		c.Old = []byte(old)
	}
	delta := len(c.Value) - len(old)
	if !exists {
		delta += len(c.Key)
	}
	if c.Value != nil && s.size+delta > maxTotal {
		return 0, storage.ErrQuota
	}
	if !id.session {
		c.URL = p.URL()
		recipients := 0
		for peer := range s.pages {
			if peer != p && peer.origin == id.origin {
				recipients++
			}
		}
		if s.queued+recipients*weight(c) > maxQueued {
			return 0, storage.ErrQuota
		}
	}
	before := a.Size
	changed, err := a.Apply(c)
	if err != nil || !changed {
		return a.Revision, err
	}
	s.size += a.Size - before
	s.areas[id] = a
	if !id.session {
		s.dirty = true
		c.Revision = a.Revision
		for peer := range s.pages {
			if peer == p || peer.origin != id.origin {
				continue
			}

			select {
			case peer.changes <- c:
				s.queued += weight(c)
			default:
				peer.fail(ipc.CodeFlood, "storage events")
			}
		}
	}
	return a.Revision, nil
}

type storageReply struct {
	*bytes.Reader
	page *Page
}

func (r *storageReply) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if err == io.EOF {
		r.Close()
	}
	return n, err
}
func (r *storageReply) Close() error {
	if r.page != nil {
		r.page.storing.Store(false)
		r.page = nil
	}
	return nil
}

func weight(c storage.Change) int { return len(c.Key) + len(c.Value) + len(c.Old) + len(c.URL) }
