package ui

import (
	"fmt"
	"testing"
)

// BenchmarkPaletteKeyWith10KHistoryEntries measures a query change in the
// full palette after a 10,000-entry history snapshot has been loaded.
func BenchmarkPaletteKeyWith10KHistoryEntries(b *testing.B) {
	m := New(Config{Private: true})
	m.palette = &commandPalette{mode: modeReading, full: true, pages: make([]openCandidate, 10_000)}
	for i := range m.palette.pages {
		m.palette.pages[i] = openCandidate{URL: fmt.Sprintf("https://example.test/%05d", i), Title: fmt.Sprintf("Research note %05d", i), source: "hist"}
	}
	// Opening the palette indexes its source labels before the first key.
	m.currentPaletteRows()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			m.input.SetValue("re")
		} else {
			m.input.SetValue("rea")
		}
		m.currentPaletteRows()
	}
}
