//go:build unix

package kitty

import (
	"os"

	"golang.org/x/sys/unix"
)

// CellSize returns the terminal cell size in pixels, or 0, 0 when the
// terminal does not report its pixel size.
func CellSize() (w, h int) {
	for _, f := range []*os.File{os.Stdout, os.Stdin, os.Stderr} {
		ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
		if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 || ws.Ypixel == 0 {
			continue
		}
		return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
	}
	return 0, 0
}
