package fetch

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cache is a private HTTP cache. A nonempty directory enables persistence.
// Use a dedicated directory owned by this cache, one instance at a time.
type Cache struct {
	mu          sync.Mutex
	entries     map[string]*entry
	dir         string
	size, limit int64
}

type entry struct {
	Peer       netip.Addr
	StatusText string
	Key        string
	Vary       map[string]string
	Header     http.Header
	Status     int
	Data       []byte
	Received   time.Time
	Age        int64
	used       time.Time
	size       int64
}

// NewCache bounds the total serialized entries in memory and on disk.
func NewCache(limit int64, dir string) (*Cache, error) {
	if limit <= 0 {
		return nil, ErrRequest
	}
	c := &Cache{limit: limit, dir: dir, entries: make(map[string]*entry)}
	if dir == "" {
		return c, nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".fetch") || !file.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, file.Name())
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		if info.Size() > limit {
			if err := os.Remove(path); err != nil {
				return nil, err
			}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var e entry
		if json.Unmarshal(data, &e) != nil || e.id() != file.Name() || !e.Peer.IsValid() || !cacheable(e.Status, e.Header) {
			if err := os.Remove(path); err != nil {
				return nil, err
			}
			continue
		}
		e.size = info.Size()
		e.used = e.Received
		c.entries[file.Name()] = &e
		c.size += e.size
	}
	if err := c.trim(); err != nil {
		return nil, err
	}
	return c, nil
}

func (e *entry) id() string {
	data, _ := json.Marshal(e.Vary)
	return fmt.Sprintf("%x.fetch", sha256.Sum256(append([]byte(e.Key), data...)))
}

func (c *Cache) remove(id string) error {
	if c.dir != "" {
		if err := os.Remove(filepath.Join(c.dir, id)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	c.size -= c.entries[id].size
	delete(c.entries, id)
	return nil
}

func (c *Cache) trim() error {
	for c.size > c.limit {
		var oldest string
		for id, e := range c.entries {
			if oldest == "" || e.used.Before(c.entries[oldest].used) {
				oldest = id
			}
		}
		if err := c.remove(oldest); err != nil {
			return err
		}
	}
	return nil
}

func (c *Cache) put(e *entry) {
	data, err := json.Marshal(e)
	if err != nil || int64(len(data)) > c.limit {
		return
	}
	e.size = int64(len(data))
	e.used = time.Now()
	id := e.id()
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev := c.entries[id]; prev != nil {
		if prev.Received.After(e.Received) || c.remove(id) != nil {
			return
		}
	}
	if c.dir != "" {
		f, err := os.CreateTemp(c.dir, "pending-")
		if err != nil {
			return
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil || closeErr != nil || os.Rename(f.Name(), filepath.Join(c.dir, id)) != nil {
			return
		}
	}
	c.entries[id] = e
	c.size += e.size
	c.trim()
}

func (c *Cache) invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, e := range c.entries {
		if e.Key == key {
			c.remove(id)
		}
	}
}

func cacheKey(r *Request) string { return r.TopLevelSite + "\x00" + r.URL.Serialize(true) }

func fingerprint(h http.Header, name string) string {
	data, _ := json.Marshal(h.Values(name))
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (c *Cache) find(key string, h http.Header) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	var best *entry
	for _, e := range c.entries {
		if e.Key != key || best != nil && !best.Received.Before(e.Received) {
			continue
		}
		match := true
		for name, value := range e.Vary {
			if value != fingerprint(h, name) {
				match = false
				break
			}
		}
		if match {
			best = e
		}
	}
	if best != nil {
		best.used = time.Now()
	}
	return best
}

func directives(h http.Header) map[string]string {
	values := make(map[string]string)
	for _, line := range h.Values("Cache-Control") {
		for _, part := range strings.Split(line, ",") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			name = strings.ToLower(name)
			if _, exists := values[name]; exists {
				values[name] = "invalid"
			} else {
				values[name] = strings.Trim(value, "\"")
			}
		}
	}
	return values
}

func cacheable(status int, h http.Header) bool {
	d := directives(h)
	if _, no := d["no-store"]; no || tokens(h.Values("Vary"), true)["*"] {
		return false
	}
	switch status {
	case 200, 203, 204, 300, 301, 308, 404, 405, 410, 414, 501:
		return true
	case 302, 307:
		_, ok := d["max-age"]
		return ok || h.Get("Expires") != ""
	}
	return false
}

func seconds(s string) int64 {
	n, err := strconv.ParseUint(s, 10, 63)
	if err != nil {
		return 0
	}
	return int64(min(n, 1<<31))
}

func (e *entry) age() int64 { return e.Age + max(0, int64(time.Since(e.Received)/time.Second)) }

func (e *entry) usable(mode CacheMode) bool {
	d := directives(e.Header)
	if _, validate := d["no-cache"]; validate || mode == NoCache {
		return false
	}
	if _, must := d["must-revalidate"]; !must && (mode == ForceCache || mode == OnlyIfCached) {
		return true
	}
	if ttl, ok := d["max-age"]; ok {
		return e.age() < seconds(ttl)
	}
	date, err := http.ParseTime(e.Header.Get("Date"))
	if err != nil {
		date = e.Received
	}
	if expires, err := http.ParseTime(e.Header.Get("Expires")); err == nil {
		return e.age() < int64(expires.Sub(date)/time.Second)
	}
	modified, err := http.ParseTime(e.Header.Get("Last-Modified"))
	return err == nil && e.age() < int64(date.Sub(modified)/time.Second)/10
}

func (e *entry) response(r *Request) *Response {
	h := e.Header.Clone()
	h.Set("Age", strconv.FormatInt(e.age(), 10))
	return &Response{peer: e.Peer, AddressSpace: AddressSpaceOf(e.Peer), StatusText: e.StatusText, URL: r.URL, Status: e.Status, Header: h, Body: io.NopCloser(bytes.NewReader(e.Data))}
}

func newEntry(r *Request, h http.Header, res *Response) *entry {
	e := &entry{Peer: res.peer, StatusText: res.StatusText, Key: cacheKey(r), Status: res.Status, Header: res.Header.Clone(), Received: time.Now(), Vary: make(map[string]string)}
	e.Header.Del("Set-Cookie")
	e.Header.Del("Set-Cookie2")
	e.Age = seconds(e.Header.Get("Age"))
	if date, err := http.ParseTime(e.Header.Get("Date")); err == nil {
		e.Age = max(e.Age, int64(e.Received.Sub(date)/time.Second))
	}
	// Keep credentialed representations apart even if the server omits Vary.
	names := tokens(e.Header.Values("Vary"), true)
	for _, name := range []string{"cookie", "authorization", "origin"} {
		names[name] = true
	}
	for name := range names {
		e.Vary[name] = fingerprint(h, name)
	}
	return e
}

type recording struct {
	io.ReadCloser
	cache  *Cache
	entry  *entry
	budget *budget
	site   string
	held   int64
}

// stop ends the recording. What the cache took is no longer counted here.
func (b *recording) stop() {
	b.entry = nil
	b.budget.give(b.site, b.held)
	b.held = 0
}

func (b *recording) Close() error {
	b.stop()
	return b.ReadCloser.Close()
}

func (b *recording) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.entry != nil {
		if int64(len(b.entry.Data))+int64(n) > b.cache.limit || !b.budget.take(b.site, int64(n)) {
			b.stop()
		} else {
			b.held += int64(n)
			b.entry.Data = append(b.entry.Data, p[:n]...)
			if err == io.EOF {
				b.cache.put(b.entry)
			}
			if err != nil {
				b.stop()
			}
		}
	}
	return n, err
}

func (c *Cache) record(r *Request, h http.Header, res *Response, b *budget) {
	if !res.peer.IsValid() || !cacheable(res.Status, res.Header) {
		return
	}
	e := newEntry(r, h, res)
	if redirectStatus(res.Status) || res.Status == 204 {
		c.put(e)
		return
	}
	res.Body = &recording{ReadCloser: res.Body, cache: c, entry: e, budget: b, site: r.TopLevelSite}
}

func (c *Cache) validated(r *Request, h http.Header, old *entry, res *Response) *Response {
	res.Body.Close()
	merged := old.response(r)
	merged.AddressSpace, merged.peer = res.AddressSpace, res.peer
	merged.Header.Del("Age")
	for k, v := range res.Header {
		if !slices.Contains([]string{"Content-Length", "Content-Encoding", "Content-Range", "Transfer-Encoding", "Connection"}, k) {
			merged.Header[k] = v
		}
	}
	c.mu.Lock()
	if c.entries[old.id()] == old {
		c.remove(old.id())
	}
	c.mu.Unlock()
	if cacheable(merged.Status, merged.Header) {
		e := newEntry(r, h, merged)
		e.Data = old.Data
		c.put(e)
	}
	return merged
}
