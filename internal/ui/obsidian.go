package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/export"
)

type obsidianMsg struct {
	tabID        uint64
	action, path string
	err          error
}

func (m Model) cmdAppendObsidianInbox() (tea.Model, tea.Cmd) {
	return m.appendObsidianSelection(false)
}

func (m Model) cmdAppendObsidianDaily() (tea.Model, tea.Cmd) {
	return m.appendObsidianSelection(true)
}

func (m Model) appendObsidianSelection(daily bool) (tea.Model, tea.Cmd) {
	if !m.visual.active || !m.requireSelection() {
		return m, nil
	}
	vault, inbox := m.cfg.ObsidianVault, m.cfg.ObsidianInbox
	if vault == "" {
		m.setStatus("configure [obsidian] vault", true)
		return m, nil
	}
	now := time.Now()
	entry := export.ObsidianQuote(m.selectionText(), m.cur.url, m.cur.res.Title, now)
	tabID := m.currentTabID()
	m.visual = visualSelection{}
	m.setStatus("appending to Obsidian…", false)
	m.refresh()
	return m, func() tea.Msg {
		msg := obsidianMsg{tabID: tabID, action: "appended to"}
		if daily {
			msg.path, msg.err = export.AppendObsidianDaily(vault, entry, now)
		} else {
			msg.path, msg.err = export.AppendObsidianInbox(vault, inbox, entry)
		}
		return msg
	}
}

// OpenObsidianCLI opens a saved page note through Obsidian's official CLI.
func OpenObsidianCLI(vault, path string) error {
	vault, err := filepath.Abs(vault)
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(vault, path)
	if err != nil {
		return err
	}
	binary, err := exec.LookPath("obsidian")
	if err != nil {
		if runtime.GOOS != "darwin" {
			return fmt.Errorf("find Obsidian CLI: %w", err)
		}
		binary = "/Applications/Obsidian.app/Contents/MacOS/obsidian-cli"
		if _, statErr := os.Stat(binary); statErr != nil {
			return fmt.Errorf("find Obsidian CLI: %w", statErr)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	argv := []string{binary, "open", "path=" + filepath.ToSlash(rel), "vault=" + filepath.Base(vault)}
	if err := ExecRunner(ctx, argv); err != nil {
		return fmt.Errorf("obsidian CLI: %w", err)
	}
	return nil
}
