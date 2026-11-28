package kitty

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestLinesWidthAndDiacritics(t *testing.T) {
	lines := Lines(7, 5, 3)
	if len(lines) != 3 {
		t.Fatalf("rows: %d", len(lines))
	}
	for r, l := range lines {
		// Each placeholder cell must count as exactly one column, or
		// Bubble Tea's layout and diffing would shift the image.
		if w := lipgloss.Width(l); w != 5 {
			t.Errorf("row %d width %d, want 5", r, w)
		}
		if w := ansi.StringWidth(l); w != 5 {
			t.Errorf("row %d ansi width %d, want 5", r, w)
		}
		if !strings.HasPrefix(l, "\x1b[38;5;7m") || !strings.HasSuffix(l, "\x1b[39m") {
			t.Errorf("row %d color wrapper: %q", r, l)
		}
		cells := []rune(ansi.Strip(l))
		if len(cells) != 15 {
			t.Fatalf("row %d: %d runes", r, len(cells))
		}
		for c := 0; c < 5; c++ {
			if cells[3*c] != Placeholder || cells[3*c+1] != diacritics[r] || cells[3*c+2] != diacritics[c] {
				t.Errorf("cell %d,%d encoded wrong", r, c)
			}
		}
	}
}

func TestTransmitChunks(t *testing.T) {
	png := make([]byte, 10000) // > one 4096-byte base64 chunk
	s := Transmit(3, png, 10, 4)
	if !strings.HasPrefix(s, "\x1b_Ga=t,t=d,f=100,i=3,q=2,m=1;") {
		t.Errorf("first chunk header: %.40q", s)
	}
	if n := strings.Count(s, "\x1b_G"); n != 5 { // 4 data chunks + placement
		t.Errorf("escape count %d", n)
	}
	if !strings.Contains(s, "\x1b_Gm=0;") {
		t.Error("missing final chunk")
	}
	if !strings.HasSuffix(s, Place(3, 10, 4)) || !strings.Contains(Place(3, 10, 4), "U=1") {
		t.Error("missing virtual placement")
	}
}

func TestCellsFor(t *testing.T) {
	cases := []struct{ w, h, maxC, maxR, wc, wr int }{
		{800, 400, 80, 40, 80, 20}, // 800px = 100 cells, clamped to 80; 2:1 aspect at 8x16 cells
		{80, 80, 80, 40, 10, 5},    // small image stays natural size
		{400, 4000, 80, 40, 8, 40}, // tall image is limited by rows (640px tall -> 64px wide)
		{0, 10, 80, 40, 0, 0},      // invalid
	}
	for _, c := range cases {
		gc, gr := CellsFor(c.w, c.h, 8, 16, c.maxC, c.maxR)
		if gc != c.wc || gr != c.wr {
			t.Errorf("CellsFor(%d,%d) = %d,%d want %d,%d", c.w, c.h, gc, gr, c.wc, c.wr)
		}
	}
}

func TestExcluded(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if ex, _ := Excluded(env(map[string]string{"TMUX": "/tmp/t"})); !ex {
		t.Error("tmux should be excluded")
	}
	if ex, _ := Excluded(env(map[string]string{"TERM_PROGRAM": "ghostty"})); ex {
		t.Error("ghostty should not be excluded")
	}
	for _, term := range []string{"linux", "linux-16color"} {
		if ex, _ := Excluded(env(map[string]string{"TERM": term})); !ex {
			t.Errorf("TERM=%s should be excluded", term)
		}
	}
	if ex, _ := Excluded(env(map[string]string{"TERM": "xterm-256color"})); ex {
		t.Error("xterm-256color should not be excluded")
	}
}
