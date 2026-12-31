package web

import (
	"bytes"
	"context"
	"errors"
	stdimage "image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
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

type cssImageLoad struct {
	w   *Window
	doc *dom.Document
	req Request
	end func()
}

// CSS URLs are discovered by display-list construction, after layout has
// removed display:none boxes. Their requests use the ordinary image queue's
// concurrency budget and the page's image count and encoded-byte budgets.
func (w *Window) requestCSSImage(url string) {
	if w.page == nil || !w.page.opt.PaintImages || w.gone {
		return
	}
	if w.images.paint == nil {
		w.images.paint = make(map[string]bool)
	}
	if w.images.paint[url] {
		return
	}
	w.images.paint[url] = true
	req := Request{URL: url, Destination: "image", Mode: "no-cors", Credentials: "include"}
	if w.images.count >= maxImages || !w.allows(req) {
		return
	}
	w.images.count++
	l := &cssImageLoad{w: w, doc: w.doc.n, req: req}
	if w.load != nil && w.load.stage != loaded {
		l.end = w.delayLoad()
	}
	a := w.page.all
	w.images.painting++
	a.cssImageQueue = append(a.cssImageQueue, l)
	a.startImages()
}

func (a *agent) startCSSImages() {
	for a.activeImages < parallelImages && len(a.cssImageQueue) > 0 {
		l := a.cssImageQueue[0]
		a.cssImageQueue[0] = nil
		a.cssImageQueue = a.cssImageQueue[1:]
		w := l.w
		if w.gone || w.doc.n != l.doc {
			w.images.painting--
			if l.end != nil {
				l.end()
			}
			continue
		}
		a.activeImages++
		ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
		end := w.loop.Begin()
		go func() {
			defer end()
			defer cancel()
			res, b, err := w.get(ctx, l.req, maxImageBytes)
			valid := err == nil && res != nil && res.Status != 0 && imageHeaderDimensions(b, res.ContentType).valid
			w.loop.Post(js.SourceNetwork, func() error {
				a.activeImages--
				w.images.painting--
				a.startImages()
				if l.end != nil {
					defer l.end()
				}
				if !w.gone && w.doc.n == l.doc && w.images.paint[l.req.URL] && valid && int64(len(b)) <= 64<<20-w.paintBytesUsed {
					if w.paintBytes == nil {
						w.paintBytes = make(map[string]paintEncoded)
					}
					if _, ok := w.paintBytes[l.req.URL]; !ok {
						w.paintBytes[l.req.URL] = paintEncoded{data: b, mime: res.ContentType}
						w.paintBytesUsed += int64(len(b))
						w.loop.RequestRender() // the layout stays
					}
				}
				return nil
			})
		}()
	}
}

// paintImage returns the picture for a url() of a style, or with an empty url
// that of the img element el. Only the former is requested here.
func (w *Window) paintImage(url string, el *dom.Node) (layout.Picture, bool) {
	style := url != ""
	if !style && el != nil {
		n, ok := el.Wrapper.(*node)
		if !ok || n.image == nil || !n.image.done || n.image.broken {
			return nil, false
		}
		url = n.image.url
	}
	if url == "" {
		return nil, false
	}
	if style && el != nil {
		if u, err := w.resolve(el.Document(), url); err == nil {
			url = u.Href()
		} else {
			return nil, false
		}
	}
	if p, ok := w.paintCache[url]; ok {
		return p, p != nil
	}
	encoded, ok := w.paintBytes[url]
	if !ok {
		if style {
			w.requestCSSImage(url)
		}
		return nil, false
	}
	p, ok := decodePaintImage(encoded.data, encoded.mime, &w.paintUsed)
	if w.paintCache == nil {
		w.paintCache = make(map[string]*paintPicture)
	}
	w.paintCache[url] = p
	return p, ok
}

// PaintPending reports whether pictures that DisplayList asked for are still
// on their way.
func (p *Page) PaintPending() bool { return p.w.images.painting > 0 }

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
