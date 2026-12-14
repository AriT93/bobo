package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

func pdfEntry(t *testing.T, addr string, paragraphs int) *entry {
	t.Helper()
	var b strings.Builder
	for i := 0; i < paragraphs; i++ {
		b.WriteString("<p>paragraph</p>")
	}
	info := docs.Info{Kind: docs.PDF, Meta: docs.Meta{Pages: 1}}
	parsed, err := reader.ParseDocument(b.String(), addr, "Book", info)
	if err != nil {
		t.Fatal(err)
	}
	return &entry{url: addr, page: &browser.Page{URL: addr, Title: "Book", HTML: b.String(), Doc: info}, parsed: parsed}
}

func TestRTogglesPDFLayoutAndKeepsPosition(t *testing.T) {
	m := New(Config{Loader: &fakeBrowser{}})
	resized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = resized.(Model)
	const addr = "file:///book.pdf"
	m.show(pdfEntry(t, addr, 40), 0)
	m.vp.SetYOffset(m.vp.TotalLineCount() / 2)
	before := m.vp.ScrollPercent()

	m, cmd := press(m, "r")
	if cmd == nil || !m.cfg.Documents.PDFLayout || m.pdfToggle == nil {
		t.Fatalf("r on a PDF: cmd=%v layout=%v toggle=%v status=%q", cmd != nil, m.cfg.Documents.PDFLayout, m.pdfToggle, m.status)
	}
	// The relaid-out PDF is twice as long; the reader stays at the same fraction.
	mm, _ := m.Update(loadedMsg{seq: m.seq, reload: true, entry: pdfEntry(t, addr, 80)})
	m = mm.(Model)
	if m.pdfToggle != nil || m.status != "PDF layout: columns and tables kept" {
		t.Fatalf("after reload: toggle=%v status=%q", m.pdfToggle, m.status)
	}
	if got := m.vp.ScrollPercent(); got < before-0.05 || got > before+0.05 {
		t.Fatalf("position %.2f, want about %.2f", got, before)
	}
	if len(m.back) != 0 {
		t.Fatalf("layout switch added history: %d entries", len(m.back))
	}

	m, cmd = press(m, "r")
	if cmd == nil || m.cfg.Documents.PDFLayout {
		t.Fatalf("second r did not switch back: layout=%v", m.cfg.Documents.PDFLayout)
	}
}

func TestRTogglePDFLayoutOfflineRemote(t *testing.T) {
	m := New(Config{Loader: &fakeBrowser{}})
	resized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = resized.(Model)
	m.cfg.Cache.Offline = true
	m.show(pdfEntry(t, "https://example.com/book.pdf", 5), 0)
	m, cmd := press(m, "r")
	if cmd != nil || m.cfg.Documents.PDFLayout || !strings.Contains(m.status, "offline") {
		t.Fatalf("offline remote PDF: cmd=%v layout=%v status=%q", cmd != nil, m.cfg.Documents.PDFLayout, m.status)
	}
}
