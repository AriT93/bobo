package ui

import (
	"context"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/filefinder"
	fuzzymatch "github.com/AriT93/bobo/internal/fuzzy"
)

type openFiles struct {
	rows          []openCandidate
	done, partial bool
	all           bool
	scanCancel    context.CancelFunc
	rankCancel    context.CancelFunc
	rankID        uint64
}

type openFilesMsg struct {
	tabID, promptID uint64
	rows            []openCandidate
	partial         bool
}

type openRanksMsg struct {
	tabID, promptID, rankID uint64
	rows                    []openCandidate
	query                   fuzzymatch.Query
}

type startPickMsg struct{}

func (m *Model) fileRoot() string {
	return firstSet(m.cfg.PickDir, m.cfg.WorkingDir)
}

func (m *Model) findFiles() tea.Cmd {
	c := &m.compl
	if c.files.done || c.files.scanCancel != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.files.scanCancel = cancel
	tabID, id, root := m.currentTabID(), c.id, m.fileRoot()
	return func() tea.Msg {
		result := filefinder.Scan(ctx, root)
		rows := make([]openCandidate, 0, len(result.Paths))
		for _, path := range result.Paths {
			if ctx.Err() != nil {
				return nil
			}
			rows = append(rows, openCandidate{
				name: path, URL: localFileURL(filepath.Join(root, filepath.FromSlash(path))),
				readable: docs.ReadableFilename(path),
			})
		}
		return openFilesMsg{tabID: tabID, promptID: id, rows: rows, partial: result.Partial}
	}
}

func (m *Model) receiveOpenFiles(msg openFilesMsg) tea.Cmd {
	c := &m.compl
	paletteFiles := m.inputKind == inputPalette && strings.HasPrefix(m.input.Value(), "@")
	if (m.inputKind != inputOpen && !paletteFiles) || c.id != msg.promptID {
		return nil
	}
	c.files.scanCancel()
	c.files.scanCancel = nil
	c.files.done, c.files.partial, c.files.rows = true, msg.partial, msg.rows
	if m.palette != nil {
		m.palette.valid = false
	}
	var rank tea.Cmd
	if c.mode == completeFiles {
		rank = m.rankFiles()
	}
	if c.finderWaiting {
		return tea.Batch(rank, m.externalFinder())
	}
	return rank
}

func (c *completion) stopRankingFiles() {
	if c.files.rankCancel != nil {
		c.files.rankCancel()
		c.files.rankCancel = nil
		c.files.rankID++
	}
}

func (m *Model) closeCompletion() {
	c := &m.compl
	if c.upload != nil {
		c.upload.closeFiles()
	}
	if c.files.scanCancel != nil {
		c.files.scanCancel()
	}
	c.stopRankingFiles()
	m.compl = completion{}
}

func (m *Model) rankFiles() tea.Cmd {
	c := &m.compl
	c.stopRankingFiles()
	c.matches, c.sel = nil, -1
	if !c.files.done || len(c.files.rows) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.files.rankCancel = cancel
	c.files.rankID++
	all, value, rows := c.files.all, strings.TrimPrefix(m.input.Value(), "@"), c.files.rows
	tabID, promptID, rankID := m.currentTabID(), c.id, c.files.rankID
	return func() tea.Msg {
		ranked := completion{mode: completeFiles, files: openFiles{all: all}}
		ranked.rank(ctx, rows, value)
		if ctx.Err() != nil {
			return nil
		}
		return openRanksMsg{tabID: tabID, promptID: promptID, rankID: rankID, rows: ranked.matches, query: ranked.query}
	}
}

func (m *Model) receiveOpenRanks(msg openRanksMsg) {
	c := &m.compl
	paletteFiles := m.inputKind == inputPalette && strings.HasPrefix(m.input.Value(), "@")
	if (m.inputKind != inputOpen && !paletteFiles) || c.mode != completeFiles || c.id != msg.promptID || c.files.rankID != msg.rankID {
		return
	}
	c.stopRankingFiles()
	c.matches, c.query = msg.rows, msg.query
	if m.palette != nil {
		m.palette.valid = false
	}
}

func (m *Model) openFilesKey(key string) (tea.Cmd, bool) {
	switch key {
	case "ctrl+f":
		if m.compl.mode != completeFiles {
			m.input.SetValue("@" + m.input.Value())
			m.input.CursorEnd()
			return m.updateOpen(), true
		}
		return nil, true
	case "ctrl+a":
		if m.compl.mode == completeFiles {
			m.compl.files.all = !m.compl.files.all
			return m.rankFiles(), true
		}
	}
	return nil, false
}

func (c *completion) hint() string {
	if c.finderWaiting {
		return "preparing external finder…"
	}
	if c.mode != completeFiles {
		return ""
	}
	hint := "files"
	switch {
	case c.files.partial:
		hint += " (partial)"
	case !c.files.done:
		hint += " · scanning…"
	case c.files.rankCancel != nil:
		hint += " · ranking…"
	case len(c.matches) == 0:
		hint += " · no matches"
	}
	if c.files.all {
		return hint + " · ctrl+a readable files"
	}
	return hint + " · ctrl+a all files"
}
