package ui

import (
	"fmt"
	"testing"
)

// BenchmarkPaletteKeyWith10KHistoryEntries measures common query transitions
// after a 10,000-entry history snapshot has been loaded.
func BenchmarkPaletteKeyWith10KHistoryEntries(b *testing.B) {
	newModel := func() Model {
		m := New(Config{Private: true})
		m.palette = &commandPalette{mode: modeReading, full: true, pages: make([]openCandidate, 10_000)}
		for i := range m.palette.pages {
			m.palette.pages[i] = openCandidate{URL: fmt.Sprintf("https://example.test/%05d", i), Title: fmt.Sprintf("Research note %05d", i), source: "hist"}
		}
		m.allPaletteRows("") // label preparation is done when the palette opens.
		return m
	}
	for _, scenario := range []struct{ name, previous, query string }{
		{"first-letter", "", "r"},
		{"second-letter", "r", "re"},
		{"backspace", "re", "r"},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			m := newModel()
			if scenario.previous != "" {
				m.allPaletteRows(scenario.previous)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.allPaletteRows(scenario.query)
				b.StopTimer()
				if scenario.previous != "" {
					m.allPaletteRows(scenario.previous)
				}
				b.StartTimer()
			}
		})
	}
}
