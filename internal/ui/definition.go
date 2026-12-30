package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/lsp"
	"github.com/AriT93/bobo/internal/reader"
)

// definitionTimeout covers a server's first start, when gopls or clangd
// loads the project before it can answer.
const definitionTimeout = 60 * time.Second

type definitionMsg struct {
	tabID uint64
	seq   int // the load sequence the request was made in
	from  string
	locs  []lsp.Location
	err   error
}

type referencesMsg struct {
	tabID uint64
	seq   int
	from  string
	locs  []lsp.Location
	err   error
}

// serverRequest waits for the user to allow language servers in a repository.
type serverRequest struct {
	dir, status string
	run         tea.Cmd
}

// askServer runs a language server request for path. The first one in a
// repository needs a yes: a server can run what the repository tells it to.
func (m *Model) askServer(lang, path, status string, run tea.Cmd) tea.Cmd {
	dir := m.cfg.LSP.Untrusted(lang, path)
	if dir == "" {
		m.setStatus(status, false)
		return run
	}
	m.serverAsk = &serverRequest{dir: dir, status: status, run: run}
	return m.startInput(inputConfirm, "start a language server in "+cleanText(dir, 60)+"? it may run code from there. y/n ", "")
}

// answerServer runs or drops the request that waits for an answer.
func (m *Model) answerServer(yes bool) tea.Cmd {
	r := m.serverAsk
	m.serverAsk = nil
	if !yes {
		m.setStatus("language server not started", false)
		return nil
	}
	m.setStatus(r.status, false)
	if err := m.cfg.LSP.Allow(r.dir); err != nil {
		m.setStatus(err.Error(), true) // it still runs in this session
	}
	return r.run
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
	lang, text, mgr, seq, from, tabID := m.cur.res.Lang(), m.cur.res.Source(), m.cfg.LSP, m.seq, m.cur.url, m.currentTabID()
	return m.askServer(lang, path, "finding definition…", func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
		defer cancel()
		locs, err := mgr.Definition(ctx, lang, path, text, pos)
		return definitionMsg{tabID: tabID, seq: seq, from: from, locs: locs, err: err}
	})
}

// gotoReferences asks the language server for references at the cursor.
func (m *Model) gotoReferences() tea.Cmd {
	if m.cur == nil || m.cur.res == nil || m.cur.res.DocType != docs.Source {
		m.setStatus("gr works in source files", true)
		return nil
	}
	if m.cfg.LSP == nil {
		m.setStatus("no language servers configured", true)
		return nil
	}
	path := lspPath(m.cur.url)
	if path == "" {
		m.setStatus("gr needs a local file", true)
		return nil
	}
	pos, err := m.sourcePosition(m.visual.cursor.line, m.visual.cursor.col)
	if err != nil {
		m.setStatus(err.Error(), true)
		return nil
	}
	lang, text, mgr, seq, from, tabID := m.cur.res.Lang(), m.cur.res.Source(), m.cfg.LSP, m.seq, m.cur.url, m.currentTabID()
	return m.askServer(lang, path, "finding references…", func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
		defer cancel()
		locs, err := mgr.References(ctx, lang, path, text, pos)
		return referencesMsg{tabID: tabID, seq: seq, from: from, locs: locs, err: err}
	})
}

func (m *Model) showReferences(msg referencesMsg) {
	if m.cur == nil || msg.seq != m.seq || msg.from != m.cur.url {
		return
	}
	if msg.err != nil {
		m.setStatus("references: "+msg.err.Error(), true)
		return
	}
	if len(msg.locs) == 0 {
		m.setStatus("no references found", false)
		return
	}
	groups := map[string][]lsp.Location{}
	var paths []string
	for _, loc := range msg.locs {
		path := lsp.URIPath(loc.URI)
		if path == "" {
			continue
		}
		if _, ok := groups[path]; !ok {
			paths = append(paths, path)
		}
		groups[path] = append(groups[path], loc)
	}
	sort.Strings(paths)
	name := m.sourceNameAtCursor()
	var body strings.Builder
	fmt.Fprintf(&body, "# References: %s\n\n", escapeMarkdown(name))
	root := ""
	if m.cfg.LSP != nil {
		root = m.cfg.LSP.WorkspaceRoot(m.cur.res.Lang(), lspPath(m.cur.url))
	}
	for _, path := range paths {
		displayPath := path
		if rel, err := filepath.Rel(root, path); root != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			displayPath = filepath.ToSlash(rel)
		} else {
			displayPath = filepath.ToSlash(path)
		}
		fmt.Fprintf(&body, "## %s\n\n", escapeMarkdown(displayPath))
		lines := readSourceLines(path)
		for _, loc := range groups[path] {
			line := loc.Range.Start.Line + 1
			text := ""
			if line > 0 && line <= len(lines) {
				text = strings.TrimSpace(lines[line-1])
			}
			relative, relErr := filepath.Rel(filepath.Dir(lspPath(m.cur.url)), path)
			if relErr != nil {
				relative = path
			}
			targetPath := (&url.URL{Path: filepath.ToSlash(relative)}).EscapedPath()
			target := targetPath + "#L" + strconv.Itoa(line)
			fmt.Fprintf(&body, "- [line %d · %s](%s)\n", line, escapeMarkdown(text), target)
		}
		body.WriteByte('\n')
	}
	base, _ := url.Parse(m.cur.url)
	markup, info, err := docs.Load(docs.Markdown, []byte(body.String()), base)
	if err != nil {
		m.setStatus("references: "+err.Error(), true)
		return
	}
	parsed, err := reader.ParseDocument(markup, m.cur.url, "References: "+name, info)
	if err != nil {
		m.setStatus("references: "+err.Error(), true)
		return
	}
	m.refsPage = parsed.RenderView(reader.Reader, m.textWidth(), m.width-m.textLeft(), nil, m.profile).Doc
	m.cur.res = &reader.Result{Doc: m.refsPage, Mode: m.cur.mode}
	m.visual = visualSelection{}
	m.selected = 0
	m.refresh()
	m.vp.GotoTop()
	m.setStatus("references · H returns", false)
}

func escapeMarkdown(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\\`+"`*_{}[]()#+-.!|>", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m *Model) sourceNameAtCursor() string {
	if m.cur == nil || m.cur.res == nil {
		return "symbol"
	}
	pos, err := m.sourcePosition(m.visual.cursor.line, m.visual.cursor.col)
	if err != nil {
		return "symbol"
	}
	lines := strings.Split(strings.ReplaceAll(m.cur.res.Source(), "\r\n", "\n"), "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "symbol"
	}
	runes := []rune(lines[pos.Line])
	idx, units := len(runes), 0
	for i, r := range runes {
		if units >= pos.Character {
			idx = i
			break
		}
		units += 1
		if r > 0xffff {
			units++
		}
	}
	if idx == len(runes) && len(runes) > 0 {
		idx--
	}
	ident := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	if len(runes) == 0 || !ident(runes[idx]) {
		return "symbol"
	}
	lo, hi := idx, idx+1
	for lo > 0 && ident(runes[lo-1]) {
		lo--
	}
	for hi < len(runes) && ident(runes[hi]) {
		hi++
	}
	return string(runes[lo:hi])
}

func readSourceLines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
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
