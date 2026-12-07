package cli

import (
	"os"
)

// stdinDocumentFile accepts redirected files and FIFOs but excludes sockets
// and character devices such as /dev/null.
func stdinDocumentFile(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode().IsRegular() || st.Mode()&os.ModeNamedPipe != 0
}
