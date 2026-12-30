package dom

import (
	"testing"
	"time"
)

type scopedTestRegistry struct{}

func (scopedTestRegistry) IsScopedRegistry() bool { return true }

func TestRegistryInsertion100K(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		doc := NewDocument()
		if scoped {
			doc.SetCustomRegistry(scopedTestRegistry{})
		}
		start := time.Now()
		n, err := doc.CreateElement("div")
		if err != nil {
			t.Fatal(err)
		}
		for range 100_000 {
			parent, err := doc.CreateElement("div")
			if err != nil {
				t.Fatal(err)
			}
			if err := parent.AppendChild(n); err != nil {
				t.Fatal(err)
			}
			n = parent
		}
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("100,000 nested insertions (scoped=%t) took %s", scoped, elapsed)
		}
	}
}

func TestRegistryInsertion3KAllNull(t *testing.T) {
	doc := NewDocument()
	doc.SetCustomRegistry(scopedTestRegistry{})
	parent, err := doc.CreateElement("div")
	if err != nil {
		t.Fatal(err)
	}
	n, err := doc.CreateElement("div")
	if err != nil {
		t.Fatal(err)
	}
	n.SetCustomRegistry(NullRegistry)
	start := time.Now()
	for range 3000 {
		next, err := doc.CreateElement("div")
		if err != nil {
			t.Fatal(err)
		}
		next.SetCustomRegistry(NullRegistry)
		if err := next.AppendChild(n); err != nil {
			t.Fatal(err)
		}
		n = next
	}
	if err := parent.AppendChild(n); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("3,000 bottom-up null-registry insertions took %s", elapsed)
	}
}
