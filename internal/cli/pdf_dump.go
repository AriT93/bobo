package cli

import (
	"fmt"

	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/pdf"
)

func pdfOptions(layout bool, pages *string, extractor *string) (docs.Options, error) {
	opts := docs.Options{PDFLayout: layout, PDFToText: extractor}
	if pages != nil {
		r, err := pdf.ParsePageRange(*pages)
		if err != nil {
			return opts, cliError{2, fmt.Errorf("-pages: %w", err)}
		}
		opts.FirstPage, opts.LastPage = r.First, r.Last
	}
	return opts, nil
}
