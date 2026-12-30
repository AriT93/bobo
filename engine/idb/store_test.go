package idb

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

func num(n int) Key { return Key{Kind: Number, Text: strconv.Itoa(n)} }

// checkStore compares what the store keeps up to date with a fresh count.
func checkStore(t *testing.T, s *Store) {
	t.Helper()
	fresh := &Store{Schema: s.Schema, Records: s.Records}
	if s.size() != fresh.size() {
		t.Fatalf("size %d, want %d", s.size(), fresh.size())
	}
	for key, rows := range s.order {
		want := fresh.rows(key[1:], key[0] == 'i')
		if !slices.EqualFunc(rows, want, func(a, b Row) bool { return compareRows(a, b) == 0 }) {
			t.Fatalf("index %q: %v, want %v", key, rows, want)
		}
	}
}

// The rows that a cursor should give, found the slow way.
func walk(s *Store, r Request) []Row {
	var rows []Row
	for _, v := range s.Records {
		for _, k := range v.Indexes[r.Index] {
			if r.Range.Contains(k) {
				rows = append(rows, Row{Key: k, Primary: v.Key})
			}
		}
	}
	slices.SortFunc(rows, compareRows)
	if r.Direction == "nextunique" || r.Direction == "prevunique" {
		rows = slices.CompactFunc(rows, func(a, b Row) bool { return Compare(a.Key, b.Key) == 0 })
	}
	if r.Direction == "prev" || r.Direction == "prevunique" {
		slices.Reverse(rows)
	}
	return rows
}

func TestRandomOperations(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	m := New()
	open := m.Do(1, Request{Op: "open", Name: "d", Version: 1})
	req := Request{Connection: open.Connection, Transaction: open.Transaction, Store: "s"}
	do := func(r Request) Result {
		t.Helper()
		res := m.Do(1, r)
		if res.Error != "" {
			t.Fatal(r.Op, res.Error)
		}
		return res
	}
	r := req
	r.Op = "createStore"
	do(r)
	r.Op, r.Index, r.Definition = "createIndex", "i", Index{MultiEntry: true}
	do(r)
	r.Op = "commit"
	do(r)
	for range 60 {
		req.Op, req.Mode, req.Scope = "begin", "readwrite", []string{"s"}
		req.Transaction = do(req).Transaction
		before := m.databases["d"].Stores["s"]
		records := len(before.Records)
		for range 60 {
			r := req
			key := num(rnd.IntN(80))
			low, high := num(rnd.IntN(40)), num(40+rnd.IntN(40))
			span := Range{Lower: &low, Upper: &high, LowerOpen: rnd.IntN(2) == 0, UpperOpen: rnd.IntN(2) == 0}
			switch n := rnd.IntN(20); {
			case n < 12:
				r.Op, r.Key = "put", &key
				var keys []Key
				count := rnd.IntN(5)
				if rnd.IntN(10) == 0 {
					count = 50
				}
				for range count {
					keys = append(keys, num(rnd.IntN(80)))
				}
				r.Record = Record{Value: make([]byte, rnd.IntN(50)), Indexes: map[string][]Key{"i": keys}}
				do(r)
			case n < 14:
				r.Op, r.Range = "delete", Range{Lower: &key, Upper: &key}
				do(r)
			case n == 14 && rnd.IntN(4) == 0:
				r.Op, r.Range = "delete", span
				do(r)
			case n == 15 && rnd.IntN(8) == 0:
				r.Op = "clear"
				do(r)
			default:
				r.Op, r.Index, r.HasIndex, r.Range = "cursor", "i", true, span
				r.Direction = []string{"next", "prev", "nextunique", "prevunique"}[rnd.IntN(4)]
				s := m.transactions[r.Transaction].db.Stores["s"]
				want := walk(s, r)
				step := 1
				for at := 0; ; at += step {
					res := do(r)
					if at >= len(want) {
						if len(res.Rows) != 0 {
							t.Fatalf("%s: %v after the end", r.Direction, res.Rows)
						}
						break
					}
					if len(res.Rows) != 1 || compareRows(res.Rows[0], want[at]) != 0 {
						t.Fatalf("%s at %d: %v, want %v", r.Direction, at, res.Rows, want[at])
					}
					step = 1 + rnd.IntN(3)
					r.Op, r.Cursor, r.Count = "continue", res.Cursor, step
				}
			}
			checkStore(t, m.transactions[req.Transaction].db.Stores["s"])
		}
		if m.databases["d"].Stores["s"] != before || len(before.Records) != records {
			t.Fatal("a transaction changed the stored data before its commit")
		}
		checkStore(t, before)
		req.Op = []string{"commit", "commit", "abort"}[rnd.IntN(3)]
		do(req)
	}
}

// The time for a record must not grow with the number of records.
func TestManyRecords(t *testing.T) {
	run := func(n int) time.Duration {
		m := New()
		open := m.Do(1, Request{Op: "open", Name: "d", Version: 1})
		r := Request{Connection: open.Connection, Transaction: open.Transaction, Store: "s", Index: "i", Definition: Index{Unique: true}}
		for _, r.Op = range []string{"createStore", "createIndex"} {
			if res := m.Do(1, r); res.Error != "" {
				t.Fatal(res.Error)
			}
		}
		start := time.Now()
		r.Op, r.Index = "put", ""
		for i := range n {
			key := num(i)
			r.Key, r.Record = &key, Record{Value: []byte("x"), Indexes: map[string][]Key{"i": {{Kind: String, Text: fmt.Sprintf("%08x", i*7919%n)}}}}
			if res := m.Do(1, r); res.Error != "" {
				t.Fatal(i, res.Error)
			}
		}
		r = Request{Op: "cursor", Connection: r.Connection, Transaction: r.Transaction, Store: "s", Direction: "next"}
		for i := range n {
			res := m.Do(1, r)
			if len(res.Rows) != 1 {
				t.Fatal(i, res)
			}
			r.Op, r.Cursor = "continue", res.Cursor
		}
		return time.Since(start)
	}
	// Other programs can slow down one try, but not each of them.
	var small, large time.Duration
	for range 4 {
		small = min(run(1000), run(1000), run(1000))
		large = min(run(10000), run(10000))
		t.Log(small, large)
		if large <= 60*small {
			return
		}
	}
	t.Fatalf("1,000 records took %s and 10,000 took %s", small, large)
}
