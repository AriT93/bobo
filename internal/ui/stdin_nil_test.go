package ui

import (
	"os"
	"testing"
)

// A nil *os.File in Config.StdinReader is a non-nil interface. It must not
// start a stdin read: that read fails with "invalid argument" and the start
// page shows "stdin: invalid argument".
func TestTypedNilStdinReaderIsIgnored(t *testing.T) {
	var f *os.File
	m := New(Config{StdinReader: f})
	if m.stdinPending || m.stdinReader != nil || m.loading {
		t.Fatalf("typed nil stdin started a read: pending=%v loading=%v", m.stdinPending, m.loading)
	}
}
