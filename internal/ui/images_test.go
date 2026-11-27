package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"

	"git.turetzky.org/ari/bobo/internal/browser"
	bkitty "git.turetzky.org/ari/bobo/internal/kitty"
	"git.turetzky.org/ari/bobo/internal/reader"
)

func dataPNG(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func newImageModel(t *testing.T, mode ImageMode, html string) Model {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("ZELLIJ", "")
	t.Setenv("STY", "")
	t.Setenv("TERM_PROGRAM", "test")
	t.Setenv("KONSOLE_VERSION", "")
	fb := &fakeBrowser{}
	m := New(Config{Loader: fb, Images: mode})
	var mm tea.Model = m
	mm, _ = mm.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	parsedEntry(t, &m, html)
	return m
}

// parsedEntry shows html as the current page without a browser.
func parsedEntry(t *testing.T, m *Model, html string) {
	t.Helper()
	mm, cmd := m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://ex.test/", html)})
	*m, _ = runAll(mm.(Model), cmd)
}

func runAll(m Model, cmd tea.Cmd) (Model, []string) {
	var raws []string
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tea.RawMsg:
			raws = append(raws, msg.Msg.(string))
		case nil:
		default:
			if s := sequenceCmds(msg); s != nil {
				queue = append(queue, s...)
				continue
			}
			var mm tea.Model
			mm, c = m.Update(msg)
			m = mm.(Model)
			queue = append(queue, c)
		}
	}
	return m, raws
}

func TestImagesProbeAndRender(t *testing.T) {
	html := `<html><body><p>hi</p><img src="` + dataPNG(t, 160, 80) + `" alt="pic"></body></html>`
	m := newImageModel(t, ImagesAuto, html)
	if m.img == nil || !m.img.probing || m.img.on() {
		t.Fatalf("auto mode should be probing: %+v", m.img)
	}
	// Before the probe answers, alt text shows.
	if !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "[img: pic]") {
		t.Fatal("alt text missing before probe")
	}
	mm, cmd1 := m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: bkitty.QueryID}, Payload: []byte("OK")})
	m = mm.(Model)
	mm, cmd2 := m.Update(uv.PrimaryDeviceAttributesEvent{62})
	m = mm.(Model)
	if !m.img.on() {
		t.Fatal("probe reply did not enable images")
	}
	m, raws := runAll(m, tea.Batch(cmd1, cmd2))
	joined := strings.Join(m.cur.res.Lines, "\n")
	if !strings.ContainsRune(joined, bkitty.Placeholder) {
		t.Fatalf("no placeholders rendered:\n%s", joined)
	}
	if all := strings.Join(raws, ""); !strings.Contains(all, "a=t,t=d,f=100") || !strings.Contains(all, "U=1") {
		t.Errorf("image not transmitted with a virtual placement: %.80q", all)
	}
}

func TestImagesProbeWithoutGraphicsFallsBack(t *testing.T) {
	html := `<html><body><img src="` + dataPNG(t, 160, 80) + `" alt="pic"></body></html>`
	m := newImageModel(t, ImagesAuto, html)
	mm, cmd := m.Update(uv.PrimaryDeviceAttributesEvent{62}) // DA1 only: no Kitty graphics
	m = mm.(Model)
	m, raws := runAll(m, cmd)
	if m.img.on() || len(raws) != 0 {
		t.Fatalf("images enabled without graphics reply (raws=%d)", len(raws))
	}
	if !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "[img: pic]") {
		t.Error("alt text fallback missing")
	}
}

func TestImagesExcludedUnderTmux(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	if s := newImageState(ImagesAuto, nil); s != nil {
		t.Error("auto mode should be off under tmux")
	}
	if s := newImageState(ImagesOn, nil); s == nil || !s.on() {
		t.Error("on mode should force images")
	}
}

func TestQuitDeletesImages(t *testing.T) {
	html := `<html><body><img src="` + dataPNG(t, 160, 80) + `" alt="pic"></body></html>`
	m := newImageModel(t, ImagesOn, html)
	if !strings.ContainsRune(strings.Join(m.cur.res.Lines, ""), bkitty.Placeholder) {
		t.Fatal("image not shown in on mode")
	}
	mm, cmd := m.Update(key("q"))
	_, raws := runAll(mm.(Model), cmd)
	if !strings.Contains(strings.Join(raws, ""), "a=d,d=I") {
		t.Error("quit did not free images")
	}
}

func mustEntry(t *testing.T, url, html string) *entry {
	t.Helper()
	p, err := reader.Parse(html, url, "t")
	if err != nil {
		t.Fatal(err)
	}
	return &entry{url: url, page: &browser.Page{URL: url, HTML: html}, parsed: p, mode: reader.Page}
}

// sequenceCmds unwraps tea.Sequence's unexported message ([]tea.Cmd).
func sequenceCmds(msg tea.Msg) []tea.Cmd {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem() != reflect.TypeOf((tea.Cmd)(nil)) {
		return nil
	}
	out := make([]tea.Cmd, v.Len())
	for i := range out {
		out[i] = v.Index(i).Interface().(tea.Cmd)
	}
	return out
}
