package pdf

import (
	"context"
	"io"
	"net/url"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func init() {
	docs.RegisterStream(docs.PDF, func(ctx context.Context, input io.Reader, _ *url.URL, opts docs.Options) (string, docs.Meta, error) {
		doc, err := Convert(ctx, input, Options{
			Layout: opts.PDFLayout,
			Pages:  PageRange{First: opts.FirstPage, Last: opts.LastPage},
			ToText: opts.PDFToText,
		})
		return doc.HTML, docs.Meta{Title: doc.Title, Byline: doc.Author, Pages: doc.Pages}, err
	})
}
