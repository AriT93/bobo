package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/lsp"
)

func TestSourceImportRegexes(t *testing.T) {
	cases := []struct{ lang, text, want string }{
		{"go", "import \"net/http\"", "net/http"},
		{"go", "\t\"fmt\"", "fmt"},
		{"c", "#include <stdio.h>", "stdio.h"},
		{"cpp", "# include \"local.h\"", "local.h"},
		{"python", "from package.module import item", "package.module"},
		{"python", "import os.path", "os.path"},
		{"js", "import value from './value.js'", "./value.js"},
		{"ts", "export { value } from './value'", "./value"},
		{"rust", "use std::io;", "std::io"},
	}
	for _, tc := range cases {
		got := sourceImports(tc.lang, tc.text)
		if len(got) != 1 || got[0].spec != tc.want {
			t.Errorf("%s %q => %+v, want %q", tc.lang, tc.text, got, tc.want)
		}
	}
	if got := sourceImports("go", "x := \"not import\""); len(got) != 0 {
		t.Errorf("non-import matched: %+v", got)
	}
}

func TestImportLinkResolvesOnlyWhenFollowed(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFile(t, a, "package a\nimport \"m/b\"\n")
	writeFile(t, b, "package b\n")
	m := codeModel(t, fileURL(a))
	if len(m.cur.res.Links) != 1 || !strings.Contains(m.cur.res.Links[0].URL, "bobo-lsp-import:") {
		t.Fatalf("source imports = %+v", m.cur.res.Links)
	}
	if m.cfg.LSP != nil {
		t.Fatal("rendering source unexpectedly configured an LSP")
	}
	t.Setenv("BOBO_UI_FAKE_LSP", "1")
	m.cfg.LSP = &lsp.Manager{Servers: map[string]lsp.Server{"go": {Command: []string{os.Args[0]}, LanguageID: "go"}}}
	cmd := m.openLink(m.cur.res.Links[0])
	if cmd == nil {
		t.Fatal("following import did not request resolution")
	}
	msg := cmd().(sourceImportMsg)
	mm, load := m.Update(msg)
	m = mm.(Model)
	if load == nil {
		t.Fatalf("resolved import did not open target: %q", m.status)
	}
	mm, _ = m.Update(load())
	m = mm.(Model)
	if lspPath(m.cur.url) != b || m.cur.fragment != "L1" {
		t.Fatalf("opened %q at %q, want %q#L1", m.cur.url, m.cur.fragment, b)
	}
}

func TestUnresolvedImportBecomesPlainSourceText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.py")
	writeFile(t, path, "import missing_package\n")
	m := codeModel(t, fileURL(path))
	if len(m.cur.res.Links) != 1 {
		t.Fatalf("links = %+v", m.cur.res.Links)
	}
	m.showSourceImport(sourceImportMsg{seq: m.seq, from: m.cur.url, linkN: 1})
	if len(m.cur.res.Links) != 0 {
		t.Fatalf("unresolved link remains: %+v", m.cur.res.Links)
	}
	if !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "import missing_package") {
		t.Fatal("plain import text was removed")
	}
}
