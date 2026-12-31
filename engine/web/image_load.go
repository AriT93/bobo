package web

import (
	"context"
	"math"
	"time"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

const (
	maxImages       = 1000
	parallelImages  = 6
	lazyImageMargin = 1250
)

type imageLoads struct {
	count      int
	probes     int
	painting   int             // CSS images on their way
	paint      map[string]bool // attempted CSS image URLs, including failures
	pending    map[*node]*imageLoad
	lazy       map[*node]*imageLoad
	responsive map[*dom.Node]bool
}

type imageLoad struct {
	n         *node
	im        *image
	req       Request
	density   float64
	end       func()
	cancel    context.CancelFunc
	paintData []byte
	paintMIME string
}

func (w *Window) pictureChanged(p, source *dom.Node) {
	afterSource := false
	for n := p.FirstChild; n != nil; n = n.NextSibling {
		if n == source {
			afterSource = true
			continue
		}
		if afterSource && n.Is(atom.Img) {
			w.loadImageForMutation(n)
		}
	}
}

func (w *Window) pictureSourceRemoved(p, next *dom.Node) {
	for n := next; n != nil; n = n.NextSibling {
		if n.Is(atom.Img) {
			w.loadImageForMutation(n)
		}
	}
}

func (w *Window) updateImage(n *node, reason imageUpdateReason) {
	s := &w.images
	if s.pending == nil {
		s.pending = map[*node]*imageLoad{}
		s.lazy = map[*node]*imageLoad{}
		s.responsive = map[*dom.Node]bool{}
	}
	if n.image != nil && n.image.done && !n.image.broken && n.image.url != "" {
		c := selectImage(n.n, w.view().Environment())
		if c.src != "" {
			if u, err := w.resolve(n.n.Document(), c.src); err == nil && u.Href() == n.image.url && sameImageRequest(n.n, n.image) {
				if reason == imageUpdateEnvironment || reason == imageUpdateLifecycle {
					return
				}
				if c.density == n.image.density {
					im := &image{
						url: n.image.url, width: n.image.width, height: n.image.height, density: n.image.density,
						mode: n.image.mode, credentials: n.image.credentials, referrerPolicy: n.image.referrerPolicy, done: true,
					}
					n.image = im
					w.post(func() error {
						if n.image == im {
							w.fire(n.n, "load", false, false)
						}
						return nil
					})
					return
				}
			}
		}
	}
	if old := s.pending[n]; old != nil {
		if old.req.URL == "" && old.im.pending {
			// Keep one selection job for synchronous mutations.
			if old.end == nil && lower(n.attr("loading")) != "lazy" {
				old.end = w.delayLoad()
			}
			if old.end != nil && lower(n.attr("loading")) == "lazy" {
				old.end()
				old.end = nil
			}
			return
		}
		old.stop()
	}
	if (s.responsive[n.n] || len(s.responsive) < maxImages) && (n.n.HasAttributeNS("", "srcset") || n.n.Parent != nil && n.n.Parent.Is(atom.Picture)) {
		s.responsive[n.n] = true
	} else {
		delete(s.responsive, n.n)
	}
	im := &image{pending: true}
	if n.image != nil {
		im.url = n.image.url
		im.lastAutoSize, im.hasAutoSize = n.image.lastAutoSize, n.image.hasAutoSize
	}
	n.image = im
	l := &imageLoad{n: n, im: im}
	s.pending[n] = l
	if lower(n.attr("loading")) != "lazy" {
		l.end = w.delayLoad()
	}
	err := w.rl.Microtask(func() error {
		if !w.gone && s.pending[n] == l {
			l.selectSource()
		}
		return nil
	})
	if err != nil {
		l.stop()
		im.done = true
	}
}

func (l *imageLoad) stop() {
	n := l.n
	delete(n.w.images.pending, n)
	delete(n.w.images.lazy, n)
	if l.cancel != nil {
		l.cancel()
	}
	if l.end != nil {
		l.end()
	}
	l.im.broken = true
	l.im.settle()
}

func (im *image) settle() {
	im.pending = false
	for _, p := range im.decodes {
		if im.broken {
			p.Reject(idl.NewDOMException("EncodingError", "the image could not be decoded"))
		} else {
			p.Resolve(idl.Undefined{})
		}
	}
	im.decodes = nil
}

func (l *imageLoad) selectSource() {
	n, w := l.n, l.n.w
	c := selectImage(n.n, w.view().Environment())
	if c.src == "" {
		if !n.n.HasAttributeNS("", "src") && n.attr("srcset") == "" {
			n.image = nil
			l.stop()
			w.imageChanged()
			return
		}
		// Give following scripts a chance to install the error handler.
		w.post(func() error {
			if w.images.pending[n] == l {
				l.finish(imageDimensions{})
			}
			return nil
		})
		return
	}
	u, err := w.resolve(n.n.Document(), c.src)
	if err != nil {
		l.finish(imageDimensions{})
		return
	}
	l.im.url = u.Href()
	l.density = c.density
	l.req = Request{URL: l.im.url, Destination: "image", Mode: "no-cors", Credentials: "include", ReferrerPolicy: lower(n.attr("referrerpolicy"))}
	if v, ok := n.n.GetAttributeNS("", "crossorigin"); ok {
		l.req.Mode = "cors"
		if lower(v) != "use-credentials" {
			l.req.Credentials = "same-origin"
		}
	}
	if w.images.count >= maxImages || !w.allows(l.req) {
		l.finish(imageDimensions{})
		return
	}
	w.images.count++
	if lower(n.attr("loading")) == "lazy" {
		w.images.lazy[n] = l
		w.loop.RequestRender()
		return
	}
	l.enqueue()
}

func (w *Window) lazyImages() {
	for n, l := range w.images.lazy {
		if !n.n.Connected() {
			continue // it waits for its insertion
		}
		if allowsAutoSizes(n.n) {
			renderedImageWidth(n.n)
		}
		c, err := w.view().Intersection(n.n, nil, func(r Rect) Rect {
			return Rect{X: r.X - lazyImageMargin, Y: r.Y - lazyImageMargin, W: r.W + 2*lazyImageMargin, H: r.H + 2*lazyImageMargin}
		})
		if err == nil && !c.In {
			continue
		}
		delete(w.images.lazy, n)
		l.enqueue()
	}
}

func (l *imageLoad) enqueue() {
	a := l.n.w.page.all
	a.imageQueue = append(a.imageQueue, l)
	a.startImages()
}

func (a *agent) startImages() {
	for a.activeImages < parallelImages && len(a.imageQueue) > 0 {
		l := a.imageQueue[0]
		a.imageQueue[0] = nil
		a.imageQueue = a.imageQueue[1:]
		w := l.n.w
		if w.gone || w.images.pending[l.n] != l {
			continue
		}
		a.activeImages++
		ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
		l.cancel = cancel
		end := w.loop.Begin()
		go func() {
			defer end()
			defer cancel()
			var res *Response
			var b []byte
			var err error
			res, b, err = w.get(ctx, l.req, maxImageBytes)
			d := imageDimensions{}
			if err == nil && res.Status != 0 {
				d = imageHeaderDimensions(b, res.ContentType)
			}
			w.loop.Post(js.SourceNetwork, func() error {
				a.activeImages--
				a.startImages()
				if !w.gone && w.images.pending[l.n] == l {
					if d.valid && w.page.opt.PaintImages {
						l.paintData, l.paintMIME = b, res.ContentType
					}
					l.finish(d)
				}
				return nil
			})
		}()
	}
	a.startCSSImages()
}

func (l *imageLoad) finish(d imageDimensions) {
	n, w, im := l.n, l.n.w, l.im
	delete(w.images.pending, n)
	if l.end != nil {
		defer l.end()
	}
	im.done = true
	if d.valid && len(l.paintData) > 0 {
		if w.paintBytes == nil {
			w.paintBytes = make(map[string]paintEncoded)
		}
		if _, exists := w.paintBytes[im.url]; !exists && int64(len(l.paintData)) <= 64<<20-w.paintBytesUsed {
			w.paintBytes[im.url] = paintEncoded{data: l.paintData, mime: l.paintMIME}
			w.paintBytesUsed += int64(len(l.paintData))
		}
	}
	im.broken = !d.valid
	im.density = l.density
	im.mode, im.credentials = l.req.Mode, l.req.Credentials
	im.referrerPolicy = referrerPolicyState(imageAttribute(n.n, "referrerpolicy"))
	event := "error"
	if !im.broken {
		event = "load"
		width, height := float64(d.width), float64(d.height)
		if d.densityCorrectWidth {
			width /= l.density
		}
		if d.densityCorrectHeight {
			height /= l.density
		}
		im.width = uint32(min(math.Round(width), 65535))
		im.height = uint32(min(math.Round(height), 65535))
	}
	im.settle()
	w.imageChanged()
	w.fire(n.n, event, false, false)
}

func (w *Window) imageChanged() {
	if v, ok := w.layout.Layout.(interface{ Invalidate() }); ok {
		v.Invalidate()
	}
	w.observe()
}

func imageSize(el *dom.Node) (float64, float64, bool) {
	if n, ok := el.Wrapper.(*node); ok && n.image != nil && n.image.done && !n.image.broken {
		return float64(n.image.width), float64(n.image.height), true
	}
	return 0, 0, false
}

// The terminal uses its own fonts and has no video playback. Request the
// resource for the page, then release the body as soon as headers arrive.
func (w *Window) probe(r Request) {
	if w.images.probes >= 32 || !w.allows(r) {
		return
	}
	w.images.probes++
	end := w.loop.Begin()
	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	go func() {
		defer end()
		defer cancel()
		res, err := w.host.Fetch(ctx, r)
		if err == nil && res.Body != nil {
			res.Body.Close()
		}
	}()
}

func (w *Window) video(n *dom.Node) {
	if lower(getAttr(n, "preload")) == "none" || getAttr(n, "src") == "" {
		return
	}
	if u, err := w.resolve(n.Document(), getAttr(n, "src")); err == nil {
		w.probe(Request{URL: u.Href(), Destination: "video", Mode: "no-cors", Credentials: "include"})
	}
}

func (w *Window) fonts(s *styleSheet) {
	for _, rule := range s.s.Rules {
		face, ok := rule.(*sheet.Descriptors)
		if !ok || face.At != "font-face" {
			continue
		}
		for _, v := range syntax.ParseValues(face.Get("src")) {
			var ref string
			if v.Type == syntax.URL {
				ref = v.Text
			}
			if v.Type == syntax.Function && lower(v.Text) == "url" && len(v.Args) == 1 && v.Args[0].Type == syntax.String {
				ref = v.Args[0].Text
			}
			if ref == "" {
				continue
			}
			if u, err := w.resolveIn(s.base, ref); err == nil {
				w.probe(Request{URL: u, Destination: "font", Mode: "cors", Credentials: "same-origin"})
			}
			break
		}
	}
}
