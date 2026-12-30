package broker

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/storage"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/safefile"
)

// Memory holds the areas of open pages, of tabs and what is not yet on disk.
const (
	maxAreas        = 512
	maxTotal        = 64 << 20
	maxOriginLength = 1024
	// Of the changes that a page has not taken yet.
	maxChanges    = 256
	maxChangeSize = 16 << 20
	// changeTime is long, as a page may be busy with a script.
	changeTime = time.Minute
)

// Of the files in a profile. The least recently used go first.
var (
	maxFiles int   = 4096
	maxDisk  int64 = 256 << 20
)

var errStorage = errors.New("unsafe storage directory in profile")

type areaID struct {
	origin  string
	tab     uint64
	session bool
}

type area struct {
	storage.Area
	saved uint64 // the revision on disk
	used  time.Time
}

type store struct {
	saving  sync.Mutex // one save at a time; taken before mu
	mu      sync.Mutex
	areas   map[areaID]*area
	pages   map[*Page]bool
	size    int
	dir     string // "" without a profile
	files   map[string]fileInfo
	done    chan struct{}
	stopped chan struct{}
}

type fileInfo struct {
	size int64
	used time.Time
	site string // "" until this process used the file
}

// siteOf returns the registrable domain of an origin.
func siteOf(origin string) string {
	u, err := url.Parse(origin, nil)
	if err != nil {
		return origin
	}
	return fetch.Site(u)
}

// evictable picks the file to delete when a profile is full. A site can have any
// number of origins, so files of a site that uses more than its share go
// first; then the least recently used.
func evictable(files map[string]fileInfo, used map[string]bool) string {
	size, count := map[string]int64{}, map[string]int{}
	for _, f := range files {
		size[f.site] += f.size
		count[f.site]++
	}
	var oldest, greedy string
	for name, f := range files {
		if used[name] {
			continue
		}
		if oldest == "" || f.used.Before(files[oldest].used) {
			oldest = name
		}
		if f.site != "" && (size[f.site] > maxDisk/8 || count[f.site] > max(maxFiles/8, 1)) && (greedy == "" || f.used.Before(files[greedy].used)) {
			greedy = name
		}
	}
	return cmp.Or(greedy, oldest)
}

// diskArea is the file of an origin, so that a change writes little and damage
// stays with one site.
type diskArea struct {
	Version int
	Origin  string
	storage.Snapshot
}

func newStore(profile string) (*store, error) {
	s := &store{areas: map[areaID]*area{}, pages: map[*Page]bool{}, files: map[string]fileInfo{}}
	if profile == "" {
		return s, nil
	}
	s.dir = filepath.Join(profile, "storage")
	if privatedir.Ensure(s.dir, "storage") != nil {
		return nil, errStorage
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, errStorage
	}
	for _, f := range files {
		if info, err := f.Info(); err == nil && info.Mode().IsRegular() && filepath.Ext(f.Name()) == ".json" {
			s.files[f.Name()] = fileInfo{size: info.Size(), used: info.ModTime()}
		}
	}
	s.done, s.stopped = make(chan struct{}), make(chan struct{})
	go s.saveLoop()
	return s, nil
}

func fileName(origin string) string {
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(origin)))
}

// find returns an area, nil if there is none. A damaged file counts as none.
func (s *store) find(id areaID) (*area, error) {
	a := s.areas[id]
	name := fileName(id.origin)
	if _, ok := s.files[name]; a == nil && !id.session && ok {
		path := filepath.Join(s.dir, name)
		if err := privatedir.CheckFile(path); err != nil {
			return nil, err
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, storage.MaxMessage+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		var file diskArea
		a = &area{}
		if len(data) > storage.MaxMessage || ipc.Decode(data, &file) != nil || file.Version != 1 || file.Origin != id.origin || a.Restore(file.Snapshot) != nil {
			return nil, nil
		}
		if !s.room(id, a.Size) {
			return nil, storage.ErrQuota
		}
		a.saved = a.Revision
		s.size += a.Size
		s.areas[id] = a
		now := time.Now()
		os.Chtimes(path, now, now)
		s.files[name] = fileInfo{int64(len(data)), now, siteOf(id.origin)}
	}
	if a != nil {
		a.used = time.Now()
	}
	return a, nil
}

// room makes place for more bytes, or for another area, by dropping what no
// open page uses.
func (s *store) room(id areaID, size int) bool {
	full := func() bool {
		return s.size+size > maxTotal || s.areas[id] == nil && len(s.areas) >= maxAreas
	}
	if !full() {
		return true
	}
	var idle []areaID
	open := s.open()
	for other, a := range s.areas {
		if other != id && !open[other] && (s.dir == "" || other.session || a.saved == a.Revision) {
			idle = append(idle, other)
		}
	}
	slices.SortFunc(idle, func(a, b areaID) int { return s.areas[a].used.Compare(s.areas[b].used) })
	for _, other := range idle {
		s.drop(other)
		if !full() {
			return true
		}
	}
	return false
}

func (s *store) drop(id areaID) {
	s.size -= s.areas[id].Size
	delete(s.areas, id)
}

// open has the areas that open pages can use.
func (s *store) open() map[areaID]bool {
	open := map[areaID]bool{}
	for p := range s.pages {
		open[areaID{origin: p.area()}] = true
		open[areaID{origin: p.area(), tab: p.tab, session: true}] = true
	}
	return open
}

// Only the writer changes files. A busy page cannot queue a write per change.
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
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	var dirty []areaID
	open := s.open()
	for id, a := range s.areas {
		if id.session {
			continue
		}
		if a.saved != a.Revision {
			dirty = append(dirty, id)
		} else if !open[id] {
			s.drop(id)
		}
	}
	s.mu.Unlock()
	for _, id := range dirty {
		s.mu.Lock()
		file := diskArea{1, id.origin, s.areas[id].Snapshot()}
		s.mu.Unlock()
		name := fileName(id.origin)
		path := filepath.Join(s.dir, name)
		var size int64
		err := privatedir.CheckFile(path)
		if err == nil || os.IsNotExist(err) {
			if len(file.Entries) == 0 {
				if err = os.Remove(path); os.IsNotExist(err) {
					err = nil
				}
			} else {
				var data []byte
				if data, err = json.Marshal(file); err == nil {
					size = int64(len(data))
					err = safefile.Replace(path, func(w io.Writer) error { _, err := w.Write(data); return err })
				}
			}
		}
		if err != nil {
			continue // the next save tries again
		}
		s.mu.Lock()
		s.areas[id].saved = file.Revision
		if size == 0 {
			delete(s.files, name)
		} else {
			s.files[name] = fileInfo{size, time.Now(), siteOf(id.origin)}
		}
		s.mu.Unlock()
	}
	if len(dirty) > 0 {
		s.trim()
	}
}

// trim deletes the files over the limits that no open page uses.
func (s *store) trim() {
	s.mu.Lock()
	defer s.mu.Unlock()
	var total int64
	for _, f := range s.files {
		total += f.size
	}
	if total <= maxDisk && len(s.files) <= maxFiles {
		return
	}
	used := map[string]bool{}
	for id := range s.areas {
		if !id.session {
			used[fileName(id.origin)] = true
		}
	}
	for total > maxDisk || len(s.files) > maxFiles {
		name := evictable(s.files, used)
		if name == "" {
			return
		}
		if os.Remove(filepath.Join(s.dir, name)) != nil {
			used[name] = true
			continue
		}
		total -= s.files[name].size
		delete(s.files, name)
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
	for id := range s.areas {
		if id.session && id.tab == tab {
			s.drop(id)
		}
	}
}

// changes are the storage events that a page has yet to take.
type changes struct {
	list []storage.Change
	size int
	wake chan struct{}
}

// add drops the oldest changes over the limits. The page sees the gap in the
// revisions and reads the area again.
func (q *changes) add(c storage.Change) {
	q.list = append(q.list, c)
	q.size += weight(c)
	for len(q.list) > 1 && (len(q.list) > maxChanges || q.size > maxChangeSize) {
		q.next()
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *changes) next() storage.Change {
	c := q.list[0]
	q.list[0] = storage.Change{}
	q.list = q.list[1:]
	q.size -= weight(c)
	return c
}

func (s *store) register(p *Page) {
	if p.origin == "null" {
		return
	}
	p.changes.wake = make(chan struct{}, 1)
	s.mu.Lock()
	s.pages[p] = true
	s.mu.Unlock()
	go p.sendChanges()
}

func (s *store) unregister(p *Page) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pages, p)
	p.changes.list = nil
}

func (p *Page) sendChanges() {
	s := p.b.storage
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.changes.wake:
		}
		for p.ctx.Err() == nil {
			s.mu.Lock()
			if len(p.changes.list) == 0 {
				s.mu.Unlock()
				break
			}
			c := p.changes.next()
			s.mu.Unlock()
			data, err := json.Marshal(c)
			if err != nil {
				p.fail(ipc.CodeProtocol, "storage event")
				return
			}
			// A page that does not answer only misses events.
			ctx, cancel := context.WithTimeout(p.ctx, changeTime)
			p.conn.Call(ctx, ipc.StorageEvent, ipc.StorageParams{}, bytes.NewReader(data), nil)
			cancel()
		}
	}
}

func (p *Page) storageRequest(method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	var a ipc.StorageParams
	if ipc.Decode(params, &a) != nil || p.origin == "null" || len(p.area()) > maxOriginLength {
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
	id := areaID{origin: p.area(), session: a.Session}
	if a.Session {
		id.tab = p.tab
	}
	s := p.b.storage
	if method == ipc.StorageRead {
		s.mu.Lock()
		var snap storage.Snapshot
		a, err := s.find(id)
		if a != nil {
			snap = a.Snapshot()
		}
		s.mu.Unlock()
		if err != nil {
			return nil, nil, err
		}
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
	a, err := s.find(id)
	if err != nil {
		return 0, err
	}
	if a == nil {
		a = &area{used: time.Now()}
	}
	old, exists := a.Values[string(c.Key)]
	if exists {
		c.Old = []byte(old)
	}
	if c.Value != nil && !s.room(id, len(c.Key)+len(c.Value)) {
		return 0, storage.ErrQuota
	}
	before := a.Size
	changed, err := a.Apply(c)
	if err != nil || !changed {
		return a.Revision, err
	}
	s.size += a.Size - before
	s.areas[id] = a
	if !id.session {
		c.URL, c.Revision = p.URL(), a.Revision
		for peer := range s.pages {
			if peer != p && peer.area() == id.origin {
				peer.changes.add(c)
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
