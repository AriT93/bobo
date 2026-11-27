//go:build !unix

package kitty

// CellSize is unknown on this platform.
func CellSize() (w, h int) { return 0, 0 }
