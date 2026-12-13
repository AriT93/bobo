//go:build unix

package safefile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A second link that goes away within linkWait, like the temp name
// export.EnsureInbox removes after publishing the inbox, does not fail
// the append (#183).
func TestAppendWaitsOutTransientHardlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, "temp")
	if err := os.Link(target, temp); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(linkWait / 5)
		_ = os.Remove(temp)
	}()
	if err := Append(target, []byte(" ok")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	if string(b) != "safe ok" {
		t.Fatalf("target = %q", b)
	}
}

func TestAppendRejectsPersistentHardlinkAfterWait(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(dir, "hardlink")); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := Append(target, []byte(" bad")); err == nil {
		t.Fatal("Append accepted multiply linked file")
	}
	if waited := time.Since(start); waited < linkWait || waited > 10*linkWait {
		t.Fatalf("waited %v, want about %v", waited, linkWait)
	}
}
