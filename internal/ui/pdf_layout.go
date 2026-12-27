package ui

import (
	"net/url"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/engine"
)

type pdfToggle struct {
	frac   float64 // scroll position as a fraction of the document
	status string
}

// togglePDFLayout switches PDFs between reflowed text and kept columns and
// reloads the current PDF at about the same place.
func (m *Model) togglePDFLayout() tea.Cmd {
	local := false
	if u, err := url.Parse(m.cur.url); err == nil && u.Scheme == "file" {
		local = true
	}
	if !local && m.cfg.Cache.Offline {
		m.setStatus("switching the PDF layout reloads the page; unavailable in offline mode", true)
		return nil
	}
	layout, ok := optional[engine.PDFLayout](m.loader)
	if _, session := m.loader.(SessionLoader); session && !ok && !local {
		m.setStatus(lacks(m.loader, "switching the PDF layout", "no browser session"), true)
		return nil
	}
	on := !m.cfg.Documents.PDFLayout
	m.cfg.Documents.PDFLayout = on
	if ok {
		layout.SetPDFLayout(on)
	}
	status := "PDF layout: text reflowed"
	if on {
		status = "PDF layout: columns and tables kept"
	}
	m.pdfToggle = &pdfToggle{frac: m.vp.ScrollPercent(), status: status}
	return m.load(m.cur.url, true)
}
