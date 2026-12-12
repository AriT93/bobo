// Package safefile provides private, link-safe state file operations.
package safefile

import (
	"io"
	"os"
	"path/filepath"
)

// Replace writes a complete private sibling file and atomically publishes it.
func Replace(path string, write func(io.Writer) error) error {
	path, err := resolveReplace(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".bobo-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		return err
	}
	if err := write(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Append opens a private, regular file in append mode after platform-specific
// checks. New files are created exclusively so an intervening link loses.
func Append(path string, data []byte) error { return appendFile(path, data) }
