package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/lsp"
)

func TestSourceImportRegexes(t *testing.T) {
	cases := []struct{ lang, text, want string }{
		{"go", "import \"net/http\"", "net/http"},
		{"go", "import tea \"charm.land/bubbletea/v2\"", "charm.land/bubbletea/v2"},
		{"go", "import . \"x\"", "x"},
		{"go", "import _ \"x\"", "x"},
		{"go", "\t\"fmt\"", "fmt"},
		{"c", "#include <stdio.h>", "stdio.h"},
		{"cpp", "# include \"local.h\"", "local.h"},
		{"python", "from package.module import item", "package.module"},
		{"python", "import os.path", "os.path"},
		{"python", "import x as y", "x"},
		{"python", "from a.b import c", "a.b"},
		{"js", "import value from './value.js'", "./value.js"},
		{"js", "import * as x from \"y\"", "y"},
		{"js", "import {a} from \"y\"", "y"},
		{"ts", "export { value } from './value'", "./value"},
		{"ts", "import {a} from \"y\"", "y"},
		{"rust", "use std::io;", "std::io"},
		{"rust", "use a::b as c;", "a::b"},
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

func TestAliasedImportLinesRenderLinks(t *testing.T) {
	cases := []struct{ ext, source string }{
		{".go", "package p\nimport tea \"charm.land/bubbletea/v2\"\n"},
		{".go", "package p\nimport . \"x\"\n"},
		{".go", "package p\nimport _ \"x\"\n"},
		{".py", "import x as y\n"},
		{".py", "from a.b import c\n"},
		{".js", "import * as x from \"y\";\n"},
		{".js", "import {a} from \"y\";\n"},
		{".ts", "import * as x from \"y\";\n"},
		{".ts", "import {a} from \"y\";\n"},
		{".rs", "use a::b as c;\n"},
	}
	for i, tc := range cases {
		path := filepath.Join(t.TempDir(), "source"+tc.ext)
		writeFile(t, path, tc.source)
		m := codeModel(t, fileURL(path))
		if len(m.cur.res.Links) != 1 {
			t.Errorf("case %d (%s): links = %+v", i, tc.source, m.cur.res.Links)
		}
	}
}

func TestGoImportBlockLinksPlainAndAliasedEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "imports.go")
	source := "package p\nimport (\n\t\"net/url\"\n\ttea \"charm.land/bubbletea/v2\"\n\t. \"x\"\n\t_ \"y\"\n)\n"
	writeFile(t, path, source)
	m := codeModel(t, fileURL(path))
	want := []string{"net/url", "charm.land/bubbletea/v2", "x", "y"}
	if len(m.cur.res.Links) != len(want) {
		t.Fatalf("links = %+v", m.cur.res.Links)
	}
	for i, spec := range want {
		link := m.cur.res.Links[i]
		if link.Text != spec {
			t.Errorf("link %d text = %q, want %q", i+1, link.Text, spec)
		}
		row := m.cur.res.SourceRows[link.Line]
		if row.Line != i+3 {
			t.Errorf("link %d appears on source line %d, want %d", i+1, row.Line, i+3)
		}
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
	allowServer(t, m, a)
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
