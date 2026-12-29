package ui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/images"
	"github.com/AriT93/bobo/internal/render"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/AriT93/bobo/internal/docs"
	bkitty "github.com/AriT93/bobo/internal/kitty"
	"github.com/AriT93/bobo/internal/reader"
	"net/url"
)

func dataPNG(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestPaletteHidesAndRestoresCachedImages(t *testing.T) {
	e := &imgEntry{id: 5, cols: 2, rows: 1, done: true, img: &images.Image{PNG: []byte("cached png"), W: 24, H: 24}}
	s := &imageState{active: true, cellW: 8, cellH: 16, cache: map[[32]byte]*imgEntry{imageCacheKey(0, "https://example.test/image.png"): e}, pages: map[uint64]string{0: "https://example.test/page"}, next: 5}
	s.owner[5] = e
	s.hide()
	if e.id != 0 || e.img == nil || !strings.Contains(s.take(), bkitty.Delete(5)) {
		t.Fatal("palette hide discarded the cached image or left its placement visible")
	}
	lines, ok := s.fn(4, "https://example.test/page")("https://example.test/image.png", 10)
	if !ok || len(lines) == 0 || e.id == 0 || !strings.Contains(s.take(), "a=t") {
		t.Fatalf("cached image was not transmitted again: lines=%v id=%d", lines, e.id)
	}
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

func TestImagesExcludedOnLinuxConsole(t *testing.T) {
	// kmscon and the Linux VT answer no graphics query, so auto mode must not
	// send one: no session means no probe bytes and alt text only.
	for _, k := range []string{"TMUX", "ZELLIJ", "STY", "TERM_PROGRAM", "KONSOLE_VERSION"} {
		t.Setenv(k, "") // only TERM may explain the exclusion
	}
	t.Setenv("TERM", "linux")
	if s := newImageState(ImagesAuto, nil); s != nil {
		t.Error("auto mode should be off on the Linux console")
	}
	if s := newImageState(ImagesOn, nil); s == nil || !s.on() {
		t.Error("on mode should force images on the Linux console")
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
	return &entry{url: url, page: &engine.Page{URL: url, HTML: html}, parsed: p, mode: reader.Page}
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

func TestImageCacheByteEviction(t *testing.T) {
	s := newImageState(ImagesOn, nil)
	refs := []render.ImageRef{{URL: "one"}, {URL: "two"}, {URL: "three"}}
	s.fetches(refs, "https://page.test", 100)
	for i, ref := range refs {
		e := s.cache[sha256.Sum256([]byte(ref.URL))]
		if !s.loaded(imageMsg{url: ref.URL, entry: e, img: &images.Image{PNG: make([]byte, maxImageCacheBytes/2), W: 24, H: 24}}) {
			t.Fatal("load failed")
		}
		if i == 0 {
			s.assign(e)
		}
		if s.bytes > maxImageCacheBytes {
			t.Fatalf("cache has %d bytes", s.bytes)
		}
	}
	first := s.cache[sha256.Sum256([]byte("one"))]
	if first.img != nil || first.id != 0 || s.owner[1] != nil {
		t.Fatal("eviction retained image or terminal ownership")
	}
	if !strings.Contains(s.take(), "a=d,d=I") {
		t.Fatal("terminal image was not deleted")
	}
	if cmd := s.fetches(refs, "https://page.test", 100); cmd != nil {
		t.Fatal("eviction caused repeated downloads")
	}
	s.deleteAll()
	if s.bytes != 0 || len(s.cache) != 0 || s.on() {
		t.Fatal("quit retained images")
	}
	if s.fetches(refs, "https://page.test", 100) != nil {
		t.Fatal("quit restarted downloads")
	}
}

func TestImageCachePageBoundAndStaleResults(t *testing.T) {
	s := newImageState(ImagesOn, nil)
	for page := 0; page < 100; page++ {
		refs := make([]render.ImageRef, maxImagesPerPage+10)
		for i := range refs {
			refs[i].URL = fmt.Sprintf("image-%d", i)
		}
		s.fetches(refs, fmt.Sprintf("page-%d", page), 100)
		if len(s.cache) != maxImagesPerPage {
			t.Fatalf("cache entries: %d", len(s.cache))
		}
		old := s.cache[sha256.Sum256([]byte(refs[0].URL))]
		s.loaded(imageMsg{url: refs[0].URL, entry: old, img: &images.Image{PNG: []byte("png"), W: 24, H: 24}})
		// The renderer must clear old images before a different page can use them.
		if _, ok := s.fn(40, "next-page")(refs[0].URL, 80); ok {
			t.Fatal("new page reused old image")
		}
		s.fetches(refs, "next-page", 100)
		if s.loaded(imageMsg{url: refs[0].URL, entry: old, img: &images.Image{PNG: []byte("stale")}}) {
			t.Fatal("stale result accepted")
		}
		if s.bytes != 0 {
			t.Fatal("stale bytes retained")
		}
	}
}

func TestObsoleteQueuedImagesCanceled(t *testing.T) {
	s := newImageState(ImagesOn, nil)
	// Occupy every worker. A canceled queued command must return without
	// waiting for a slot, and without decoding its otherwise valid image.
	for i := 0; i < cap(s.sem); i++ {
		s.sem <- struct{}{}
	}
	cmd := s.fetches([]render.ImageRef{{URL: dataPNG(t, 24, 24)}}, "old-page", 100)
	s.fetches(nil, "new-page", 100)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case result := <-done:
		msg, ok := result.(imageMsg)
		if !ok || !errors.Is(msg.err, context.Canceled) || msg.img != nil {
			t.Fatalf("unexpected canceled result: %#v", result)
		}
		if s.loaded(msg) || len(s.cache) != 0 {
			t.Fatal("late result recreated evicted entry")
		}
	case <-time.After(time.Second):
		t.Fatal("obsolete command is still queued")
	}
}

func TestImageViewerResizeAndFallback(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1600, 1200))); err != nil {
		t.Fatal(err)
	}
	u := &url.URL{Scheme: "file", Path: "/photo.png"}
	html, info, err := docs.Load(docs.Image, buf.Bytes(), u)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []ImageMode{ImagesOff, ImagesOn} {
		m := newImageModel(t, mode, "<p>start</p>")
		parsed, err := reader.ParseDocument(html, u.String(), info.Meta.Title, info)
		if err != nil {
			t.Fatal(err)
		}
		e := &entry{url: u.String(), page: &engine.Page{URL: u.String(), Doc: info, HTML: html}, parsed: parsed, mode: reader.Reader}
		model, cmd := m.Update(loadedMsg{seq: m.seq, entry: e})
		m, _ = runAll(model.(Model), cmd)
		if mode == ImagesOff {
			if !strings.Contains(strings.Join(m.cur.res.Plain, " "), "x to open externally") {
				t.Fatal(m.cur.res.Plain)
			}
			continue
		}
		m.img.cellW, m.img.cellH = 8, 16
		for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 15}, {Width: 50, Height: 40}} {
			model, cmd = m.Update(size)
			m, raw := runAll(model.(Model), cmd)
			if strings.Contains(strings.Join(raw, ""), "a=t,t=d") {
				t.Fatal("retransmitted on resize")
			}
			cached := m.img.cache[imageCacheKey(m.currentTabID(), u.String())]
			if cached == nil || cached.cols > size.Width || cached.rows > m.vp.Height()-1 || len(m.cur.res.Lines) > m.vp.Height() || !strings.ContainsRune(strings.Join(m.cur.res.Lines, ""), bkitty.Placeholder) {
				t.Fatal(cached, len(m.cur.res.Lines), m.vp.Height())
			}
			rows := 0
			for _, l := range m.cur.res.Lines {
				if strings.ContainsRune(l, bkitty.Placeholder) {
					rows++
				}
			}
			if rows != cached.rows {
				t.Fatalf("%d placeholder rows, want %d", rows, cached.rows)
			}
			if size.Width == 50 && cached.cols != 50 {
				t.Fatal(cached.cols)
			}
		}
	}
}
