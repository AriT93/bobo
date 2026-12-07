//go:build windows

package cli

import (
	"io"
	"os"
)

func readReadyStdin(f *os.File, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(f, limit))
}
