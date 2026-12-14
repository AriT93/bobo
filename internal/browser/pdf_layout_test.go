package browser

import (
	"testing"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func TestSetPDFLayoutOverridesStartupOption(t *testing.T) {
	tool := "pdftotext"
	b := &Browser{documents: docs.Options{PDFLayout: true, PDFToText: &tool}}
	b.pdfLayout.Store(true)
	b.SetPDFLayout(false)
	if o := b.docOptions(); o.PDFLayout || o.PDFToText != &tool {
		t.Fatalf("options after SetPDFLayout(false): %+v", o)
	}
	b.SetPDFLayout(true)
	if !b.docOptions().PDFLayout {
		t.Fatal("SetPDFLayout(true) not applied")
	}
}
