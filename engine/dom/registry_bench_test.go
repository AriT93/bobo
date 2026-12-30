package dom

import (
	"testing"

	"golang.org/x/net/html/atom"
)

func BenchmarkRegistryInsertionBottomUp(b *testing.B) {
	_ = atom.Div
	doc := NewDocument()
	for b.Loop() {
		n, _ := doc.CreateElement("div")
		for range 3000 {
			parent, _ := doc.CreateElement("div")
			if err := parent.AppendChild(n); err != nil {
				b.Fatal(err)
			}
			n = parent
		}
	}
}

func BenchmarkRegistryInsertionFlat(b *testing.B) {
	doc := NewDocument()
	for b.Loop() {
		parent, _ := doc.CreateElement("div")
		for range 3000 {
			child, _ := doc.CreateElement("p")
			if err := parent.AppendChild(child); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkRegistryInsertionBottomUpAllNull(b *testing.B) {
	for b.Loop() {
		doc := NewDocument()
		doc.SetCustomRegistry(scopedTestRegistry{})
		parent, _ := doc.CreateElement("div")
		n, _ := doc.CreateElement("div")
		n.SetCustomRegistry(NullRegistry)
		for range 3000 {
			next, _ := doc.CreateElement("div")
			next.SetCustomRegistry(NullRegistry)
			if err := next.AppendChild(n); err != nil {
				b.Fatal(err)
			}
			n = next
		}
		if err := parent.AppendChild(n); err != nil {
			b.Fatal(err)
		}
	}
}
