package browser

import (
	"os"
	"path/filepath"
	"testing"
)

// A failed start must give nil interfaces. A nil *Browser inside a Session
// passes a nil check and then panics.
func TestBackendErrorsGiveNilInterfaces(t *testing.T) {
	b := Backend()
	opts := Options{ExecPath: filepath.Join(t.TempDir(), "missing"), NoSandbox: os.Getuid() == 0}
	if s, err := b.Open(opts); err == nil || s != nil {
		t.Errorf("Open = %v, %v", s, err)
	}
	if e, err := b.Start(opts); err == nil || e != nil {
		t.Errorf("Start = %v, %v", e, err)
	}
	if s, err := (*Browser)(nil).NewTab(2); err == nil || s != nil {
		t.Errorf("NewTab = %v, %v", s, err)
	}
}
