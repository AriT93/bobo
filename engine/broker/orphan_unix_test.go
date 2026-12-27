//go:build unix

package broker

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// alive does not count zombies, since the first process of a container may
// never collect them.
func alive(pid int) bool {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)) // on Linux
	return unix.Kill(pid, 0) == nil && !strings.Contains(string(b), ") Z")
}

func waitGone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		for start := time.Now(); alive(pid); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 30*time.Second {
				t.Errorf("process %d is an orphan", pid)
				unix.Kill(pid, unix.SIGKILL)
				break
			}
		}
	}
}

// TestOrphans kills a broker with pages that are idle, in a loop, and in a
// built-in function that nothing can interrupt.
func TestOrphans(t *testing.T) {
	cmd, pids := startVictim(t, "content")
	for _, pid := range pids {
		if !alive(pid) {
			t.Fatal("a page has gone already")
		}
	}
	cmd.Process.Kill()
	cmd.Wait()
	waitGone(t, pids)
}

// TestHostileOrphans does it with processes that ignore the closed pipe. On
// macOS only bobo ends those, see internal/engineproc.
func TestHostileOrphans(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has a signal for the death of the parent")
	}
	if err := sandboxed(); err != nil {
		t.Skip("no sandbox: ", err)
	}
	cmd, pids := startVictim(t, "h-stubborn")
	cmd.Process.Kill()
	cmd.Wait()
	waitGone(t, pids)
}
