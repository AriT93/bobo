package ui

import (
	"context"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/lsp"
	"git.turetzky.org/bobo/bobo/internal/render"
)

type sourceImport struct {
	line, column int
	spec         string
}

var importPatterns = map[string]*regexp.Regexp{
	"go":     regexp.MustCompile(`^\s*import\s+(?:[\w.]+\s+)?"([^"\n]+)"|^\s*(?:[\w.]+\s+)?"([^"\n]+)"\s*(?://.*)?$`),
	"c":      regexp.MustCompile(`^\s*#\s*include\s*[<"]([^>"]+)[>"]`),
	"cpp":    regexp.MustCompile(`^\s*#\s*include\s*[<"]([^>"]+)[>"]`),
	"python": regexp.MustCompile(`^\s*(?:from\s+([\w.]+)\s+import|import\s+([\w.]+))`),
	"js":     regexp.MustCompile(`^\s*(?:import\s+(?:[^;]*?\s+from\s+)?|export\s+[^;]*?\s+from\s+)['"]([^'"]+)['"]`),
	"jsx":    regexp.MustCompile(`^\s*(?:import\s+(?:[^;]*?\s+from\s+)?|export\s+[^;]*?\s+from\s+)['"]([^'"]+)['"]`),
	"ts":     regexp.MustCompile(`^\s*(?:import\s+(?:[^;]*?\s+from\s+)?|export\s+[^;]*?\s+from\s+)['"]([^'"]+)['"]`),
	"rust":   regexp.MustCompile(`^\s*(?:pub\s+)?use\s+([\w:]+)`),
}

func sourceImports(lang, source string) []sourceImport {
	re, ok := importPatterns[strings.ToLower(lang)]
	if !ok {
		return nil
	}
	var refs []sourceImport
	for i, line := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		m := re.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		for g := 2; g+1 < len(m); g += 2 {
			if m[g] >= 0 {
				refs = append(refs, sourceImport{line: i, column: m[g], spec: line[m[g]:m[g+1]]})
				break
			}
		}
	}
	return refs
}

// annotateSourceImports adds one numbered link at the end of each import
// line. It performs no LSP requests; resolution happens only on follow.
func annotateSourceImports(doc *render.Doc, lang, source string) {
	if doc == nil {
		return
	}
	for _, ref := range sourceImports(lang, source) {
		last := -1
		for i, row := range doc.SourceRows {
			if row.Line == ref.line+1 {
				last = i
			}
		}
		if last < 0 {
			continue
		}
		n := len(doc.Links) + 1
		url := "bobo-lsp-import:" + strconv.Itoa(ref.line) + ":" + strconv.Itoa(ref.column) + ":" + url.QueryEscape(ref.spec)
		doc.Links = append(doc.Links, render.Link{N: n, URL: url, Text: ref.spec, Line: last})
		marker := render.RefMarker(n)
		doc.Plain[last] += marker
		doc.Lines[last] += marker
	}
}

type sourceImportMsg struct {
	tabID uint64
	seq   int
	from  string
	linkN int
	locs  []lsp.Location
	err   error
}

func (m *Model) followSourceImport(link render.Link) tea.Cmd {
	if m.cur == nil || m.cur.res == nil {
		return nil
	}
	if m.cfg.LSP == nil {
		m.removeSourceImportLink(link.N)
		m.setStatus("no language servers configured", true)
		return nil
	}
	parts := strings.SplitN(strings.TrimPrefix(link.URL, "bobo-lsp-import:"), ":", 3)
	if len(parts) != 3 {
		return nil
	}
	line, e1 := strconv.Atoi(parts[0])
	col, e2 := strconv.Atoi(parts[1])
	spec, e3 := url.QueryUnescape(parts[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return nil
	}
	path := lspPath(m.cur.url)
	if path == "" {
		return nil
	}
	lang, source, mgr, seq, from, tabID := m.cur.res.Lang(), m.cur.res.Source(), m.cfg.LSP, m.seq, m.cur.url, m.currentTabID()
	linkN := link.N
	m.setStatus("resolving import…", false)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
		defer cancel()
		// A server may know an exact target without a definition at the
		// import token. Ask for document links only after the user follows.
		if links, err := mgr.DocumentLinks(ctx, lang, path, source); err == nil {
			for _, item := range links {
				if item.Range.Start.Line != line || item.Target == "" {
					continue
				}
				if target := lsp.URIPath(item.Target); target != "" {
					return sourceImportMsg{tabID: tabID, seq: seq, from: from, linkN: linkN, locs: []lsp.Location{{URI: lsp.FileURI(filepath.Clean(target))}}}
				}
			}
		}
		lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
		if line < 0 || line >= len(lines) {
			return sourceImportMsg{tabID: tabID, seq: seq, from: from, linkN: linkN}
		}
		pos := lsp.Position{Line: line, Character: lsp.UTF16Col(lines[line], len([]rune(lines[line][:min(col, len(lines[line]))])))}
		_ = spec
		locs, err := mgr.Definition(ctx, lang, path, source, pos)
		return sourceImportMsg{tabID: tabID, seq: seq, from: from, linkN: linkN, locs: locs, err: err}
	}
}

func (m *Model) showSourceImport(msg sourceImportMsg) tea.Cmd {
	if m.cur == nil || msg.seq != m.seq || msg.from != m.cur.url {
		return nil
	}
	if msg.err != nil {
		m.removeSourceImportLink(msg.linkN)
		m.setStatus("import: "+msg.err.Error(), true)
		return nil
	}
	if len(msg.locs) == 0 {
		m.removeSourceImportLink(msg.linkN)
		m.setStatus("unresolved import", false)
		return nil
	}
	return m.showDefinition(definitionMsg{tabID: msg.tabID, seq: msg.seq, from: msg.from, locs: msg.locs})
}

func (m *Model) removeSourceImportLink(n int) {
	if m.cur == nil || m.cur.res == nil || n < 1 || n > len(m.cur.res.Links) {
		return
	}
	doc := m.cur.res.Doc
	for i, link := range doc.Links {
		if link.Line < 0 || link.Line >= len(doc.Plain) {
			continue
		}
		oldMarker := render.RefMarker(i + 1)
		if i+1 == n {
			doc.Plain[link.Line] = strings.TrimSuffix(doc.Plain[link.Line], oldMarker)
			doc.Lines[link.Line] = strings.TrimSuffix(doc.Lines[link.Line], oldMarker)
		} else if i+1 > n {
			newMarker := render.RefMarker(i)
			doc.Plain[link.Line] = strings.TrimSuffix(doc.Plain[link.Line], oldMarker) + newMarker
			doc.Lines[link.Line] = strings.TrimSuffix(doc.Lines[link.Line], oldMarker) + newMarker
		}
	}
	doc.Links = append(doc.Links[:n-1], doc.Links[n:]...)
	for i := range doc.Links {
		doc.Links[i].N = i + 1
	}
	m.refresh()
}
