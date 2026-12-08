package ui

import (
	"net/url"

	tea "charm.land/bubbletea/v2"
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
	on := !m.cfg.Documents.PDFLayout
	m.cfg.Documents.PDFLayout = on
	if bl, ok := m.loader.(BrowserLoader); ok && bl.B != nil {
		bl.B.SetPDFLayout(on)
	}
	status := "PDF layout: text reflowed"
	if on {
		status = "PDF layout: columns and tables kept"
	}
	m.pdfToggle = &pdfToggle{frac: m.vp.ScrollPercent(), status: status}
	return m.load(m.cur.url, true)
}
