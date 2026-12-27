package ui

import (
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/procenv"
)

type openFinderMsg struct {
	tabID, promptID uint64
	target          string
}

func (m *Model) externalFinder() tea.Cmd {
	if len(m.cfg.OpenFinder) == 0 {
		return nil
	}
	c := &m.compl
	if !c.files.done {
		c.finderWaiting = true
		return m.findFiles()
	}
	c.finderWaiting = false
	cmd, output := m.finderProcess()
	tabID, promptID := m.currentTabID(), c.id
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return openFinderMsg{tabID: tabID, promptID: promptID, target: finderTarget(output.String(), err)}
	})
}

func (m *Model) finderProcess() (*exec.Cmd, *strings.Builder) {
	var input strings.Builder
	seen := make(map[string]bool)
	add := func(s string) {
		if s != "" && !seen[s] && !strings.ContainsAny(s, "\r\n\x00") {
			seen[s] = true
			input.WriteString(s)
			input.WriteByte('\n')
		}
	}
	for _, source := range []string{"hist", "bm"} {
		for _, row := range m.compl.pages {
			if row.source == source {
				add(row.URL)
			}
		}
	}
	for _, row := range m.compl.files.rows {
		add(filepath.Join(m.fileRoot(), filepath.FromSlash(row.name)))
	}
	argv := m.cfg.OpenFinder
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = procenv.WithoutNotionToken(cmd.Environ())
	var output strings.Builder
	cmd.Stdin = strings.NewReader(input.String())
	cmd.Stdout = &output
	return cmd, &output
}

func finderTarget(output string, err error) string {
	if err != nil {
		return ""
	}
	line := strings.TrimSuffix(strings.TrimSuffix(output, "\n"), "\r")
	if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n\x00") {
		return ""
	}
	if filepath.IsAbs(line) && fileExists(line) {
		return localFileURL(line)
	}
	return line
}

func (m *Model) receiveOpenFinder(msg openFinderMsg) tea.Cmd {
	if m.inputKind != inputOpen || m.compl.id != msg.promptID || msg.target == "" {
		return nil
	}
	if m.compl.upload != nil {
		return m.chooseUpload(msg.target)
	}
	m.closeCompletion()
	m.inputKind = inputNone
	m.input.Blur()
	return m.load(msg.target, false)
}
