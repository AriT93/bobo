package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltEntryPoint(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bobo")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bobo: %v\n%s", err, out)
	}

	cmd := exec.Command(bin, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bobo -version: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "bobo dev" {
		t.Fatalf("bobo -version output = %q, want %q", got, "bobo dev")
	}
}
