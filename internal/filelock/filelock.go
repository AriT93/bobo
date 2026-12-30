// Package filelock provides bounded cross-process locks for state files.
package filelock

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Lock acquires an exclusive lock stored beside path. The lock file is never
// replaced, so it remains a stable rendezvous point when path is renamed.
func Lock(path string, timeout time.Duration) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return f, nil
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, fmt.Errorf("timed out waiting for state file lock: %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
