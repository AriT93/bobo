package idb

import "testing"

func TestKeys(t *testing.T) {
	keys := []Key{{Kind: Number, Text: "-Infinity"}, {Kind: Number, Text: "-0"}, {Kind: Number, Text: "Infinity"}, {Kind: Date, Text: "0"}, {Kind: String, Text: "d800"}, {Kind: String, Text: "e000"}, {Kind: Binary, Text: "01"}, {Kind: Array}, {Kind: Array, Items: []Key{{Kind: Number, Text: "1"}}}}
	for i := range keys {
		if !keys[i].Valid() || i > 0 && Compare(keys[i-1], keys[i]) >= 0 {
			t.Fatal(i)
		}
	}
	k := Key{Kind: Number, Text: "NaN"}
	if k.Valid() {
		t.Fatal("NaN")
	}
	for range 100 {
		k = Key{Kind: Array, Items: []Key{k}}
	}
	if k.Valid() {
		t.Fatal("deep key")
	}
}

func TestTransactions(t *testing.T) {
	m := New()
	open := m.Do(1, Request{Op: "open", Name: "test", Version: 1})
	if !open.Upgrade {
		t.Fatal(open)
	}
	req := Request{Connection: open.Connection, Transaction: open.Transaction, Store: "s"}
	run := func(op string) Result { req.Op = op; return m.Do(1, req) }
	req.Schema.AutoIncrement = true
	if r := run("createStore"); r.Error != "" {
		t.Fatal(r)
	}
	req.Index = "x"
	req.Definition = Index{Unique: true, MultiEntry: true}
	if r := run("createIndex"); r.Error != "" {
		t.Fatal(r)
	}
	req.Record = Record{Value: []byte("one"), Indexes: map[string][]Key{"x": {{Kind: Number, Text: "2"}, {Kind: Number, Text: "2"}}}}
	if r := run("add"); r.Key == nil || r.Key.Text != "1" {
		t.Fatal(r)
	}
	if r := run("add"); r.Error != "ConstraintError" {
		t.Fatal(r)
	}
	if r := run("commit"); r.Error != "" {
		t.Fatal(r)
	}
	if r := m.Do(2, req); r.Error != "InvalidStateError" {
		t.Fatal(r)
	}
	if r := m.Do(2, Request{Op: "open", Name: "test", Version: 2}); !r.Blocked {
		t.Fatal(r)
	}
	req.Scope = []string{"s"}
	req.Mode = "readwrite"
	req.Transaction = run("begin").Transaction
	if r := run("begin"); !r.Blocked {
		t.Fatal(r)
	}
	req.Direction = "next"
	r := run("cursor")
	if r.Cursor == 0 || len(r.Rows) != 1 {
		t.Fatal(r)
	}
	req.Cursor = r.Cursor
	if r = run("continue"); r.Cursor != 0 {
		t.Fatal(r)
	}
	run("clear")
	run("abort")
	req.Transaction = run("begin").Transaction
	if r := run("count"); r.Count != 1 {
		t.Fatal(r)
	}
	m.Close(1)
	if r := m.Do(2, Request{Op: "open", Name: "test", Version: 2}); !r.Upgrade {
		t.Fatal(r)
	}
}
