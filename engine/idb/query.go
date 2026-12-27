package idb

import "slices"

func compareRows(a, b Row) int {
	if n := Compare(a.Key, b.Key); n != 0 {
		return n
	}
	return Compare(a.Primary, b.Primary)
}

func (t *transaction) query(s *Store, r Request, m *Manager) Result {
	var c *cursor
	if r.Op == "cursor" {
		if len(t.cursors) >= MaxCursors {
			return failure("QuotaExceededError")
		}
		switch r.Direction {
		case "next", "nextunique", "prev", "prevunique":
		default:
			return failure("DataError")
		}
		if t.cursors == nil {
			t.cursors = map[uint64]*cursor{}
		}
		r.Cursor = m.id()
		c = &cursor{store: r.Store, index: r.Index, direction: r.Direction, range_: r.Range}
		t.cursors[r.Cursor] = c
	} else if r.Op == "continue" {
		c = t.cursors[r.Cursor]
		if c == nil || c.store != r.Store || c.index != r.Index {
			return failure("InvalidStateError")
		}
		r.Range, r.Direction = c.range_, c.direction
		if r.Key != nil && !r.Key.Valid() || r.Primary != nil && !r.Primary.Valid() {
			return failure("DataError")
		}
	}
	reverse := r.Direction == "prev" || r.Direction == "prevunique"
	unique := r.Direction == "nextunique" || r.Direction == "prevunique"
	var rows []Row
	for _, v := range s.Records {
		keys := v.Indexes[r.Index]
		if r.Index == "" && !r.HasIndex {
			keys = []Key{v.Key}
		}
		for _, k := range keys {
			if !r.Range.Contains(k) {
				continue
			}
			row := Row{Key: k, Primary: v.Key}
			if !r.KeysOnly {
				row.Value = v.Value
			}
			if c != nil && c.last != nil {
				n := compareRows(row, *c.last)
				if unique {
					n = Compare(k, c.last.Key)
				}
				if reverse && n >= 0 || !reverse && n <= 0 {
					continue
				}
				if r.Key != nil {
					n = Compare(k, *r.Key)
					if n == 0 && r.Primary != nil {
						n = Compare(v.Key, *r.Primary)
					}
					if reverse && n > 0 || !reverse && n < 0 {
						continue
					}
				}
			}
			rows = append(rows, row)
			if len(rows) > MaxRecords {
				return failure("QuotaExceededError")
			}
		}
	}
	if r.Op == "count" {
		return Result{Count: len(rows)}
	}
	slices.SortFunc(rows, compareRows)
	if reverse {
		if unique {
			rows = slices.CompactFunc(rows, func(a, b Row) bool { return Compare(a.Key, b.Key) == 0 })
		}
		slices.Reverse(rows)
	}
	if r.Op == "get" && len(rows) > 1 {
		rows = rows[:1]
	}
	if c != nil {
		if r.Count < 1 {
			r.Count = 1
		}
		if len(rows) < r.Count {
			delete(t.cursors, r.Cursor)
			return Result{}
		}
		row := rows[r.Count-1]
		c.last = &Row{Key: row.Key, Primary: row.Primary}
		return Result{Cursor: r.Cursor, Rows: []Row{row}}
	}
	if r.Count > 0 && len(rows) > r.Count {
		rows = rows[:r.Count]
	}
	size := 0
	for _, v := range rows {
		size += len(v.Value) + len(v.Key.id()) + len(v.Primary.id()) + 64
		if size > MaxMessage {
			return failure("QuotaExceededError")
		}
	}
	return Result{Rows: rows}
}
