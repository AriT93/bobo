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
