package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"git.turetzky.org/bobo/bobo/internal/kitty"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/render"
)

func TestReadingWidthKeys(t *testing.T) {
	m := New(Config{MaxWidth: 76, Mode: reader.Page, Images: ImagesOff})
	m = resizeReadingModel(m, 100)
	var body strings.Builder
	for i := range 80 {
		fmt.Fprintf(&body, "<p>Section %02d has a paragraph of text that wraps at different widths and ends here.</p>", i)
	}
	m = showReadingHTML(t, m, body.String())
	for i, line := range m.cur.res.Plain {
		if strings.HasPrefix(line, "Section 22") {
			m.vp.SetYOffset(i + m.headerLines())
			break
		}
	}

	for _, step := range []struct {
		key      string
		width    int
		centered bool
	}{{"-", 72, false}, {"+", 76, false}, {"+", 80, false}, {"=", 76, false}, {"c", 76, false}, {"c", 76, false}} {
		m, _ = press(m, "v")
		if !m.visual.active {
			t.Fatal("visual mode did not start")
		}
		m, _ = press(m, step.key)
		if step.key == "c" {
			if m.textWidth() != step.width || m.centered != step.centered || !m.visual.active || strings.Contains(m.status, "nothing selected") {
				t.Fatalf("after cursor c: width %d centered %v visual %v status %q", m.textWidth(), m.centered, m.visual.active, m.status)
			}
			m, _ = press(m, "esc")
			continue
		}
		if m.textWidth() != step.width || m.centered != step.centered || m.visual.active || m.status != fmt.Sprintf("width %d", step.width) {
			t.Fatalf("after %q: width %d, centered %v, visual %v, status %q", step.key, m.textWidth(), m.centered, m.visual.active, m.status)
		}
		if got := m.cur.res.Plain[m.vp.YOffset()-m.headerLines()]; !strings.HasPrefix(got, "Section 22") {
			t.Fatalf("after %q, top line is %q", step.key, got)
		}
	}

	for range 20 {
		m, _ = press(m, "-")
	}
	if got := m.textWidth(); got != 40 {
		t.Fatalf("lower limit = %d", got)
	}
	for range 20 {
		m, _ = press(m, "+")
	}
	if got := m.textWidth(); got != 100 {
		t.Fatalf("upper limit = %d", got)
	}
	m = resizeReadingModel(m, 31)
	m, _ = press(m, "=")
	if got := m.textWidth(); got != 31 {
		t.Fatalf("narrow pane width = %d", got)
	}
	m = resizeReadingModel(m, 100)
	if got := m.textWidth(); got != 76 {
		t.Fatalf("restored pane width = %d", got)
	}
}

func TestCenteredReadingRender(t *testing.T) {
	const body = `<ul><li><a href="/example">日本語</a> text</li></ul>
<table><tr><th>名前</th><th>Value</th></tr><tr><td>漢字</td><td>` + "abcdefghijklmnopqrstuvwxyz0123456789" + `</td></tr></table>
<img src="https://example.test/image.png" alt="picture">`
	for _, width := range []int{40, 52, 76} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := New(Config{MaxWidth: width, Center: true, Mode: reader.Page, Images: ImagesOff})
			m = showReadingHTML(t, resizeReadingModel(m, 100), body)
			pad := strings.Repeat(" ", (100-width)/2)
			link := m.cur.res.Links[0]
			m.selected, m.matchLine, m.findTerm = link.N, link.Line, "日本語"
			m.startVisual(false)
			m.refresh()
			marker := styleSel.Render(render.RefMarker(link.N))
			view := m.View().Content
			if !strings.Contains(view, marker) {
				t.Fatal("find or visual styling removed selected link marker")
			}
			if !strings.Contains(view, styleMatch.Render("日本語")) {
				t.Fatal("CJK find match missing")
			}

			m.cur.res = m.cur.parsed.RenderView(reader.Page, width, 100-len(pad), func(_ string, cols int) ([]string, bool) {
				if cols != width {
					t.Errorf("image width = %d, want %d", cols, width)
				}
				return kitty.Lines(1, 4, 1), true
			}, m.profile)
			m.refresh()
			view = ansi.Strip(m.View().Content)
			for _, want := range []string{"• 日本語[1] text", "名前 │ Value", "漢字 │ abcdefghijklmnopqrstuvwxyz0123456789", string(kitty.Placeholder)} {
				if !strings.Contains(view, "\n"+pad+want) {
					t.Errorf("missing %q at column %d in %q", want, len(pad), view)
				}
			}
		})
	}
}

func resizeReadingModel(m Model, width int) Model {
	mm, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	return mm.(Model)
}

func showReadingHTML(t *testing.T, m Model, body string) Model {
	t.Helper()
	parsed, err := reader.Parse("<title>Reading</title>"+body, "https://example.test/", "")
	if err != nil {
		t.Fatal(err)
	}
	m.show(&entry{parsed: parsed, mode: reader.Page}, 0)
	return m
}

func TestWidthStatusExpires(t *testing.T) {
	m := resizeReadingModel(New(Config{Images: ImagesOff}), 100)
	m, cmd := press(m, "-")
	if cmd == nil || m.status != "width 76" {
		t.Fatalf("width update: cmd %v, status %q", cmd != nil, m.status)
	}
	old := widthStatusExpired(m.statusVersion)
	m, _ = press(m, "-")
	mm, _ := m.Update(old)
	m = mm.(Model)
	if m.status != "width 72" {
		t.Fatalf("stale timer changed status to %q", m.status)
	}
	mm, _ = m.Update(widthStatusExpired(m.statusVersion))
	if got := mm.(Model).status; got != "" {
		t.Fatalf("current timer left status %q", got)
	}
}

func TestCenteredTableClipsAtPaneEdge(t *testing.T) {
	m := resizeReadingModel(New(Config{MaxWidth: 40, Center: true, Images: ImagesOff}), 65)
	cells := strings.Repeat("<th>name</th>", 12)
	m = showReadingHTML(t, m, "<table><tr>"+cells+"</tr><tr>"+strings.ReplaceAll(strings.ReplaceAll(cells, "th>", "td>"), "name", "1234")+"</tr></table>")
	pad := strings.Repeat(" ", 12)
	view := ansi.Strip(m.View().Content)
	for _, row := range []string{"name │ name", "─────┼─────", "1234 │ 1234"} {
		if !strings.Contains(view, "\n"+pad+row) {
			t.Errorf("missing aligned row %q in %q", row, view)
		}
	}
}

func TestNarrowingKeepsTopLine(t *testing.T) {
	m := New(Config{MaxWidth: 96, Mode: reader.Page, Images: ImagesOff})
	m = resizeReadingModel(m, 100)
	var body strings.Builder
	for i := range 60 {
		fmt.Fprintf(&body, "<p>Section %02d. %s</p>", i, strings.Repeat("The same sentence comes back in every section of this long page. ", 5))
	}
	m = showReadingHTML(t, m, body.String())
	top := -1
	for i, line := range m.cur.res.Plain {
		if strings.HasPrefix(line, "Section 36") {
			top = i + 2 // inside the paragraph
			break
		}
	}
	m.vp.SetYOffset(top + m.headerLines())
	want := m.cur.res.Plain[top]
	section := func() string {
		for i := m.vp.YOffset() - m.headerLines(); i >= 0; i-- {
			if l := m.cur.res.Plain[i]; strings.HasPrefix(l, "Section ") {
				return l[:10]
			}
		}
		return ""
	}
	for range 5 {
		m, _ = press(m, "-")
		if got := section(); got != "Section 36" {
			t.Fatalf("width %d: top line is in %q, want Section 36", m.textWidth(), got)
		}
	}
	for range 5 {
		m, _ = press(m, "+")
	}
	if got := m.cur.res.Plain[m.vp.YOffset()-m.headerLines()]; got != want {
		t.Errorf("after - x5 and + x5 the top line is\n%q\nwant\n%q", got, want)
	}
}
