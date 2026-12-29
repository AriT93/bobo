package ui

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/images"
	"github.com/AriT93/bobo/internal/kitty"
	"github.com/AriT93/bobo/internal/render"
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

const maxImageCacheBytes = 32 << 20

type imageMsg struct {
	tabID uint64
	entry *imgEntry
	url   string
	img   *images.Image
	err   error
}

type imgEntry struct {
	picture    *images.Picture
	tabID      uint64
	cancel     context.CancelFunc
	used       uint64
	img        *images.Image
	done       bool
	id         uint32 // 0 when not in the terminal
	cols, rows int    // current virtual placement size
}

// imageState is shared by Model copies (it is a pointer) because Bubble
// Tea passes the model by value.
type imageState struct {
	closed  bool
	active  bool // terminal confirmed (or assumed) to support placeholders
	probing bool
	fetcher *images.Fetcher
	cellW   int
	cellH   int
	cache   map[[32]byte]*imgEntry
	pages   map[uint64]string
	tabID   uint64
	bytes   int
	clock   uint64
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
		cache:   map[[32]byte]*imgEntry{},
		pages:   map[uint64]string{},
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

func (s *imageState) on() bool { return s != nil && s.active && !s.closed }

func (s *imageState) setTabID(id uint64) {
	if s != nil {
		s.tabID = id
	}
}

func imageCacheKey(tabID uint64, rawURL string) [32]byte {
	if tabID == 0 {
		return sha256.Sum256([]byte(rawURL))
	}
	b := make([]byte, 8+len(rawURL))
	binary.BigEndian.PutUint64(b, tabID)
	copy(b[8:], rawURL)
	return sha256.Sum256(b)
}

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
func (s *imageState) fn(maxRows int, page string) render.ImageFunc {
	tabID := s.tabID
	s.beginPage(tabID, page)
	return func(url string, maxCols int) ([]string, bool) {
		e := s.cache[imageCacheKey(tabID, url)]
		if e == nil || !e.done || e.img == nil {
			return nil, false
		}
		s.clock++
		e.used = s.clock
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
	return s.fetchesForTab(refs, referer, maxPx, 0, nil, *s.fetcher)
}

func (m Model) fetchImages(e *entry, tabID uint64) tea.Cmd {
	f := *m.img.fetcher
	if f.Rasterize == nil {
		loader, start := m.rootLoader, m.cfg.StartLoader
		f.Rasterize = func(ctx context.Context, data []byte) ([]byte, error) {
			active := loader
			if active == nil && start != nil {
				var err error
				active, err = start()
				if err != nil {
					return nil, err
				}
			}
			if r, ok := optional[engine.SVGRasterizer](active); ok {
				return r.RasterizeSVG(ctx, data)
			}
			return nil, errors.New("SVG rasterizer unavailable")
		}
	}
	refs := e.res.Images
	picture := e.page.Doc.Meta.Picture
	if e.page.Doc.Kind == docs.Image && picture == nil {
		refs = nil
	}
	return m.img.fetchesForTab(refs, e.url, max(m.textWidth(), m.width)*m.img.cellW, tabID, picture, f)
}

func (s *imageState) fetchesForTab(refs []render.ImageRef, referer string, maxPx int, tabID uint64, picture *images.Picture, f images.Fetcher) tea.Cmd {
	if !s.on() {
		return nil
	}

	s.beginPage(tabID, referer)
	wanted := make(map[[32]byte]bool)
	for i, ref := range refs {
		if i >= maxImagesPerPage {
			break
		}
		wanted[imageCacheKey(tabID, ref.URL)] = true
	}
	for key, e := range s.cache {
		if e.tabID == tabID && !wanted[key] {
			s.release(e)
			delete(s.cache, key)
		}
	}
	var cmds []tea.Cmd
	for i, ref := range refs {
		if i >= maxImagesPerPage {
			break
		}
		key := imageCacheKey(tabID, ref.URL)
		if old, ok := s.cache[key]; ok {
			if old.picture == picture {
				continue
			}
			s.release(old)
		}
		ctx, cancel := context.WithCancel(context.Background())
		e := &imgEntry{tabID: tabID, cancel: cancel, picture: picture}
		s.cache[key] = e
		url, sem := ref.URL, s.sem
		cmds = append(cmds, func() tea.Msg {
			defer cancel()
			select {
			case <-ctx.Done():
				return imageMsg{tabID: tabID, url: url, entry: e, err: ctx.Err()}
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			// Cancellation and a semaphore slot can become ready together.
			if err := ctx.Err(); err != nil {
				return imageMsg{tabID: tabID, url: url, entry: e, err: err}
			}
			var img *images.Image
			var err error
			if picture != nil {
				img, err = f.Display(ctx, *picture)
			} else {
				img, err = f.Get(ctx, url, referer, maxPx)
			}
			return imageMsg{tabID: tabID, url: url, entry: e, img: img, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// loaded records a finished download and reports whether it succeeded.
func (s *imageState) loaded(msg imageMsg) bool {
	e := s.cache[imageCacheKey(msg.tabID, msg.url)]
	if e == nil || e != msg.entry || e.done {
		return false
	}
	e.done = true
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if msg.err != nil || msg.img == nil || len(msg.img.PNG) > maxImageCacheBytes {
		return false
	}
	for s.bytes+len(msg.img.PNG) > maxImageCacheBytes {
		var oldest *imgEntry
		for _, candidate := range s.cache {
			if candidate.img != nil && (oldest == nil || candidate.used < oldest.used) {
				oldest = candidate
			}
		}
		if oldest == nil {
			return false
		}
		// Keep a small completed entry so eviction does not trigger a download
		// loop on each UI update. It is removed when this page leaves the cache.
		s.release(oldest)
	}
	e.img = msg.img
	s.bytes += len(e.img.PNG)
	s.clock++
	e.used = s.clock
	return true
}

// deleteAll cancels downloads and frees images when the session exits.
func (s *imageState) deleteAll() {
	if s == nil {
		return
	}

	s.closed = true
	s.clearCache()
}

// hide removes terminal placements while retaining decoded image data so the
// page can transmit its images again when an overlay closes.
func (s *imageState) hide() {
	if s == nil {
		return
	}
	for _, e := range s.cache {
		if e.id == 0 {
			continue
		}
		s.out.WriteString(kitty.Delete(e.id))
		s.owner[e.id] = nil
		e.id, e.cols, e.rows = 0, 0, 0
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

// beginPage also separates local-file cache entries from remote documents.
func (s *imageState) beginPage(tabID uint64, page string) {
	if s.pages[tabID] == page {
		return
	}
	s.pages[tabID] = page
	for key, e := range s.cache {
		if e.tabID == tabID {
			s.release(e)
			delete(s.cache, key)
		}
	}
}

func (s *imageState) release(e *imgEntry) {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if e.img != nil {
		s.bytes -= len(e.img.PNG)
		e.img = nil
	}
	if e.id != 0 {
		s.out.WriteString(kitty.Delete(e.id))
		s.owner[e.id] = nil
		e.id = 0
	}
}

func (s *imageState) clearCache() {
	for key, e := range s.cache {
		s.release(e)
		delete(s.cache, key)
	}
}
