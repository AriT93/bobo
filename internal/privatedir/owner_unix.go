//go:build unix

package privatedir

import (
	"fmt"
	"os"
	"syscall"
)

func checkOwner(fi os.FileInfo, label string) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("%s: not owned by the current user", label)
	}
	return nil
}
