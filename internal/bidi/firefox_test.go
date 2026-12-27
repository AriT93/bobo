package bidi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnap(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		script string
		snap   bool
	}{
		{"#!/bin/sh\nexec /snap/bin/firefox \"$@\"\n", true},
		{"#!/bin/sh\nexec /usr/lib/firefox/firefox \"$@\"\n", false},
		{"binary /snap/bin/firefox", false},
	} {
		path := filepath.Join(home, "firefox")
		if err := os.WriteFile(path, []byte(test.script), 0700); err != nil {
			t.Fatal(err)
		}
		if isSnap(path) != test.snap {
			t.Error(test.script)
		}
	}
	if !isSnap("/snap/bin/firefox") {
		t.Fatal("snap path")
	}
	dir, remove, err := profileDir("", home, true)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(dir) != filepath.Join(home, "snap", "firefox", "common", "bobo") {
		t.Fatal(dir)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("temporary profile remains")
	}
	for _, name := range []string{".config/firefox", ".local/firefox", "../outside", "snap/other/common"} {
		if _, _, err := profileDir(filepath.Join(home, name), home, true); err == nil || !strings.Contains(err.Error(), "snap") {
			t.Error(name, err)
		}
	}
	path := filepath.Join(home, "profiles", "custom")
	dir, remove, err = profileDir(path, home, true)
	if err != nil || dir != path {
		t.Fatal(dir, err)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}
