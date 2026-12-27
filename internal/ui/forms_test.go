package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/engine"
)

type formBrowser struct {
	picked []string
	fakeBrowser
	activated string
	option    *string
	fillErr   error
}

func (f *formBrowser) SetFiles(_ context.Context, origin string, field engine.Field, files []*engine.Upload) error {
	f.picked = []string{origin}
	for _, file := range files {
		f.picked = append(f.picked, file.Name())
	}
	return nil
}

func TestUploadConfirmation(t *testing.T) {
	m, fb := formModel(t, "file")
	m = run(m, m.openControl(fb.fields[0].Selector))
	if m.compl.upload == nil {
		t.Fatal("missing finder")
	}
	path := filepath.Join(t.TempDir(), "a.txt")
	writeFile(t, path, "abc")
	m.chooseUpload(localFileURL(path))
	if m.form == nil || !strings.Contains(strings.Join(m.form.lines(), " "), "a.txt · 3 bytes") || len(fb.picked) != 0 {
		t.Fatal("missing confirmation")
	}
	next, cmd := m.updateForm(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(next.(Model), cmd)
	if strings.Join(fb.picked, " ") != "https://example.com a.txt" {
		t.Fatal(fb.picked)
	}
}

func (f *formBrowser) Activate(_ context.Context, field engine.Field, option *string) error {
	f.activated = field.Selector
	f.option = option
	return nil
}
func (f *formBrowser) FillField(ctx context.Context, origin string, field engine.Field, value string) error {
	if f.fillErr != nil {
		return f.fillErr
	}
	return f.fakeBrowser.FillField(ctx, origin, field, value)
}
func formModel(t *testing.T, typ string) (Model, *formBrowser) {
	t.Helper()
	field := engine.Field{Selector: `[data-bobo-id="1"]`, Type: typ, Visible: true, Origin: "https://example.com", Doc: "doc1", Value: "prefilled"}
	fb := &formBrowser{fakeBrowser: fakeBrowser{fields: []engine.Field{field}}}
	fb.after = page("https://example.com/login", `<p>updated</p>`)
	m := newLoggedModel(t, &fb.fakeBrowser, fakeVault{})
	m.loader = fb
	m.cur.page.Fields = []engine.Field{field}
	return m, fb
}
func TestControlEditingAndHistory(t *testing.T) {
	for _, submit := range []bool{false, true} {
		t.Run(map[bool]string{false: "fill", true: "submit"}[submit], func(t *testing.T) {
			m, fb := formModel(t, "text")
			m = run(m, m.openControl(fb.fields[0].Selector))
			if m.form == nil || m.form.text.Value() != "prefilled" {
				t.Fatal("editor did not prefill")
			}
			m.form.text.SetValue("  search words  ")
			press := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
			if submit {
				press = key("enter")
				fb.after.URL = "https://example.com/results"
			}
			mm, cmd := m.Update(press)
			m = run(mm.(Model), cmd)
			if got := fb.filled[fb.fields[0].Selector]; got != "  search words  " {
				t.Fatalf("typed value lost: %q", got)
			}
			if (fb.submit != "") != submit {
				t.Fatal("incorrect submit behavior")
			}
			if (len(m.back) > 0) != submit {
				t.Fatal("URL-changing action must push history; same URL must replace")
			}
		})
	}
}

func TestControlClientSideNavigationStatus(t *testing.T) {
	m, fb := formModel(t, "button")
	fb.after.URL = "https://example.com/route"
	fb.after.ClientNavigated = true
	m = run(m, m.openControl(fb.fields[0].Selector))
	if !strings.Contains(m.status, "client-side navigation captured") {
		t.Fatalf("status %q does not report the client route", m.status)
	}
}

func TestControlPasswordMaskAndError(t *testing.T) {
	m, fb := formModel(t, "password")
	m = run(m, m.openControl(fb.fields[0].Selector))
	if m.form.text.Value() != "" {
		t.Fatal("password prefilled")
	}
	m.form.text.SetValue(fakePW)
	m.refresh()
	if strings.Contains(m.View().Content, fakePW) {
		t.Fatal("password visible")
	}
	fb.fillErr = errors.New(fakePW)
	mm, cmd := m.Update(key("enter"))
	m = run(mm.(Model), cmd)
	if strings.Contains(m.status, fakePW) || strings.Contains(m.View().Content, fakePW) || m.form != nil {
		t.Fatal("password retained or disclosed")
	}
}
func TestControlRefusesCachedOrReplacedPage(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		m, fb := formModel(t, "text")
		if replaced {
			m.cur.page.Fields[0].Doc = "old-document"
		} else {
			fb.live = "https://example.com/other"
		}
		m = run(m, m.openControl(fb.fields[0].Selector))
		if m.form != nil || !m.statusErr || len(fb.filled) > 0 {
			t.Fatal("stale page accepted")
		}
	}
}
func TestControlTextareaAndSelect(t *testing.T) {
	m, fb := formModel(t, "textarea")
	m = run(m, m.openControl(fb.fields[0].Selector))
	m.form.area.SetValue("first\nsecond")
	mm, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m = run(mm.(Model), cmd)
	if fb.filled[fb.fields[0].Selector] != "first\nsecond" || fb.submit != "" {
		t.Fatal("multiline fill failed")
	}
	m, fb = formModel(t, "select")
	fb.fields[0].Options = []engine.Option{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}
	m = run(m, m.openControl(fb.fields[0].Selector))
	mm, _ = m.Update(key("down"))
	m = mm.(Model)
	mm, cmd = m.Update(key("enter"))
	m = run(mm.(Model), cmd)
	if fb.option == nil || *fb.option != "b" {
		t.Fatal("wrong option activated")
	}
}

func TestControlFillKeepsSelection(t *testing.T) {
	m, fb := formModel(t, "text")
	fb.after = page("https://example.com/login", `<p><a href="/a">a</a> <input data-bobo-id="1" name="q"> <input type="submit" data-bobo-id="2"></p>`)
	fb.after.Fields = m.cur.page.Fields
	fill := func(m Model) Model {
		m = run(m, m.openControl(fb.fields[0].Selector))
		m.form.text.SetValue("words")
		mm, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		m = mm.(Model)
		if strings.Contains(m.View().Content, "form action") || strings.Contains(m.View().Content, "loading") {
			t.Errorf("ctrl+s status reads like a load or submit:\n%s", m.View().Content)
		}
		return run(m, cmd)
	}
	m = fill(m) // now the page shows the control as [2]
	m.selected = 2
	m.refresh()
	m = fill(m)
	if m.selected != 2 {
		t.Errorf("selection %d after ctrl+s, want 2", m.selected)
	}
	if fb.submit != "" {
		t.Error("ctrl+s submitted the form")
	}
	if !strings.Contains(m.status, "not submitted") {
		t.Errorf("status %q does not say the form was not submitted", m.status)
	}
}
