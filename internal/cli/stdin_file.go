package cli

import (
	"os"
)

var stdinStat = func(f *os.File) (os.FileInfo, error) { return f.Stat() }

// stdinDocumentFile accepts redirected files and FIFOs but excludes sockets
// and character devices such as /dev/null.
func stdinDocumentFile(f *os.File) bool {
	st, err := stdinStat(f)
	if err != nil {
		return false
	}
	return st.Mode().IsRegular() || st.Mode()&os.ModeNamedPipe != 0
}
