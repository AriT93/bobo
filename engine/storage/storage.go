// Package storage holds one ordered Web Storage area.
package storage

import "errors"

const (
	MaxSize = 5 << 20
	MaxKeys = 4096
	MaxKey  = 64 << 10
	// The wire uses base64 for DOM strings, including unpaired surrogates.
	MaxMessage = 8 << 20
)

var ErrQuota = errors.New("storage quota exceeded")

type Entry struct{ Key, Value []byte }
type Snapshot struct {
	Revision uint64
	Entries  []Entry
}

// Nil Key clears the area. Nil Value removes a key.
type Change struct {
	Key, Value, Old []byte
	Revision        uint64
	URL             string
}

type Area struct {
	Keys     []string
	Values   map[string]string
	Size     int
	Revision uint64
}

func (a *Area) Snapshot() Snapshot {
	s := Snapshot{Revision: a.Revision}
	for _, k := range a.Keys {
		s.Entries = append(s.Entries, Entry{[]byte(k), []byte(a.Values[k])})
	}
	return s
}

func (a *Area) Restore(s Snapshot) error {
	var next Area
	for _, e := range s.Entries {
		if e.Key == nil || e.Value == nil {
			return ErrQuota
		}
		if _, ok := next.Values[string(e.Key)]; ok {
			return ErrQuota
		}
		if _, err := next.Apply(Change{Key: e.Key, Value: e.Value}); err != nil {
			return err
		}
	}
	next.Revision = s.Revision
	*a = next
	return nil
}

// Apply advances the revision only on a change.
func (a *Area) Apply(c Change) (bool, error) {
	if c.Key == nil {
		if len(a.Keys) == 0 {
			return false, nil
		}
		a.Keys, a.Values, a.Size = nil, nil, 0
	} else {
		k, v := string(c.Key), string(c.Value)
		old, ok := a.Values[k]
		if c.Value == nil {
			if !ok {
				return false, nil
			}
			a.Size -= len(k) + len(old)
			delete(a.Values, k)
			for i, key := range a.Keys {
				if key == k {
					a.Keys = append(a.Keys[:i], a.Keys[i+1:]...)
					break
				}
			}
		} else {
			if ok && old == v {
				return false, nil
			}
			size := a.Size + len(v) - len(old)
			if !ok {
				size += len(k)
			}
			if size > MaxSize || len(k) > MaxKey || !ok && len(a.Keys) >= MaxKeys {
				return false, ErrQuota
			}
			if a.Values == nil {
				a.Values = map[string]string{}
			}
			if !ok {
				a.Keys = append(a.Keys, k)
			}
			a.Values[k], a.Size = v, size
		}
	}
	a.Revision++
	return true, nil
}
