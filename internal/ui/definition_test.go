package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/lsp"
)

func TestSourcePositionTabsAndWrap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	long := "\tx := \"" + strings.Repeat("é", 150) + "\" + y"
	writeFile(t, path, "package a\n\nfunc f() {\n"+long+"\n}\n")
	m := codeModel(t, fileURL(path))
	res := m.cur.res
	row := res.Anchors["L4"]
	g := res.SourceGutter
	// "x" is shown after the tab's four spaces.
	if pos, err := m.sourcePosition(row, g+4); err != nil || pos != (lsp.Position{Line: 3, Character: 1}) {
		t.Fatalf("x: %+v %v", pos, err)
	}
	// The tab itself maps to column 0 from any of its four cells.
	if pos, _ := m.sourcePosition(row, g+2); pos.Character != 0 {
		t.Errorf("inside tab: %+v", pos)
	}
	// "y" is on the wrapped continuation row.
	last := row
	for last+1 < len(res.SourceRows) && res.SourceRows[last+1].Line == 4 {
		last++
	}
	if last == row {
		t.Fatal("line 4 did not wrap")
	}
	yCol := len([]rune(res.Plain[last])) - 1
	if pos, err := m.sourcePosition(last, yCol); err != nil || pos.Character != len([]rune(long))-1 {
		t.Fatalf("y: %+v %v, want character %d", pos, err, len([]rune(long))-1)
	}
	if _, err := m.sourcePosition(len(res.Plain)+5, 0); err == nil {
		t.Error("want an error past the end")
	}
}

func TestShowDefinition(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFile(t, a, strings.Repeat("// a\n", 100))
	writeFile(t, b, "package b\n")
	m := codeModel(t, fileURL(a))

	// Same file: an in-page jump, no load.
	loc := lsp.Location{URI: lsp.FileURI(a), Range: lsp.Range{Start: lsp.Position{Line: 79}}}
	if cmd := m.showDefinition(definitionMsg{seq: m.seq, from: m.cur.url, locs: []lsp.Location{loc, loc}}); cmd != nil {
		t.Fatal("same-file definition started a load")
	}
	if m.cur.fragment != "L80" || m.status != "line 80 (1 of 2)" {
		t.Fatalf("fragment %q status %q", m.cur.fragment, m.status)
	}

	// Another file loads it at the line.
	loc = lsp.Location{URI: lsp.FileURI(b), Range: lsp.Range{Start: lsp.Position{Line: 0}}}
	cmd := m.showDefinition(definitionMsg{seq: m.seq, from: m.cur.url, locs: []lsp.Location{loc}})
	if cmd == nil {
		t.Fatal("no load for another file")
	}
	mm, _ := m.Update(cmd())
	m = mm.(Model)
	if !strings.HasSuffix(m.cur.url, "/b.go") || m.cur.fragment != "L1" {
		t.Fatalf("url %q fragment %q", m.cur.url, m.cur.fragment)
	}

	// Stale and failed answers.
	if cmd := m.showDefinition(definitionMsg{seq: m.seq - 1, from: m.cur.url, locs: []lsp.Location{loc}}); cmd != nil {
		t.Error("stale answer acted")
	}
	m.showDefinition(definitionMsg{seq: m.seq, from: m.cur.url, err: errors.New("boom")})
	if !m.statusErr || m.status != "definition: boom" {
		t.Errorf("status %q", m.status)
	}
}

func TestGotoDefinitionNeedsServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	writeFile(t, path, "package a\n")
	m := codeModel(t, fileURL(path))
	m, _ = press(m, "v")
	mm, _ := m.Update(key("g"))
	mm, cmd := mm.Update(key("d"))
	m = mm.(Model)
	if cmd != nil || m.status != "no language servers configured" {
		t.Fatalf("cmd %v status %q", cmd != nil, m.status)
	}
}

func TestNormalModeGDUsesVisibleSourceCursor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	writeFile(t, path, "package a\nfunc f() {}\n")
	m := codeModel(t, fileURL(path))
	if m.cur.res.DocType != docs.Source {
		t.Fatalf("type = %v", m.cur.res.DocType)
	}
	m.cfg.LSP = &lsp.Manager{Servers: map[string]lsp.Server{"go": {Command: []string{"missing-test-server"}}}}
	mm, cmd := m.Update(key("g"))
	m = mm.(Model)
	if cmd != nil {
		t.Fatal("prefix should wait for second key")
	}
	mm, cmd = m.Update(key("d"))
	m = mm.(Model)
	if cmd == nil {
		t.Fatalf("normal-mode gd did not request a definition: %q", m.status)
	}
	if !m.visual.active || m.visual.selecting || m.visual.cursor.line != 0 {
		t.Fatalf("cursor state = %+v", m.visual)
	}
}

func TestReferencesPageFromFakeLSP(t *testing.T) {
	t.Setenv("BOBO_UI_FAKE_LSP", "1")
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFile(t, a, "package a\nfunc target() {}\n")
	writeFile(t, b, "package b\nfunc caller() { target() }\n")
	m := codeModel(t, fileURL(a))
	m.cfg.LSP = &lsp.Manager{Servers: map[string]lsp.Server{"go": {Command: []string{os.Args[0]}, LanguageID: "go"}}}
	defer m.cfg.LSP.Close()
	allowServer(t, m, a)
	m.visual = visualSelection{active: true, cursor: textPoint{line: m.cur.res.Anchors["L2"], col: m.cur.res.SourceGutter + 5}}
	cmd := m.gotoReferences()
	if cmd == nil {
		t.Fatalf("gr did not request references: %q", m.status)
	}
	m.showReferences(cmd().(referencesMsg))
	if m.refsPage == nil {
		t.Fatalf("references page missing: %q", m.status)
	}
	if len(m.cur.res.Links) != 2 {
		t.Fatalf("links = %+v; text: %q", m.cur.res.Links, strings.Join(m.cur.res.Plain, "\n"))
	}
	joined := strings.Join(m.cur.res.Plain, "\n")
	for _, want := range []string{"References: target", "a.go", "line 2 · func target() {}", "b.go", "line 1 · package b"} {
		if !strings.Contains(joined, want) {
			t.Errorf("references page missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "# References") || strings.Contains(joined, "##") {
		t.Errorf("references page contains raw Markdown:\n%s", joined)
	}
	if !strings.HasSuffix(m.cur.res.Links[1].URL, "b.go#L1") {
		t.Errorf("second reference URL = %q", m.cur.res.Links[1].URL)
	}
	mm, _ := m.Update(key("H"))
	m = mm.(Model)
	if m.refsPage != nil || m.cur.res.DocType != docs.Source {
		t.Fatal("H did not return to source view")
	}
	m.visual = visualSelection{active: true, cursor: textPoint{line: m.cur.res.Anchors["L2"], col: m.cur.res.SourceGutter + 5}}
	cmd = m.gotoReferences()
	m.showReferences(cmd().(referencesMsg))
	linkCmd := m.openLink(m.cur.res.Links[1])
	if linkCmd == nil {
		t.Fatal("reference link did not open")
	}
	mm, _ = m.Update(linkCmd())
	m = mm.(Model)
	if lspPath(m.cur.url) != b || m.cur.fragment != "L1" {
		t.Fatalf("reference opened %q at %q", m.cur.url, m.cur.fragment)
	}
}

var _ tea.Msg = definitionMsg{}

func allowServer(t *testing.T, m Model, path string) {
	t.Helper()
	if err := m.cfg.LSP.Allow(m.cfg.LSP.Untrusted("go", path)); err != nil {
		t.Fatal(err)
	}
}

func TestAsksOnceBeforeLanguageServer(t *testing.T) {
	t.Setenv("BOBO_UI_FAKE_LSP", "1")
	path := filepath.Join(t.TempDir(), "a.go")
	writeFile(t, path, "package a\nfunc target() {}\n")
	writeFile(t, filepath.Join(filepath.Dir(path), "b.go"), "package a\n")
	m := codeModel(t, fileURL(path))
	m.cfg.LSP = &lsp.Manager{Servers: map[string]lsp.Server{"go": {Command: []string{os.Args[0]}, LanguageID: "go"}}}
	defer m.cfg.LSP.Close()
	ask := func(want bool) tea.Cmd {
		t.Helper()
		m.visual = visualSelection{active: true, cursor: textPoint{line: m.cur.res.Anchors["L2"], col: m.cur.res.SourceGutter + 5}}
		cmd := m.gotoReferences()
		if asks := m.inputKind == inputConfirm && strings.Contains(m.input.Prompt, "language server"); asks != want {
			t.Fatalf("asks: %v, want %v (%q)", asks, want, m.input.Prompt)
		}
		return cmd
	}
	for _, no := range []string{"n", "esc", "enter", "q"} {
		ask(true)
		var cmd tea.Cmd
		m, cmd = press(m, no)
		if cmd != nil || m.inputKind != inputNone || m.status != "language server not started" {
			t.Fatalf("%s: cmd %v, status %q", no, cmd != nil, m.status)
		}
	}
	ask(true)
	m, cmd := press(m, "y")
	if cmd == nil {
		t.Fatal("yes did not run the request")
	}
	if msg, ok := cmd().(referencesMsg); !ok || msg.err != nil || len(msg.locs) != 2 {
		t.Fatalf("got %+v", msg)
	}
	if msg, ok := ask(false)().(referencesMsg); !ok || msg.err != nil {
		t.Fatalf("second request: %+v", msg)
	}
}
