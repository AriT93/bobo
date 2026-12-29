package web

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// By default images are not downloaded: a terminal browser asks for those it shows. An
// image with an address that the policy allows counts as loaded, so that pages
// that wait for it go on, and has the size of its attributes. One without gets
// an error.

// image is the state of an img element.
type image struct {
	url            string
	width, height  uint32
	density        float64
	mode           string
	credentials    string
	referrerPolicy string
	lastAutoSize   float64
	hasAutoSize    bool
	pending        bool
	decodes        []*idl.Promise[idl.Undefined]
	done           bool // load or error was fired
	broken         bool
}

// imageSource is the address of a blocked image. Without src it is the first of srcset.
func imageSource(n *dom.Node) string {
	if v := getAttr(n, "src"); v != "" {
		return v
	}
	v := strings.TrimLeft(getAttr(n, "srcset"), " \t\n\f\r,")
	if i := strings.IndexAny(v, " \t\n\f\r"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimRight(v, ",")
}

func sameImageRequest(n *dom.Node, im *image) bool {
	crossOrigin := imageAttribute(n, "crossorigin")
	mode, credentials := "no-cors", "include"
	if state := crossOriginState(crossOrigin); state != "no-cors" {
		mode, credentials = "cors", "same-origin"
		if state == "use-credentials" {
			credentials = "include"
		}
	}
	return im.mode == mode && im.credentials == credentials && im.referrerPolicy == referrerPolicyState(imageAttribute(n, "referrerpolicy"))
}

func imageAttribute(n *dom.Node, name string) *string {
	value, ok := n.GetAttributeNS("", name)
	if !ok {
		return nil
	}
	return &value
}

// loadImage is "update the image data".
func (w *Window) loadImage(n *dom.Node) {
	w.loadImageWithReason(n, imageUpdateLifecycle)
}

func (w *Window) loadImageForMutation(n *dom.Node) {
	w.loadImageWithReason(n, imageUpdateMutation)
}

func (w *Window) loadImageForEnvironment(n *dom.Node) {
	w.loadImageWithReason(n, imageUpdateEnvironment)
}

type imageUpdateReason uint8

const (
	imageUpdateLifecycle imageUpdateReason = iota
	imageUpdateMutation
	imageUpdateEnvironment
)

func (w *Window) loadImageWithReason(n *dom.Node, reason imageUpdateReason) {
	if n.Document() != w.doc.n {
		return
	}
	o := w.obj(n).(*node)
	if w.page.opt.AllowHeavyResources {
		w.updateImage(o, reason)
		return
	}
	if reason != imageUpdateMutation && o.image != nil && o.image.done && !o.image.broken && o.image.url != "" {
		if c := selectImage(n, w.view().Environment()); c.src != "" {
			if u, err := w.resolve(n.Document(), c.src); err == nil && u.Href() == o.image.url {
				return
			}
		}
	}
	src := imageSource(n)
	if src == "" && !n.HasAttributeNS("", "src") {
		o.image = nil
		return
	}
	im := &image{broken: true}
	o.image = im
	if u, err := w.resolve(n.Document(), src); src != "" && err == nil {
		im.url = u.Href()
		im.broken = !w.allows(Request{URL: im.url, Destination: "image"})
	}
	end := w.delayLoad()
	w.post(func() error {
		defer end()
		if o.image != im {
			return nil // it has another address now
		}
		im.done = true
		name := "load"
		if im.broken {
			name = "error"
		}
		w.fire(n, name, false, false)
		return nil
	})
}

// natural is the size that the image itself is said to have. Pages take 0 for a
// broken image.
func (n *node) natural(name string) uint32 {
	if n.image == nil || !n.image.done || n.image.broken {
		return 0
	}
	if n.w.page.opt.AllowHeavyResources {
		if name == "width" {
			return n.image.width
		}
		return n.image.height
	}
	return max(n.size(name), 1)
}

func (n *node) NaturalWidth() uint32  { return n.natural("width") }
func (n *node) NaturalHeight() uint32 { return n.natural("height") }
func (n *node) Complete() bool {
	if n.w.page.opt.AllowHeavyResources && !n.n.HasAttributeNS("", "srcset") && n.attr("src") == "" && (n.n.Parent == nil || !n.n.Parent.Is(atom.Picture)) {
		return true
	}
	return n.image == nil || n.image.done
}
func (n *node) CurrentSrc() string {
	if n.image == nil {
		return ""
	}
	return n.image.url
}
func (n *node) Decode() (*idl.Promise[idl.Undefined], error) {
	if n.image != nil && n.image.pending {
		p := &idl.Promise[idl.Undefined]{}
		n.image.decodes = append(n.image.decodes, p)
		return p, nil
	}
	if n.image == nil || n.image.broken {
		return bind.Rejected[idl.Undefined](nil, idl.NewDOMException("EncodingError", "there is no image"))
	}
	p := &idl.Promise[idl.Undefined]{}
	p.Resolve(idl.Undefined{})
	return p, nil
}

// Width and Height are those of the box, if there is one.
func (n *node) Width() uint32  { return n.shown("width") }
func (n *node) Height() uint32 { return n.shown("height") }
func (n *node) shown(name string) uint32 {
	if n.n.Is(atom.Input) && inputType(n.n) != "image" {
		return 0
	}
	if n.n.Is(atom.Input) {
		if n.n.Document() == n.w.doc.n && n.n.Connected() {
			if visible, _ := n.w.view().CheckVisibility(n.n, false, false); visible {
				r := n.box(n.w.view().BoundingClientRect)
				if name == "width" {
					return uint32(whole(r.width))
				}
				return uint32(whole(r.height))
			}
		}
		attr := n.size(name)
		if bind.ParseInteger(n.attr(name)) >= 0 && n.n.HasAttributeNS("", name) {
			return attr
		}
		if n.image == nil || !n.image.done || n.image.broken {
			return 0
		}
		if name == "width" {
			return n.natural("width")
		}
		return n.natural("height")
	}
	if n.n.Is(atom.Img) && n.n.Document() == n.w.doc.n && n.n.Connected() {
		if ok, _ := n.w.view().CheckVisibility(n.n, false, false); ok {
			r := n.box(n.w.view().BoundingClientRect)
			if name == "width" {
				return uint32(whole(r.width))
			}
			return uint32(whole(r.height))
		}
	}
	if n.w.page.opt.AllowHeavyResources && !n.n.HasAttributeNS("", name) {
		return n.natural(name)
	}
	return n.size(name)
}
