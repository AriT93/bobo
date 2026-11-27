package ui

import (
	"context"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"git.turetzky.org/ari/bobo/internal/images"
	"git.turetzky.org/ari/bobo/internal/kitty"
	"git.turetzky.org/ari/bobo/internal/render"
)

// ImageMode selects inline image display.
type ImageMode int

const (
	// ImagesAuto probes the terminal for Kitty graphics and shows images
	// only when it answers; otherwise alt text is shown.
	ImagesAuto ImageMode = iota
	// ImagesOff always shows alt text.
	ImagesOff
	// ImagesOn assumes Kitty Unicode placeholder support without probing.
	ImagesOn
)

// ParseImageMode parses "auto", "on"/"kitty", or "off".
func ParseImageMode(s string) (ImageMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return ImagesAuto, true
	case "on", "kitty", "yes", "true":
		return ImagesOn, true
	case "off", "no", "none", "false":
		return ImagesOff, true
	}
	return ImagesAuto, false
}

// maxImagesPerPage bounds downloads for one page.
const maxImagesPerPage = 40

type imageMsg struct {
	url string
	img *images.Image
	err error
}

type imgEntry struct {
	img        *images.Image
	done       bool
	id         uint32 // 0 when not in the terminal
	cols, rows int    // current virtual placement size
}

// imageState is shared by Model copies (it is a pointer) because Bubble
// Tea passes the model by value.
type imageState struct {
	active  bool // terminal confirmed (or assumed) to support placeholders
	probing bool
	fetcher *images.Fetcher
	cellW   int
	cellH   int
	cache   map[string]*imgEntry
	owner   [kitty.MaxIDs + 1]*imgEntry
	next    uint32
	out     strings.Builder // escape sequences to emit after this update
	sem     chan struct{}
}

func newImageState(mode ImageMode, f *images.Fetcher) *imageState {
	if mode == ImagesOff {
		return nil
	}
	if mode == ImagesAuto {
		if excluded, _ := kitty.Excluded(os.Getenv); excluded {
			return nil
		}
	}
	if f == nil {
		f = &images.Fetcher{}
	}
	s := &imageState{
		active:  mode == ImagesOn,
		probing: mode == ImagesAuto,
		fetcher: f,
		cache:   map[string]*imgEntry{},
		sem:     make(chan struct{}, 4),
	}
	s.cellW, s.cellH = kitty.CellSize()
	if s.cellW <= 0 || s.cellH <= 0 {
		s.cellW, s.cellH = 8, 16
	}
	return s
}

// probe asks the terminal whether it speaks the Kitty graphics protocol.
// The DA1 request after it guarantees a reply even when it does not.
func (s *imageState) probe() tea.Cmd {
	if s == nil || !s.probing {
		return nil
	}
	return tea.Raw(kitty.Query() + "\x1b[c")
}

// handleTerminalReply processes probe replies. It reports whether the
// probe just finished with images enabled.
func (s *imageState) handleTerminalReply(msg tea.Msg) (enabled bool) {
	if s == nil || !s.probing {
		return false
	}
	switch e := msg.(type) {
	case uv.KittyGraphicsEvent:
		if e.Options.ID == kitty.QueryID && strings.HasPrefix(string(e.Payload), "OK") {
			s.active = true
		}
	case uv.PrimaryDeviceAttributesEvent:
		s.probing = false
		return s.active
	}
	return false
}

func (s *imageState) on() bool { return s != nil && s.active }

// assign gives e an image id, evicting the id's previous owner.
func (s *imageState) assign(e *imgEntry) uint32 {
	s.next = s.next%kitty.MaxIDs + 1
	id := s.next
	if old := s.owner[id]; old != nil && old != e {
		old.id = 0
		s.out.WriteString(kitty.Delete(id))
	}
	s.owner[id] = e
	e.id = id
	return id
}

// fn returns the renderer callback. It uploads or resizes placements as a
// side effect; the sequences are flushed after the update.
func (s *imageState) fn(maxRows int) render.ImageFunc {
	return func(url string, maxCols int) ([]string, bool) {
		e := s.cache[url]
		if e == nil || !e.done || e.img == nil {
			return nil, false
		}
		cols, rows := kitty.CellsFor(e.img.W, e.img.H, s.cellW, s.cellH, maxCols, maxRows)
		if cols == 0 {
			return nil, false
		}
		switch {
		case e.id == 0:
			id := s.assign(e)
			s.out.WriteString(kitty.Transmit(id, e.img.PNG, cols, rows))
		case cols != e.cols || rows != e.rows:
			s.out.WriteString(kitty.Place(e.id, cols, rows))
		}
		e.cols, e.rows = cols, rows
		return kitty.Lines(e.id, cols, rows), true
	}
}

// fetches starts downloads for images on the page not yet requested.
func (s *imageState) fetches(refs []render.ImageRef, referer string, maxPx int) tea.Cmd {
	if !s.on() {
		return nil
	}
	var cmds []tea.Cmd
	for i, ref := range refs {
		if i >= maxImagesPerPage {
			break
		}
		if _, ok := s.cache[ref.URL]; ok {
			continue
		}
		s.cache[ref.URL] = &imgEntry{}
		url, f, sem := ref.URL, s.fetcher, s.sem
		cmds = append(cmds, func() tea.Msg {
			sem <- struct{}{}
			defer func() { <-sem }()
			img, err := f.Get(context.Background(), url, referer, maxPx)
			return imageMsg{url: url, img: img, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// loaded records a finished download and reports whether it succeeded.
func (s *imageState) loaded(msg imageMsg) bool {
	e := s.cache[msg.url]
	if e == nil {
		e = &imgEntry{}
		s.cache[msg.url] = e
	}
	e.done = true
	e.img = msg.img
	return msg.err == nil && msg.img != nil
}

// deleteAll frees every image this session uploaded.
func (s *imageState) deleteAll() {
	if s == nil {
		return
	}
	for id, e := range s.owner {
		if e != nil && e.id != 0 {
			s.out.WriteString(kitty.Delete(uint32(id)))
		}
	}
}

// take returns and clears pending escape sequences.
func (s *imageState) take() string {
	if s == nil || s.out.Len() == 0 {
		return ""
	}
	out := s.out.String()
	s.out.Reset()
	return out
}
