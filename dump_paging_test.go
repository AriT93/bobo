package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestPagingTrailerOwnLine splits a long line and checks that each trailer
// is on its own line, and that removing it with the line break before it
// gives back the body.
func TestPagingTrailerOwnLine(t *testing.T) {
	body := strings.Repeat("alpha bravo charlie ", 20) + "\nshort line\n" + strings.Repeat("x", 70) + "\nend\n"
	var assembled strings.Builder
	offset := 0
	for range 50 {
		var out strings.Builder
		if err := (dumpPaging{limit: 50, offset: offset}).write(&out, body); err != nil {
			t.Fatal(err)
		}
		s := out.String()
		start := strings.LastIndex(s, "[truncated: ")
		if start < 0 {
			assembled.WriteString(s)
			break
		}
		if !strings.HasSuffix(s, "]\n") || start == 0 || s[start-1] != '\n' {
			t.Fatalf("offset %d: trailer not on its own line: %q", offset, s)
		}
		assembled.WriteString(s[:start-1])
		var size, total, next int
		if _, err := fmt.Sscanf(s[start:], "[truncated: %d of %d chars; next -offset %d]", &size, &total, &next); err != nil || next <= offset {
			t.Fatalf("offset %d: bad trailer %q", offset, s[start:])
		}
		offset = next
	}
	if assembled.String() != body {
		t.Fatalf("reassembled %q\nwant %q", assembled.String(), body)
	}
}
