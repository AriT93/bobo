package ui

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/render"
)

func (e *formEditor) closeFiles() {
	for _, u := range e.files {
		u.Close()
	}
	e.files = nil
}

func (m *Model) pickUpload(e *formEditor) tea.Cmd {
	m.form = nil
	m.refresh()
	focus := m.startInput(inputOpen, "file · ctrl+u clears: ", "@")
	m.compl.upload = e
	m.compl.pages = nil
	m.compl.files.all = true
	return tea.Batch(focus, m.updateOpen())
}

func (m *Model) chooseUpload(target string) tea.Cmd {
	e := m.compl.upload
	u, err := url.Parse(target)
	if err == nil && runtime.GOOS == "windows" && len(u.Path) > 2 && u.Path[2] == ':' {
		u.Path = strings.TrimPrefix(u.Path, "/")
	}
	if err != nil || u.Scheme != "file" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || !filepath.IsAbs(filepath.FromSlash(u.Path)) {
		m.setStatus("choose a local file", true)
		return nil
	}
	file, err := engine.OpenUpload(filepath.FromSlash(u.Path))
	if err != nil {
		m.setStatus(err.Error(), true)
		return nil
	}
	e.files = append(e.files, file)
	if err := engine.CheckFiles(e.field.Origin, e.field, e.files); err != nil {
		file.Close()
		e.files = e.files[:len(e.files)-1]
		m.setStatus(err.Error(), true)
		return nil
	}
	m.compl.upload = nil
	m.closeCompletion()
	m.inputKind = inputNone
	m.input.Blur()
	m.form = e
	m.refresh()
	return nil
}

func (e *formEditor) uploadLines() []string {
	lines := []string{"Give files to " + render.Sanitize(e.field.Origin) + "?"}
	for _, u := range e.files {
		lines = append(lines, fmt.Sprintf("%s · %d bytes", u.Name(), u.Size()))
	}
	keys := "enter chooses · ctrl+enter submits · ctrl+u clears · esc cancels"
	if e.field.Multiple {
		keys = "a adds · " + keys
	}
	return append(lines, keys)
}

func (m *Model) applyFiles(e *formEditor, submit bool) tea.Cmd {
	cmd := m.runControl(e.field, submit, false, nil, func(ctx context.Context, f engine.Forms) error {
		err := f.(engine.Files).SetFiles(ctx, e.field.Origin, e.field, e.files)
		if err == nil && submit {
			return f.Submit(ctx, e.field.Origin, e.field)
		}
		return err
	})
	if cmd == nil {
		e.closeFiles()
		return nil
	}
	return func() tea.Msg { defer e.closeFiles(); return cmd() }
}
