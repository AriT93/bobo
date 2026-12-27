package web

import (
	"github.com/AriT93/bobo/engine/storage"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// StorageHost shares storage across documents. Without it a page has its own.
type StorageHost interface {
	ReadStorage(session bool) (storage.Snapshot, error)
	WriteStorage(session bool, c storage.Change) (uint64, error)
}

type storageArea struct {
	w               *Window
	session, loaded bool
	area            storage.Area
}

func (w *Window) SessionStorage() (api.Storage, error) { return w.session.access() }
func (w *Window) LocalStorage() (api.Storage, error)   { return w.local.access() }

func (s *storageArea) access() (api.Storage, error) {
	if s.w.Origin() == "null" {
		return nil, idl.NewDOMException("SecurityError", "opaque origin")
	}
	if !s.loaded {
		if h, ok := s.w.host.(StorageHost); ok {
			snap, err := h.ReadStorage(s.session)
			if err != nil || s.area.Restore(snap) != nil {
				return nil, idl.NewDOMException("SecurityError", "storage unavailable")
			}
		}
		s.loaded = true
	}
	return s, nil
}

func (*storageArea) IDLName() string  { return "Storage" }
func (s *storageArea) Length() uint32 { return uint32(len(s.area.Keys)) }
func (s *storageArea) Key(i uint32) (*string, error) {
	if int64(i) < int64(len(s.area.Keys)) {
		return &s.area.Keys[i], nil
	}
	return nil, nil
}
func (s *storageArea) GetItem(k string) (*string, error) {
	v, ok := s.area.Values[k]
	return value(v, ok)
}
func (s *storageArea) SetItem(k, v string) error {
	return s.write(storage.Change{Key: []byte(k), Value: []byte(v)})
}
func (s *storageArea) RemoveItem(k string) error  { return s.write(storage.Change{Key: []byte(k)}) }
func (s *storageArea) Clear() error               { return s.write(storage.Change{}) }
func (s *storageArea) SupportedNames() []string   { return s.area.Keys }
func (s *storageArea) SupportsName(k string) bool { _, ok := s.area.Values[k]; return ok }

func (s *storageArea) write(c storage.Change) error {
	if h, ok := s.w.host.(StorageHost); ok {
		rev, err := h.WriteStorage(s.session, c)
		if err != nil {
			return idl.NewDOMException("QuotaExceededError", "storage unavailable")
		}
		if rev == s.area.Revision {
			return nil
		}
		if rev != s.area.Revision+1 {
			s.loaded = false
			_, err = s.access()
			return err
		}
	}
	if _, err := s.area.Apply(c); err != nil {
		return idl.NewDOMException("QuotaExceededError", "the storage is full")
	}
	return nil
}

// StorageChanged runs on the page loop. A synchronous write may have already
// brought the snapshot past this event.
func (p *Page) StorageChanged(c storage.Change) error {
	s := p.w.local
	if s.loaded && c.Revision > s.area.Revision {
		if c.Revision != s.area.Revision+1 {
			s.loaded = false
		} else if _, err := s.area.Apply(c); err != nil {
			s.loaded = false
		}
	}
	if _, err := s.access(); err != nil {
		return err
	}
	str := func(b []byte) *string {
		if b == nil {
			return nil
		}
		v := string(b)
		return &v
	}
	e := &storageEvent{event: event{w: p.w}, i: api.StorageEventInit{Key: str(c.Key), OldValue: str(c.Old), NewValue: str(c.Value), Url: c.URL, StorageArea: s}}
	e.init("storage", api.EventInit{})
	p.w.fireEvent(p.w.t, e)
	return nil
}
