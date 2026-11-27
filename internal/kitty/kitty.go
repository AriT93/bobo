// Package kitty implements the parts of the Kitty graphics protocol that
// bobo needs: a capability query, image transmission with a virtual
// placement, and Unicode placeholder cells.
//
// Placeholders are ordinary text cells (U+10EEEE plus row/column
// diacritics, with the image id in the foreground color), so they pass
// through Bubble Tea's cell renderer like any other text. Terminals that
// support them: kitty 0.28+, Ghostty.
// See https://sw.kovidgoyal.net/kitty/graphics-protocol/#unicode-placeholders
package kitty

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// Placeholder is the Unicode placeholder code point.
const Placeholder = '\U0010EEEE'

// QueryID is the image id used for the capability query.
const QueryID = 31

// MaxIDs is the number of image ids usable with 256-color encoding. Ids
// are carried in a 256-color foreground (38;5;N), which survives Bubble
// Tea's color downsampling on any 256-color or truecolor profile.
const MaxIDs = 255

// MaxCells bounds a placement's columns and rows (one diacritic each).
var MaxCells = len(diacritics)

// Query returns a capability query: a 1x1 RGB image the terminal must
// validate but not store. A supporting terminal answers with an APC reply
// for QueryID; the caller should send a DA1 request right after it so a
// terminal without graphics still produces a reply to stop waiting on.
func Query() string {
	return fmt.Sprintf("\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", QueryID)
}

// Transmit returns the escape sequences that upload png as image id and
// create a virtual placement of cols x rows cells for Unicode placeholders.
// q=2 suppresses all terminal replies.
func Transmit(id uint32, png []byte, cols, rows int) string {
	data := base64.StdEncoding.EncodeToString(png)
	const chunk = 4096
	var sb strings.Builder
	for first := true; first || len(data) > 0; first = false {
		n := min(chunk, len(data))
		part := data[:n]
		data = data[n:]
		more := 0
		if len(data) > 0 {
			more = 1
		}
		if first {
			fmt.Fprintf(&sb, "\x1b_Ga=t,t=d,f=100,i=%d,q=2,m=%d;%s\x1b\\", id, more, part)
		} else {
			fmt.Fprintf(&sb, "\x1b_Gm=%d;%s\x1b\\", more, part)
		}
	}
	sb.WriteString(Place(id, cols, rows))
	return sb.String()
}

// Place (re)creates the virtual placement of image id as cols x rows cells.
// Use it when only the size changes, e.g. after a terminal resize.
func Place(id uint32, cols, rows int) string {
	return fmt.Sprintf("\x1b_Ga=p,U=1,i=%d,p=1,c=%d,r=%d,C=1,q=2\x1b\\", id, cols, rows)
}

// Delete frees image id and its data in the terminal.
func Delete(id uint32) string {
	return fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
}

// Lines returns rows lines of cols placeholder cells for image id. Every
// cell carries explicit row and column diacritics, so no cell depends on
// its neighbor; this keeps the image intact when a renderer repeats or
// rewrites individual cells.
func Lines(id uint32, cols, rows int) []string {
	cols, rows = min(cols, MaxCells), min(rows, MaxCells)
	open := fmt.Sprintf("\x1b[38;5;%dm", id)
	const reset = "\x1b[39m"
	lines := make([]string, rows)
	var sb strings.Builder
	for r := range rows {
		sb.Reset()
		sb.WriteString(open)
		for c := range cols {
			sb.WriteRune(Placeholder)
			sb.WriteRune(diacritics[r])
			sb.WriteRune(diacritics[c])
		}
		sb.WriteString(reset)
		lines[r] = sb.String()
	}
	return lines
}

// CellsFor sizes an image of w x h pixels in cells of cellW x cellH pixels,
// at most maxCols wide and maxRows tall, keeping the aspect ratio and never
// enlarging the image.
func CellsFor(w, h, cellW, cellH, maxCols, maxRows int) (cols, rows int) {
	if w <= 0 || h <= 0 || cellW <= 0 || cellH <= 0 {
		return 0, 0
	}
	maxCols, maxRows = min(maxCols, MaxCells), min(maxRows, MaxCells)
	cols = min((w+cellW-1)/cellW, maxCols)
	rows = (h*cols*cellW/w + cellH - 1) / cellH
	if rows > maxRows {
		rows = maxRows
		cols = max(w*rows*cellH/(h*cellW), 1)
	}
	return max(cols, 1), max(rows, 1)
}
