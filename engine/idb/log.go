package idb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"reflect"

	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/safefile"
)

const maxLog = 32 << 20

var ErrLog = errors.New("invalid IndexedDB file")

// Each complete frame is one commit. A nil store or record deletes it.
type frame struct {
	Format       int
	Origin, Name string
	Version      uint64
	Stores       map[string]*patch
	Snapshot     map[string]*Database
}
type patch struct {
	Schema  Schema
	Next    uint64
	Records map[string]*Record
}

func delta(origin, name string, old, next *Database) frame {
	f := frame{Format: 1, Origin: origin, Name: name, Stores: map[string]*patch{}}
	if next == nil {
		return f
	}
	f.Version = next.Version
	if old == nil {
		old = copyDB(nil)
	}
	for name := range old.Stores {
		if next.Stores[name] == nil {
			f.Stores[name] = nil
		}
	}
	for name, s := range next.Stores {
		prev := old.Stores[name]
		if s == prev {
			continue
		}
		p := &patch{Schema: s.Schema, Next: s.Next, Records: map[string]*Record{}}
		f.Stores[name] = p
		if prev == nil {
			prev = &Store{}
		}
		for id := range prev.Records {
			if _, ok := s.Records[id]; !ok {
				p.Records[id] = nil
			}
		}
		for id, v := range s.Records {
			if !reflect.DeepEqual(v, prev.Records[id]) {
				p.Records[id] = &v
			}
		}
	}
	return f
}

func (f frame) apply(m *Manager) error {
	if f.Snapshot != nil {
		m.databases = f.Snapshot
		return nil
	}
	if f.Version == 0 {
		delete(m.databases, f.Name)
		return nil
	}
	d := copyDB(m.databases[f.Name])
	d.Version = f.Version
	for name, p := range f.Stores {
		if p == nil {
			delete(d.Stores, name)
			continue
		}
		s := d.Stores[name]
		if s == nil {
			s = &Store{Records: map[string]Record{}}
		}
		s.Schema, s.Next = p.Schema, p.Next
		for id, v := range p.Records {
			if v == nil {
				delete(s.Records, id)
			} else {
				s.Records[id] = *v
			}
		}
		d.Stores[name] = s
	}
	m.databases[f.Name] = d
	return nil
}

func encode(f frame) ([]byte, error) {
	body, err := json.Marshal(f)
	if err != nil || len(body) > maxLog-8 {
		return nil, ErrLog
	}
	data := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	data = binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(body))
	return append(data, body...), nil
}

func (m *Manager) restore(data []byte, origin string) (int, error) {
	at := 0
	for len(data)-at >= 8 {
		n := int(binary.BigEndian.Uint32(data[at:]))
		if n > maxLog-8 {
			return 0, ErrLog
		}
		if n > len(data)-at-8 {
			break
		}
		body := data[at+8 : at+8+n]
		var f frame
		if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(data[at+4:]) || json.Unmarshal(body, &f) != nil || f.Format != 1 || f.Origin != origin {
			return 0, ErrLog
		}
		if err := f.apply(m); err != nil {
			return 0, err
		}
		at += 8 + n
	}
	size := 0
	if len(m.databases) > MaxDatabases {
		return 0, ErrLog
	}
	for _, d := range m.databases {
		if d == nil || d.Version == 0 || len(d.Stores) > MaxStores {
			return 0, ErrLog
		}
		for _, s := range d.Stores {
			if s == nil || s.Records == nil || len(s.Records) > MaxRecords || len(s.Schema.Indexes) > MaxIndexes {
				return 0, ErrLog
			}
			for id, r := range s.Records {
				if !r.Key.Valid() || r.Key.id() != id {
					return 0, ErrLog
				}
				for _, keys := range r.Indexes {
					for i := range keys {
						if !keys[i].Valid() {
							return 0, ErrLog
						}
					}
				}
			}
		}
		size += d.size()
		if size > MaxOrigin {
			return 0, ErrLog
		}
	}
	return at, nil
}

// OpenFile reads just this origin. A torn tail is discarded before another
// append. A file with a damaged frame is set aside, and the origin starts empty.
func OpenFile(path, origin string) (*Manager, error) {
	m := New()
	size := 0
	if err := privatedir.CheckFile(path); err == nil {
		f, err := os.Open(path)
		if err != nil {
			return nil, ErrLog
		}
		data, err := io.ReadAll(io.LimitReader(f, maxLog+1))
		f.Close()
		if err != nil || len(data) > maxLog {
			return nil, ErrLog
		}
		size, err = m.restore(data, origin)
		if err != nil {
			// Without this a site could never store anything again.
			if os.Rename(path, path+".damaged") != nil {
				return nil, ErrLog
			}

			m = New()
			size, data = 0, nil
		}
		if size < len(data) && os.Truncate(path, int64(size)) != nil {
			return nil, ErrLog
		}
	} else if !os.IsNotExist(err) {
		return nil, ErrLog
	}
	m.save = func(name string, old, next *Database) error {
		data, err := encode(delta(origin, name, old, next))
		if err != nil {
			return err
		}
		if err := privatedir.CheckFile(path); err != nil && !os.IsNotExist(err) {
			return ErrLog
		}
		if size+len(data) > maxLog || size > 4<<20 && size > 2*m.size() {
			snap := map[string]*Database{}
			for k, v := range m.databases {
				snap[k] = v
			}
			if next == nil {
				delete(snap, name)
			} else {
				snap[name] = next
			}
			data, err = encode(frame{Format: 1, Origin: origin, Snapshot: snap})
			if err != nil {
				return err
			}
			if err = safefile.Replace(path, func(w io.Writer) error { _, err := io.Copy(w, bytes.NewReader(data)); return err }); err != nil {
				return err
			}
			size = len(data)
		} else {
			if err = safefile.Append(path, data); err != nil {
				if os.Truncate(path, int64(size)) != nil {
					m.save = func(string, *Database, *Database) error { return ErrLog }
				}
				return err
			}
			size += len(data)
		}
		return nil
	}
	return m, nil
}

func (m *Manager) size() int {
	n := 0
	for _, d := range m.databases {
		n += d.size()
	}
	return n
}

func (m *Manager) Size() int { m.mu.Lock(); defer m.mu.Unlock(); return m.size() }
