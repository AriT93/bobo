package history

import (
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

func article() string {
	var sb strings.Builder
	sb.WriteString("<html><head><title>Long read</title></head><body><article><h1>Long read</h1>")
	words := strings.Fields("alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu")
	for p := range 12 {
		sb.WriteString("<p>")
		for i := range 60 {
			sb.WriteString(words[(p*7+i)%len(words)])
			if i%9 == 0 {
				sb.WriteString("-" + string(rune('a'+p)))
			}
			sb.WriteString(" ")
		}
		sb.WriteString("</p>")
	}
	sb.WriteString("</article></body></html>")
	return sb.String()
}

func TestResumeAcrossWidths(t *testing.T) {
	parsed, err := reader.Parse(article(), "https://a.test/long", "Long read")
	if err != nil {
		t.Fatal(err)
	}
	wide := parsed.Render(reader.Page, 80, false).Plain
	narrow := parsed.Render(reader.Page, 60, false).Plain
	if len(narrow) <= len(wide) {
		t.Fatalf("narrow render not longer: %d vs %d", len(narrow), len(wide))
	}
	for _, top := range []int{len(wide) / 3, len(wide) / 2, len(wide) - 3} {
		line, anchor := Anchor(wide, top)
		if anchor == "" || len([]rune(anchor)) > AnchorLen {
			t.Fatalf("anchor %q at %d", anchor, top)
		}
		got := Locate(narrow, line, anchor)
		// The anchor text starts on the line Locate returns.
		rest := norm(strings.Join(narrow[got:], " "))
		if !strings.Contains(norm(narrow[got]), strings.Fields(anchor)[0]) || !strings.Contains(rest[:min(len(rest), len(norm(narrow[got]))+len(anchor)+1)], anchor) {
			t.Errorf("top %d: anchor %q not at narrow line %d %q", top, anchor, got, narrow[got])
		}
		// Same width round trip is exact.
		if back := Locate(wide, line, anchor); back != line {
			t.Errorf("top %d: same-width Locate = %d, want %d", top, back, line)
		}
	}
}

func TestAnchorSkipsBlankLines(t *testing.T) {
	plain := []string{"one", "", "  two   three  ", "four"}
	line, a := Anchor(plain, 1)
	if line != 2 || a != "two three" {
		t.Fatalf("Anchor = %d %q", line, a)
	}
	long := []string{strings.Repeat("x", 100)}
	if _, a := Anchor(long, 0); len(a) != AnchorLen {
		t.Fatalf("anchor length %d", len(a))
	}
}

func TestLocateFallbacks(t *testing.T) {
	plain := []string{"a", "b", "c"}
	if got := Locate(plain, 10, "missing"); got != 2 {
		t.Errorf("missing anchor: %d, want clamped 2", got)
	}
	if got := Locate(plain, 1, ""); got != 1 {
		t.Errorf("no anchor: %d", got)
	}
	if got := Locate(nil, 5, "x"); got != 0 {
		t.Errorf("empty doc: %d", got)
	}
	// Several occurrences: the one nearest the saved line wins.
	rep := []string{"same text", "other", "same text", "other", "same text"}
	if got := Locate(rep, 3, "same text"); got != 2 {
		t.Errorf("nearest occurrence: %d, want 2", got)
	}
}

func TestLocateHardWrappedAnchor(t *testing.T) {
	wide := []string{"heading", "", "前文日本語表示幅を変更して読み続ける", "段落"}
	narrow := []string{"heading", "", "前文日", "本語表", "示幅を", "変更し", "て読み", "続ける", "段落"}
	line, anchor := Anchor(wide, 2)
	if got := Locate(narrow, line, anchor); got != 2 {
		t.Fatalf("wide anchor found at %d, want 2", got)
	}
	line, anchor = Anchor(narrow, 5)
	if got := Locate(wide, line, anchor); got != 2 {
		t.Fatalf("narrow anchor found at %d, want 2", got)
	}
}

func TestLocateOffsetPicksNearestCopy(t *testing.T) {
	old := []string{"a repeated sentence here", "one", "a repeated sentence here", "two"}
	off := TextOffset(old, 2)
	anchor := TextAt(old, off)
	narrow := []string{"a repeated", "sentence here", "one a", "repeated", "sentence here", "two"}
	if line, at := LocateOffset(narrow, off, anchor); line != 2 || at != off {
		t.Errorf("LocateOffset = %d, %d; want 2, %d", line, at, off)
	}
	if !InLine(narrow, 2, off) || InLine(narrow, 3, off) {
		t.Errorf("InLine disagrees with LocateOffset")
	}
	if line, _ := LocateOffset(narrow, off, "missing"); line != -1 {
		t.Errorf("missing anchor: line %d, want -1", line)
	}
}
