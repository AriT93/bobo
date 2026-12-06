package ui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/lsp"
)

// definitionTimeout covers a server's first start, when gopls or clangd
// loads the project before it can answer.
const definitionTimeout = 60 * time.Second

type definitionMsg struct {
	seq  int // the load sequence the request was made in
	from string
	locs []lsp.Location
	err  error
}

// sourcePosition maps a display point of a source listing to a zero-based
// file line and UTF-16 column.
func (m *Model) sourcePosition(line, col int) (lsp.Position, error) {
	res := m.cur.res
	if line < 0 || line >= len(res.SourceRows) || res.SourceRows[line].Line == 0 {
		return lsp.Position{}, errors.New("not on a line of code")
	}
	row := res.SourceRows[line]
	shown := row.Col + max(col-res.SourceGutter, 0)
	src := strings.Split(strings.ReplaceAll(res.Source(), "\r\n", "\n"), "\n")
	if row.Line > len(src) {
		return lsp.Position{}, errors.New("line out of range")
	}
	text := src[row.Line-1]
	// The listing shows each tab as four spaces: walk the source runes to
	// the one under the displayed column.
	runes, width := 0, 0
	for _, r := range text {
		w := 1
		if r == '\t' {
			w = 4
		}
		if width+w > shown {
			break
		}
		width += w
		runes++
	}
	return lsp.Position{Line: row.Line - 1, Character: lsp.UTF16Col(text, runes)}, nil
}

// gotoDefinition asks the language server where the symbol under the
// visual cursor is defined.
func (m *Model) gotoDefinition() tea.Cmd {
	if m.cur == nil || m.cur.res == nil || m.cur.res.DocType != docs.Source {
		m.setStatus("gd works in source files", true)
		return nil
	}
	if m.cfg.LSP == nil {
		m.setStatus("no language servers configured", true)
		return nil
	}
	path := lspPath(m.cur.url)
	if path == "" {
		m.setStatus("gd needs a local file", true)
		return nil
	}
	pos, err := m.sourcePosition(m.visual.cursor.line, m.visual.cursor.col)
	if err != nil {
		m.setStatus(err.Error(), true)
		return nil
	}
	lang, text, mgr, seq, from := m.cur.res.Lang(), m.cur.res.Source(), m.cfg.LSP, m.seq, m.cur.url
	m.setStatus("finding definition…", false)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
		defer cancel()
		locs, err := mgr.Definition(ctx, lang, path, text, pos)
		return definitionMsg{seq: seq, from: from, locs: locs, err: err}
	}
}

// lspPath is the local path of a file:// page URL, or "".
func lspPath(pageURL string) string {
	base, _ := splitFragment(pageURL)
	return lsp.URIPath(base)
}

// showDefinition opens the first location a definition request found.
func (m *Model) showDefinition(msg definitionMsg) tea.Cmd {
	if m.cur == nil || msg.seq != m.seq || msg.from != m.cur.url {
		return nil // the user moved on
	}
	switch {
	case msg.err != nil:
		m.setStatus("definition: "+msg.err.Error(), true)
		return nil
	case len(msg.locs) == 0:
		m.setStatus("no definition found", false)
		return nil
	}
	loc := msg.locs[0]
	frag := "L" + strconv.Itoa(loc.Range.Start.Line+1)
	m.visual = visualSelection{}
	note := ""
	if len(msg.locs) > 1 {
		note = fmt.Sprintf(" (1 of %d)", len(msg.locs))
	}
	if lspPath(loc.URI) == lspPath(m.cur.url) {
		m.jumpWithin(frag)
		m.setStatus(m.status+note, false)
		return nil
	}
	base, _ := splitFragment(loc.URI)
	cmd := m.load(base+"#"+frag, false)
	m.setStatus("opening "+lspPath(loc.URI)+note, false)
	return cmd
}
