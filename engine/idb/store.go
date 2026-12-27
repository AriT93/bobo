package idb

import (
	"encoding/json"
	"maps"
	"slices"
	"sort"
)

// manyRows is how many rows of an index a change moves one by one. With more,
// the index is sorted anew when it is next read.
const manyRows = 32

// rows gives the entries of an index, or of the store itself, in order and
// without values. They are sorted once and kept up to date after that.
func (s *Store) rows(index string, has bool) []Row {
	key := "p"
	if index != "" || has {
		key = "i" + index
	}
	if rows, ok := s.order[key]; ok {
		return rows
	}
	rows := make([]Row, 0, len(s.Records))
	for _, v := range s.Records {
		if key == "p" {
			rows = append(rows, Row{Key: v.Key, Primary: v.Key})
			continue
		}
		for _, k := range v.Indexes[index] {
			rows = append(rows, Row{Key: k, Primary: v.Key})
		}
	}
	slices.SortFunc(rows, compareRows)
	if s.order == nil {
		s.order = map[string][]Row{}
	}
	s.order[key] = rows
	return rows
}

// lowest gives the place of the first row whose key is not below k.
func lowest(rows []Row, k Key) int {
	return sort.Search(len(rows), func(i int) bool { return Compare(rows[i].Key, k) >= 0 })
}

// highest gives the place after the last row whose key is not above k.
func highest(rows []Row, k Key) int {
	return sort.Search(len(rows), func(i int) bool { return Compare(rows[i].Key, k) > 0 })
}

// within gives the rows of a range.
func within(rows []Row, r Range) []Row {
	if r.Upper != nil {
		if r.UpperOpen {
			rows = rows[:lowest(rows, *r.Upper)]
		} else {
			rows = rows[:highest(rows, *r.Upper)]
		}
	}
	if r.Lower != nil {
		if r.LowerOpen {
			rows = rows[highest(rows, *r.Lower):]
		} else {
			rows = rows[lowest(rows, *r.Lower):]
		}
	}
	return rows
}

// copy makes a store that may be changed while others read this one.
func (s *Store) copy() *Store {
	next := &Store{Schema: s.Schema, Next: s.Next, Records: maps.Clone(s.Records), bytes: s.bytes, order: map[string][]Row{}}
	for key, rows := range s.order {
		next.order[key] = slices.Clone(rows)
	}
	return next
}

func (t *transaction) owns(s *Store) {
	if t.own == nil {
		t.own = map[*Store]bool{}
	}
	t.own[s] = true
}

// change gives the store that this transaction may write to: a copy, which the
// first write makes.
func (t *transaction) change(s *Store, name string) *Store {
	if t.own[s] {
		return s
	}
	next := s.copy()
	t.owns(next)
	t.db.Stores[name] = next
	return next
}

func (s *Store) set(id string, v Record) {
	old, exists := s.Records[id]
	s.size()
	if exists {
		s.bytes -= old.size(id)
	}
	s.bytes += v.size(id)
	s.Records[id] = v
	for key := range s.order {
		if key == "p" {
			if !exists {
				s.move(key, v.Key, nil, []Key{v.Key})
			}
			continue
		}
		s.move(key, v.Key, old.Indexes[key[1:]], v.Indexes[key[1:]])
	}
}

func (s *Store) remove(r Range, all bool) {
	if all {
		clear(s.Records)
		s.order, s.bytes = nil, 0
		return
	}
	rows := slices.Clone(within(s.rows("", false), r))
	if len(rows) > manyRows {
		defer func() { s.order = nil }()
	}
	s.size()
	for _, row := range rows {
		id := row.Primary.id()
		v := s.Records[id]
		s.bytes -= v.size(id)
		delete(s.Records, id)
		if len(rows) > manyRows {
			continue
		}
		for key := range s.order {
			if key == "p" {
				s.move(key, v.Key, []Key{v.Key}, nil)
			} else {
				s.move(key, v.Key, v.Indexes[key[1:]], nil)
			}
		}
	}
}

// move replaces the rows of a record in one index.
func (s *Store) move(key string, primary Key, old, next []Key) {
	if len(old)+len(next) > manyRows {
		delete(s.order, key)
		return
	}
	rows := s.order[key]
	for _, k := range old {
		if at, ok := slices.BinarySearchFunc(rows, Row{Key: k, Primary: primary}, compareRows); ok {
			rows = slices.Delete(rows, at, at+1)
		}
	}
	for _, k := range next {
		row := Row{Key: k, Primary: primary}
		if at, ok := slices.BinarySearchFunc(rows, row, compareRows); !ok {
			rows = slices.Insert(rows, at, row)
		}
	}
	s.order[key] = rows
}

// size is about what the store takes in memory. It is counted once and kept up
// to date after that.
func (s *Store) size() int {
	if s.bytes == 0 {
		b, _ := json.Marshal(s.Schema)
		s.bytes = len(b) + 64
		for id, v := range s.Records {
			s.bytes += v.size(id)
		}
	}
	return s.bytes
}

func (v Record) size(id string) int {
	n := len(id) + len(v.Value) + 64
	for name, keys := range v.Indexes {
		n += len(name) + 16
		for _, k := range keys {
			n += k.size()
		}
	}
	return n
}

func (k Key) size() int {
	n := len(k.Text) + 64
	for _, item := range k.Items {
		n += item.size()
	}
	return n
}
