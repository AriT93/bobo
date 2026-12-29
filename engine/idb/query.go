package idb

import "sort"

func compareRows(a, b Row) int {
	if n := Compare(a.Key, b.Key); n != 0 {
		return n
	}
	return Compare(a.Primary, b.Primary)
}

func (t *transaction) query(s *Store, r Request, m *Manager) Result {
	if r.Op == "getAll" || r.Op == "getAllRecords" {
		switch r.Direction {
		case "", "next", "prev", "nextunique", "prevunique":
		default:
			return failure("TypeError")
		}
	}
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
	rows := within(s.rows(r.Index, r.HasIndex), r.Range)
	if r.Op == "getAll" || r.Op == "getAllRecords" {
		rows = append([]Row(nil), rows...)
		if r.Direction == "prevunique" {
			reversed := make([]Row, 0, len(rows))
			for end := len(rows); end > 0; {
				start := end - 1
				for start > 0 && Compare(rows[start-1].Key, rows[end-1].Key) == 0 {
					start--
				}
				reversed = append(reversed, rows[start:end]...)
				end = start
			}
			rows = reversed
		} else if r.Direction == "prev" {
			for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
		if r.Direction == "nextunique" || r.Direction == "prevunique" {
			unique := rows[:0]
			for _, row := range rows {
				if len(unique) == 0 || Compare(unique[len(unique)-1].Key, row.Key) != 0 {
					unique = append(unique, row)
				}
			}
			rows = unique
		}
	}
	value := func(row Row) Row {
		if !r.KeysOnly {
			row.Value = s.Records[row.Primary.id()].Value
		}
		return row
	}
	if r.Op == "count" {
		return Result{Count: len(rows)}
	}
	if c != nil {
		at := c.step(rows, r)
		if at < 0 {
			delete(t.cursors, r.Cursor)
			return Result{}
		}
		row := rows[at]
		c.last = &row
		return Result{Cursor: r.Cursor, Rows: []Row{value(row)}}
	}
	if r.Op == "get" {
		r.Count = 1
	}
	if r.Count > 0 && len(rows) > r.Count {
		rows = rows[:r.Count]
	}
	size := 0
	out := make([]Row, 0, len(rows))
	for _, row := range rows {
		row = value(row)
		size += len(row.Value) + len(row.Key.id()) + len(row.Primary.id()) + 64
		if size > MaxMessage {
			return failure("QuotaExceededError")
		}
		out = append(out, row)
	}
	return Result{Rows: out}
}

// step gives the place of the row that a cursor goes to, or -1 at its end.
func (c *cursor) step(rows []Row, r Request) int {
	unique := c.direction == "nextunique" || c.direction == "prevunique"
	left := max(r.Count, 1) - 1
	compare := func(row Row, k Key, primary *Key) int {
		n := Compare(row.Key, k)
		if n == 0 && primary != nil {
			n = Compare(row.Primary, *primary)
		}
		return n
	}
	// The first row that is not below a key, and a primary key if there is one.
	from := func(k Key, primary *Key) int {
		return sort.Search(len(rows), func(i int) bool { return compare(rows[i], k, primary) >= 0 })
	}
	// The first row that is above it.
	after := func(k Key, primary *Key) int {
		return sort.Search(len(rows), func(i int) bool { return compare(rows[i], k, primary) > 0 })
	}
	var last *Key
	if c.last != nil && !unique {
		last = &c.last.Primary
	}
	if c.direction == "next" || c.direction == "nextunique" {
		at := 0
		if c.last != nil {
			at = after(c.last.Key, last)
			if r.Key != nil {
				at = max(at, from(*r.Key, r.Primary))
			}
		}
		for ; unique && left > 0 && at < len(rows); left-- {
			at = after(rows[at].Key, nil)
		}
		if left >= len(rows)-at {
			return -1
		}
		return at + left
	}
	at := len(rows) - 1
	if c.last != nil {
		at = from(c.last.Key, last) - 1
		if r.Key != nil {
			at = min(at, after(*r.Key, r.Primary)-1)
		}
	}
	for ; unique && left > 0 && at >= 0; left-- {
		at = from(rows[at].Key, nil) - 1
	}
	if left > at {
		return -1
	}
	if unique {
		return from(rows[at].Key, nil)
	}
	return at - left
}
