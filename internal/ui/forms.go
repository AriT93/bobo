package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/render"
)

// ControlBrowser drives page controls. *browser.Browser and BrowserLoader
// satisfy it.
type ControlBrowser interface {
	Filler
	Activate(context.Context, browser.Field, *string) error
}

// ErrControlGone reports that a control is no longer usable in the
// document it was captured in.
var ErrControlGone = errors.New("page changed; reload (R) first")

// LiveControl scans the live page again and returns the control with
// selector, with its current value. It accepts only the captured document
// (doc and origin from the captured field) and a visible, enabled control.
func LiveControl(ctx context.Context, f ControlBrowser, captured browser.Field) (browser.Field, error) {
	fields, err := f.FormFields(ctx)
	if err == nil {
		for _, c := range fields {
			if c.Selector == captured.Selector && c.Doc == captured.Doc && c.Origin == captured.Origin && c.Visible && !c.Disabled {
				return c, nil
			}
		}
	}
	return browser.Field{}, ErrControlGone
}

// ApplyControl changes a live control the way page view does. activate
// clicks it, or picks option for a select; otherwise value replaces its
// text. submit then submits the owning form. Errors never quote value.
// Capture the result with Snapshot.
func ApplyControl(ctx context.Context, f ControlBrowser, field browser.Field, value string, submit, activate bool, option *string) error {
	var err error
	if activate {
		err = f.Activate(ctx, field, option)
	} else {
		err = f.FillField(ctx, field.Origin, field, value)
	}
	if err == nil && submit {
		err = f.Submit(ctx, field.Origin, field)
	}
	return err
}

func (l BrowserLoader) Activate(ctx context.Context, f browser.Field, option *string) error {
	return l.B.Activate(ctx, f, option)
}

type formEditor struct {
	field  browser.Field
	text   textinput.Model
	area   textarea.Model
	cursor int
}
type controlReadyMsg struct {
	tabID uint64
	seq   int
	field browser.Field
	err   error
}

// Scan again for current values, but accept only the captured document.
func (m *Model) openControl(selector string) tea.Cmd {
	if m.cur.page != nil && m.cur.page.Cached {
		m.setStatus("reload (R) before using this control", true)
		return nil
	}
	f, ok := m.loader.(ControlBrowser)
	if !ok {
		m.setStatus("no browser session", true)
		return nil
	}
	var captured browser.Field
	for _, c := range m.cur.page.Fields {
		if c.Selector == selector {
			captured = c
			break
		}
	}
	if captured.Doc == "" {
		m.setStatus("reload (R) before using this control", true)
		return nil
	}
	m.cancelPending()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	m.cancel = cancel
	seq, tabID, shown := m.seq, m.currentTabID(), m.cur.url
	m.loading, m.loadingTo = true, "form control"
	return func() tea.Msg {
		live, err := f.CurrentURL(ctx)
		if err != nil {
			return controlReadyMsg{tabID: tabID, seq: seq, err: errors.New("cannot check live page")}
		}
		if live != shown {
			return controlReadyMsg{tabID: tabID, seq: seq, err: errors.New("browser is on another page; reload (R) first")}
		}
		c, err := LiveControl(ctx, f, captured)
		return controlReadyMsg{tabID: tabID, seq: seq, field: c, err: err}
	}
}
func (m *Model) controlReady(msg controlReadyMsg) tea.Cmd {
	if msg.seq != m.seq {
		return nil
	}
	m.loading = false
	if msg.err != nil {
		m.setStatus(msg.err.Error(), true)
		return nil
	}
	f := msg.field
	switch f.Type {
	case "button", "submit", "reset", "image", "checkbox", "radio":
		return m.actControl(f, "", false, true, nil)
	}
	e := &formEditor{field: f, text: textinput.New(), area: textarea.New()}
	e.text.Prompt = "value: "
	e.text.SetWidth(max(m.width-12, 10))
	e.text.CharLimit = 0
	if f.IsPassword() {
		e.text.EchoMode = textinput.EchoPassword
	} else {
		e.text.SetValue(f.Value)
	}
	e.area.SetWidth(max(m.width-4, 20))
	e.area.SetHeight(6)
	e.area.CharLimit = 0
	e.area.SetValue(f.Value)
	m.form = e
	if f.Type == "select" {
		for i, o := range f.Options {
			if o.Selected {
				e.cursor = i
				break
			}
		}
		m.refresh()
		return nil
	}
	if f.Type == "textarea" {
		m.refresh()
		return e.area.Focus()
	}
	m.refresh()
	return e.text.Focus()
}
func (m Model) updateForm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	e := m.form
	key := msg.String()
	switch key {
	case "esc", "ctrl+c", "ctrl+g":
		m.form = nil
		m.refresh()
		return m, nil
	}
	if e.field.Type == "select" {
		switch key {
		case "up", "shift+tab":
			e.cursor = max(0, e.cursor-1)
		case "down", "tab":
			e.cursor = min(len(e.field.Options)-1, e.cursor+1)
		case "enter":
			if e.cursor >= 0 && e.cursor < len(e.field.Options) && !e.field.Options[e.cursor].Disabled {
				value := e.field.Options[e.cursor].Value
				m.form = nil
				m.refresh()
				return m, m.actControl(e.field, "", false, true, &value)
			}
		}
		m.refresh()
		return m, nil
	}
	if key == "ctrl+s" || key == "enter" && e.field.Type != "textarea" || key == "ctrl+enter" {
		value := e.text.Value()
		if e.field.Type == "textarea" {
			value = e.area.Value()
		}
		m.form = nil
		m.refresh()
		return m, m.actControl(e.field, value, key != "ctrl+s", false, nil)
	}
	var cmd tea.Cmd
	if e.field.Type == "textarea" {
		e.area, cmd = e.area.Update(msg)
	} else {
		e.text, cmd = e.text.Update(msg)
	}
	m.refresh()
	return m, cmd
}
func (e *formEditor) lines() []string {
	lines := []string{"Edit control · enter submits · ctrl+s fills only · esc cancels"}
	if e.field.Type == "select" {
		lines[0] = "Select option · ↑/↓ move · enter chooses · esc cancels"
		for i, o := range e.field.Options {
			mark := "  "
			if i == e.cursor {
				mark = "> "
			}
			label := render.Sanitize(o.Label)
			if o.Disabled {
				label += " (disabled)"
			}
			lines = append(lines, fmt.Sprintf("%s%s", mark, label))
		}
	} else if e.field.Type == "textarea" {
		lines[0] = "Edit text · enter adds newline · ctrl+enter submits · ctrl+s fills only · esc cancels"
		lines = append(lines, e.area.View())
	} else {
		lines = append(lines, e.text.View())
	}
	return lines
}

// formUpdate is the loading target while a form value changes in place.
const formUpdate = "form update"

func (m *Model) actControl(field browser.Field, value string, submit, activate bool, option *string) tea.Cmd {
	f := m.loader.(ControlBrowser)
	m.cancelPending()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancel = cancel
	seq, tabID, shown, mode := m.seq, m.currentTabID(), m.cur.url, m.cur.mode
	site := m.siteSnapshot()
	m.loading, m.loadingTo = true, "form action"
	fill := !submit && (!activate || option != nil || field.Type == "checkbox" || field.Type == "radio")
	if fill {
		m.loadingTo = formUpdate
	}
	return func() tea.Msg {
		// Do not relay browser/page errors: they may quote a typed secret.
		fail := func() tea.Msg {
			return loadedMsg{tabID: tabID, seq: seq, err: errors.New("form action failed; reload (R) and try again")}
		}
		live, err := f.CurrentURL(ctx)
		if err != nil || live != shown {
			return fail()
		}
		if err = ApplyControl(ctx, f, field, value, submit, activate, option); err != nil {
			return fail()
		}
		page, err := f.Snapshot(ctx, 30*time.Second, 300*time.Millisecond)
		if err != nil {
			return fail()
		}
		entry, err := site.entry(page, mode)
		if err != nil {
			return fail()
		}
		return loadedMsg{tabID: tabID, seq: seq, entry: entry, reload: page.URL == shown, fill: fill, action: true, clientRoute: page.ClientNavigated}
	}
}
