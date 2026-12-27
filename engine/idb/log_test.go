package idb

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTornCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	m, err := OpenFile(path, "https://a.test")
	if err != nil {
		t.Fatal(err)
	}
	r := m.Do(1, Request{Op: "open", Name: "db", Version: 1})
	req := Request{Op: "createStore", Connection: r.Connection, Transaction: r.Transaction, Store: "s"}
	if got := m.Do(1, req); got.Error != "" {
		t.Fatal(got)
	}
	req.Op = "commit"
	if got := m.Do(1, req); got.Error != "" {
		t.Fatal(got)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	req.Op = "begin"
	req.Scope = []string{"s"}
	req.Mode = "readwrite"
	req.Transaction = m.Do(1, req).Transaction
	req.Op = "put"
	req.Key = &Key{Kind: Number, Text: "1"}
	req.Record.Value = []byte("data")
	if got := m.Do(1, req); got.Error != "" {
		t.Fatal(got)
	}
	req.Op = "commit"
	if got := m.Do(1, req); got.Error != "" {
		t.Fatal(got)
	}
	if err := os.Truncate(path, info.Size()+10); err != nil {
		t.Fatal(err)
	}
	m, err = OpenFile(path, "https://a.test")
	if err != nil || len(m.databases["db"].Stores["s"].Records) != 0 {
		t.Fatal(err)
	}
	// The file of another origin counts as damaged. It is set aside.
	m, err = OpenFile(path, "https://b.test")
	if err != nil || len(m.databases) != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Fatal(err)
	}
	if r := m.Do(1, Request{Op: "open", Name: "db", Version: 1}); !r.Upgrade {
		t.Fatal(r)
	}
}
