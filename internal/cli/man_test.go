package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/man"
)

func TestManCommandPrintsEmbeddedPage(t *testing.T) {
	out, _, err := runCapture(t, "-man")
	if err != nil || out != string(man.Page) {
		t.Fatalf("-man: err=%v, bytes equal=%v", err, out == string(man.Page))
	}
}

func TestInstallManPage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	out, _, err := runCapture(t, "-install-man")
	path := filepath.Join(home, "man", "man1", "bobo.1")
	if err != nil || out != path+"\n" {
		t.Fatalf("install output %q, err %v", out, err)
	}
	check := func() {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil || string(b) != string(man.Page) {
			t.Fatalf("installed content mismatch: %v", e)
		}
		st, e := os.Stat(path)
		if e != nil || st.Mode().Perm() != 0o644 {
			t.Fatalf("mode %v, %v", st, e)
		}
	}
	check()
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installManPage(filepath.Join(home, "custom"), os.Getenv); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "custom", "man1", "bobo.1"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installManPage(filepath.Join(home, "custom"), os.Getenv); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(home, "custom", "man1", "bobo.1"))
	if err != nil || string(b) != string(man.Page) {
		t.Fatalf("override install mismatch: %v", err)
	}
	st, _ := os.Stat(filepath.Join(home, "custom", "man1", "bobo.1"))
	if st.Mode().Perm() != 0o644 {
		t.Fatalf("override mode %o", st.Mode().Perm())
	}
}

func TestInfoCommandPrintsPlainManual(t *testing.T) {
	out, _, err := runCapture(t, "-info")
	if err != nil || out != string(man.PlainInfo) {
		t.Fatalf("-info: err=%v, output matches=%v", err, out == string(man.PlainInfo))
	}
}

func TestInstallInfoPageAndDirUpdate(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + log + "\"\n"
	tool := filepath.Join(bin, "install-info")
	if err := os.WriteFile(tool, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("INFOPATH", dir)
	path, err := installInfoPage(dir, func(k string) string {
		if k == "INFOPATH" {
			return dir
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != string(man.Info) {
		t.Fatalf("installed manual mismatch: %v", err)
	}
	args, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(args), "--info-dir="+dir) || !strings.Contains(string(args), path) {
		t.Fatalf("install-info args %q, err %v", args, err)
	}
}
