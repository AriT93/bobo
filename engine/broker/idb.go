package broker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/idb"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/privatedir"
)

// Bound the number of resident origins separately from the per-origin quota.
// A database with a connection stays in memory, so the pages of one top-level
// site may only have some of them.
const (
	maxDBOrigins     = 8
	maxDBSiteOrigins = 4
)

type databasePool struct {
	trimming sync.Mutex
	mu       sync.Mutex
	next     atomic.Uint64
	dir      string
	origins  map[string]*resident
	sites    map[string]string // of the files this process used
}
type resident struct {
	mu      sync.Mutex
	busy    int
	loaded  bool
	manager *idb.Manager
	used    time.Time
	top     string // the top-level site it was opened for
}

func (pool *databasePool) init(profile string) error {
	pool.origins = map[string]*resident{}
	pool.sites = map[string]string{}
	if profile == "" {
		return nil
	}
	pool.dir = filepath.Join(profile, "indexeddb")
	if privatedir.Ensure(pool.dir, "indexeddb") != nil {
		return errors.New("unsafe IndexedDB directory")
	}
	return nil
}

func (pool *databasePool) close(p *Page) {
	pool.mu.Lock()
	db := pool.origins[p.area()]
	pool.mu.Unlock()
	if db != nil {
		db.mu.Lock()
		defer db.mu.Unlock()
		db.manager.Close(p.dbID)
	}
}

// An origin in use cannot be evicted. Keep disk access and transactions
// outside the pool lock so another origin can make progress.
func (pool *databasePool) acquire(origin, top string) *resident {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if db := pool.origins[origin]; db != nil {
		db.busy++
		db.used = time.Now()
		return db
	}
	same := 0
	for _, d := range pool.origins {
		if d.top == top {
			same++
		}
	}
	if full := same >= maxDBSiteOrigins; full || len(pool.origins) >= maxDBOrigins {
		var oldest string
		for name, d := range pool.origins {
			if full && d.top != top {
				continue
			}
			if d.busy == 0 && d.manager.Idle() && (oldest == "" || d.used.Before(pool.origins[oldest].used)) {
				oldest = name
			}
		}
		if oldest == "" {
			return nil
		}
		delete(pool.origins, oldest)
	}
	db := &resident{manager: idb.New(), used: time.Now(), busy: 1, top: top}
	pool.origins[origin] = db
	pool.sites[fileName(origin)+".log"] = siteOf(origin)
	return db
}

func (pool *databasePool) run(p *Page, r idb.Request) idb.Result {
	db := pool.acquire(p.area(), p.topSite)
	if db == nil {
		return idb.Result{Error: "QuotaExceededError"}
	}
	defer func() { pool.mu.Lock(); db.busy--; pool.mu.Unlock() }()
	db.mu.Lock()
	defer db.mu.Unlock()
	if p.ctx.Err() != nil {
		return idb.Result{Error: "AbortError"}
	}
	if pool.dir != "" && !db.loaded {
		path := filepath.Join(pool.dir, fileName(p.area())+".log")
		m, err := idb.OpenFile(path, p.area())
		if err != nil {
			return idb.Result{Error: "UnknownError"}
		}
		db.manager = m
		db.loaded = true
	}
	out := db.manager.Do(p.dbID, r)
	if p.ctx.Err() != nil {
		db.manager.Close(p.dbID)
	}
	if pool.dir != "" && (r.Op == "commit" || r.Op == "deleteDatabase") {
		pool.trim()
	}
	return out
}

func (pool *databasePool) trim() {
	pool.trimming.Lock()
	defer pool.trimming.Unlock()
	files, err := os.ReadDir(pool.dir)
	if err != nil {
		return
	}
	var size int64
	infos := map[string]fileInfo{}
	active := map[string]bool{}
	pool.mu.Lock()
	for origin := range pool.origins {
		active[fileName(origin)+".log"] = true
	}
	sites := maps.Clone(pool.sites)
	pool.mu.Unlock()
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".log" {
			continue
		}
		if info, err := f.Info(); err == nil && info.Mode().IsRegular() {
			size += info.Size()
			infos[f.Name()] = fileInfo{info.Size(), info.ModTime(), sites[f.Name()]}
		}
	}
	for size > maxDisk || len(files) > maxFiles {
		oldest := evictable(infos, active)
		if oldest == "" {
			return
		}
		pool.mu.Lock()
		if !pool.active(oldest) && os.Remove(filepath.Join(pool.dir, oldest)) == nil {
			size -= infos[oldest].size
			files = files[:len(files)-1]
			delete(infos, oldest)
		} else {
			active[oldest] = true
		}
		pool.mu.Unlock()
	}
}

func (pool *databasePool) active(name string) bool {
	for origin := range pool.origins {
		if fileName(origin)+".log" == name {
			return true
		}
	}
	return false
}

func (p *Page) databaseRequest(params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	if p.origin == "null" || len(p.origin) > maxOriginLength || ipc.Decode(params, &struct{}{}) != nil {
		return nil, nil, ipc.Violation("IndexedDB access")
	}
	if !p.dbBusy.CompareAndSwap(false, true) {
		return nil, nil, ipc.Violation("concurrent IndexedDB requests")
	}
	release := true
	defer func() {
		if release {
			p.dbBusy.Store(false)
		}
	}()
	data, err := io.ReadAll(io.LimitReader(body, idb.MaxMessage+1))
	var req idb.Request
	if err != nil || len(data) > idb.MaxMessage || ipc.Decode(data, &req) != nil {
		return nil, nil, ipc.Violation("IndexedDB request")
	}
	out := p.b.databases.run(p, req)
	reply, err := json.Marshal(out)
	if err != nil || len(reply) > idb.MaxMessage {
		reply = []byte(`{"Error":"QuotaExceededError"}`)
	}
	release = false
	return nil, &dbReply{Reader: bytes.NewReader(reply), page: p}, nil
}

type dbReply struct {
	*bytes.Reader
	page *Page
}

func (r *dbReply) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if err == io.EOF {
		r.Close()
	}
	return n, err
}
func (r *dbReply) Close() error {
	if r.page != nil {
		r.page.dbBusy.Store(false)
		r.page = nil
	}
	return nil
}
