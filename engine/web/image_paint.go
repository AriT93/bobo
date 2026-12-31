package web

import (
	"bytes"
	"errors"
	stdimage "image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/layout"
	"golang.org/x/image/webp"
)

// paintPicture owns a bounded, premultiplied image for a display list.
type paintPicture struct{ pix *stdimage.RGBA }
type PaintPicture = paintPicture

// DecodePaintImage decodes a bounded image for a page or local preview. used
// tracks the total decoded pixel bytes for that page.
func DecodePaintImage(data []byte, mime string, used *int64) (*PaintPicture, bool) {
	return decodePaintImage(data, mime, used)
}

func (p *paintPicture) NaturalSize() (float64, float64) {
	b := p.pix.Bounds()
	return float64(b.Dx()), float64(b.Dy())
}
func (p *paintPicture) RGBA() *stdimage.RGBA { return p.pix }

// decodePaintImage checks the header before any pixel allocation and charges
// the decoded page budget only for a successful image.
func decodePaintImage(data []byte, mime string, used *int64) (*paintPicture, bool) {
	if used == nil || *used < 0 || *used > 64<<20 || len(data) == 0 || len(data) > maxImageBytes {
		return nil, false
	}
	d := imageHeaderDimensions(data, mime)
	if !d.valid || d.width < 1 || d.height < 1 || int64(d.width)*int64(d.height) > 16<<20 {
		return nil, false
	}
	size := int64(d.width) * int64(d.height) * 4
	if size > 64<<20-*used {
		return nil, false
	}
	var decoded stdimage.Image
	var err error
	r := bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		decoded, err = png.Decode(r)
	case bytes.HasPrefix(data, []byte("\xff\xd8")):
		decoded, err = jpeg.Decode(r)
	case bytes.HasPrefix(data, []byte("GIF")):
		decoded, err = gif.Decode(r)
	case bytes.HasPrefix(data, []byte("RIFF")):
		decoded, err = webp.Decode(r)
	default:
		return nil, false
	}
	if err != nil || decoded == nil || decoded.Bounds().Dx() != d.width || decoded.Bounds().Dy() != d.height {
		return nil, false
	}
	pix := stdimage.NewRGBA(stdimage.Rect(0, 0, d.width, d.height))
	draw.Draw(pix, pix.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	*used += size
	return &paintPicture{pix}, true
}

type paintEncoded struct {
	data []byte
	mime string
}

// paintImage uses only bytes captured by the page's ordinary image requests.
func (w *Window) paintImage(url string, el *dom.Node) (layout.Picture, bool) {
	if url == "" && el != nil {
		n, ok := el.Wrapper.(*node)
		if !ok || n.image == nil || !n.image.done || n.image.broken {
			return nil, false
		}
		url = n.image.url
	}
	if url == "" {
		return nil, false
	}
	if p, ok := w.paintCache[url]; ok {
		return p, p != nil
	}
	encoded, ok := w.paintBytes[url]
	if !ok {
		return nil, false
	}
	p, ok := decodePaintImage(encoded.data, encoded.mime, &w.paintUsed)
	if w.paintCache == nil {
		w.paintCache = make(map[string]*paintPicture)
	}
	w.paintCache[url] = p
	return p, ok
}

// DisplayList asks the configured rendered layout for paint commands. Decoded
// pictures are cached on this page and released with its window.
func (p *Page) DisplayList() ([]layout.DisplayItem, error) {
	p.w.view()
	v, ok := p.w.layout.Layout.(interface {
		DisplayList() ([]layout.DisplayItem, error)
	})
	if !ok {
		return nil, errors.New("web: page has no rendered layout")
	}
	return v.DisplayList()
}
