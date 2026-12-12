package cli

import (
	"sync"
)

// limitedLogWriter caps diagnostics from Chromium and language servers so a
// noisy child process cannot grow the log without bound.
type limitedLogWriter struct {
	mu        sync.Mutex
	w         interface{ Write([]byte) (int, error) }
	remaining int
}

func (w *limitedLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	original := len(p)
	if w.remaining <= 0 {
		return original, nil
	}
	if len(p) > w.remaining {
		p = p[:w.remaining]
	}
	n, err := w.w.Write(p)
	w.remaining -= n
	if err != nil {
		return n, err
	}
	return original, nil
}
