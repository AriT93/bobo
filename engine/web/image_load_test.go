package web

import (
	"bytes"
	"context"
	stdimage "image"
	"image/png"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/css/sheet"
)

func TestSourceSizeMath(t *testing.T) {
	env := sheet.Environment{Width: 1000, Height: 600, Resolution: 1}
	for _, tc := range []struct {
		sizes string
		want  float64
	}{
		{"calc(50vw - 10px)", 490},
		{"min(70vw, 300px)", 300},
		{"max(20vw, 300px)", 300},
		{"clamp(100px, 50vw, 400px)", 400},
		{"(min-width: 800px) calc(50vw - 10px)", 490},
		{"calc(-10px), 20vw", 200},
		{"-10px, 30vw", 300},
		{"invalid, 25vw", 250},
	} {
		if got := sourceSize(tc.sizes, env, nil); got != tc.want {
			t.Errorf("sizes %q = %g, want %g", tc.sizes, got, tc.want)
		}
	}
}

const imageBase = "https://a.test/dir/"

func imageFile(t *testing.T) string {
	return sizedImageFile(t, 120, 60)
}

func sizedImageFile(t *testing.T, width, height int) string {
	var b bytes.Buffer
	if err := png.Encode(&b, stdimage.NewRGBA(stdimage.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestImageLoads(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "a": imageFile(t), imageBase + "b": imageFile(t)}}
	o := laidOut
	o.heavy = true
	p := open(t, h, `<!doctype html><picture><source media="(min-width: 700px)" srcset="a 400w, b 800w" sizes="50vw">
 <img id=i src=missing crossorigin=anonymous referrerpolicy=no-referrer onload="log('image')"></picture>
 <script>onload=()=>log('window'); i.decode().then(()=>log('decoded'))</script>`, o).settle()
	if got := p.eval(`[i.complete,i.naturalWidth,i.naturalHeight,i.width,i.height,i.currentSrc].join()`); got != "true,120,60,120,60,"+imageBase+"a" {
		t.Error(got)
	}
	if got := h.take(); got != "image\ndecoded\nwindow" {
		t.Error(got)
	}
	h.mu.Lock()
	if len(h.asks) != 1 || h.asks[0].Mode != "cors" || h.asks[0].Credentials != "same-origin" || h.asks[0].ReferrerPolicy != "no-referrer" {
		t.Error(h.asks)
	}
	h.mu.Unlock()
	p.eval(`i.parentNode.firstChild.media="(max-width: 1px)"`)
	p.settle()
	if got := p.eval(`[i.complete,i.naturalWidth,i.currentSrc].join()`); got != "true,0,"+imageBase+"missing" {
		t.Error(got)
	}
}

func TestImageSameSourceMutationFiresLoad(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{imageBase + "a": imageFile(t)}}
	p := open(t, h, `<img id=i src="a" onload="log('load')">`, o).settle()
	if got := h.take(); got != "load" {
		t.Fatalf("initial load event: %q", got)
	}
	p.eval(`i.src=i.src`)
	p.settle()
	if got := h.take(); got != "load" {
		t.Fatalf("same-source mutation should fire load, got %q", got)
	}
	p.eval(`i.src=i.src`)
	p.settle()
	if got := h.take(); got != "load" {
		t.Fatalf("cached same-source mutation should fire load, got %q", got)
	}
	h.mu.Lock()
	tasks := len(h.asks)
	h.mu.Unlock()
	if tasks != 1 {
		t.Fatalf("same cached URL fetched %d times, want 1", tasks)
	}
}

func TestImageCrossOriginMutationRefetches(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{imageBase + "a": imageFile(t)}}
	p := open(t, h, `<img id=i src="a">`, o).settle()
	p.eval(`i.crossOrigin="anonymous"`)
	p.settle()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != 2 {
		t.Fatalf("crossorigin mutation made %d requests, want 2", len(h.asks))
	}
	if h.asks[1].URL != imageBase+"a" || h.asks[1].Mode != "cors" || h.asks[1].Credentials != "same-origin" {
		t.Fatalf("second request after crossorigin change: %+v", h.asks[1])
	}
}

func TestRemovingPictureSourceSelectsRemainingFallback(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{imageBase + "a": imageFile(t), imageBase + "b": imageFile(t)}}
	p := open(t, h, `<picture><source id=s srcset="a 1x"><img id=i src="b"></picture>`, o).settle()
	if got := p.eval(`i.currentSrc`); got != imageBase+"a" {
		t.Fatalf("initial picture choice: %q", got)
	}
	p.eval(`s.remove()`)
	p.settle()
	if got := p.eval(`i.currentSrc`); got != imageBase+"b" {
		t.Fatalf("choice after removing source: %q", got)
	}
}

func TestImageResizeSameChoiceDoesNotFireLoad(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{imageBase + "a": imageFile(t), imageBase + "b": imageFile(t)}}
	p := open(t, h, `<img id=i srcset="a 1x, b 2x" onload="log('load')">`, o).settle()
	if got := h.take(); got != "load" {
		t.Fatalf("initial load event: %q", got)
	}
	p.SetViewport(800, 600)
	p.settle()
	if got := h.take(); got != "" {
		t.Fatalf("resize retaining the selected image fired events: %q", got)
	}
}

func TestImageSVGDefaultDimensionsAreNotDensityCorrected(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{
		imageBase + "default.svg": `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		imageBase + "width.svg":   `<svg xmlns="http://www.w3.org/2000/svg" width="60"></svg>`,
		imageBase + "viewbox.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 200"></svg>`,
		imageBase + "raster.png":  imageFile(t),
	}}
	p := open(t, h, `<img id=a srcset="default.svg 2x"><img id=b srcset="width.svg 2x"><img id=c srcset="viewbox.svg 2x"><img id=d srcset="raster.png 2x"><img id=e src="data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='400%' height='10%'></svg>">`, o).settle()
	if got := p.eval(`[a.naturalWidth,a.naturalHeight,b.naturalWidth,b.naturalHeight,c.naturalWidth,c.naturalHeight,d.naturalWidth,d.naturalHeight,e.complete,e.naturalWidth,e.naturalHeight].join()`); got != "300,150,30,150,300,100,60,30,true,300,150" {
		t.Fatalf("density-corrected intrinsic image dimensions: %s", got)
	}
}

func TestImageSizesAutoLazyUsesRenderedWidth(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{
		imageBase + "a": imageFile(t),
		imageBase + "b": imageFile(t),
	}}
	p := open(t, h, `<img id=i loading="lazy" sizes="auto" style="width:10px;height:10px" srcset="a 50w,b 51w">`, o).settle()
	if got := p.eval(`i.currentSrc`); got != imageBase+"a" {
		t.Fatalf("lazy sizes=auto should use the rendered 10px width: %s", got)
	}
}

func TestImageSizesAutoUsesContentBoxWidth(t *testing.T) {
	o := laidOut
	o.heavy = true
	h := &host{files: map[string]string{
		imageBase + "a": imageFile(t),
		imageBase + "b": imageFile(t),
	}}
	p := open(t, h, `<img id=content loading=lazy sizes=auto style="width:100px;height:10px;padding:10px;border:10px solid;box-sizing:content-box" srcset="a 120w,b 130w">
		<img id=border loading=lazy sizes=auto style="width:100px;height:10px;padding:10px;border:10px solid;box-sizing:border-box" srcset="a 90w,b 100w">`, o).settle()
	if got := p.eval(`[content.currentSrc,border.currentSrc].join()`); got != imageBase+"a,"+imageBase+"a" {
		t.Fatalf("sizes=auto should use content-box widths, not border boxes: %s", got)
	}
}

func TestEmptyImageError(t *testing.T) {
	h := &host{}
	o := laidOut
	o.heavy = true
	open(t, h, `<img id=i src=""><img srcset="" onerror="log('srcset')"><script>
		i.onerror = () => log("error")
		Promise.resolve().then(() => log("microtask"))
	</script>`, o).settle()
	if got := h.take(); got != "microtask\nerror" {
		t.Error(got)
	}
}

func TestImageCancellation(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "last": imageFile(t)}, wait: map[string]chan struct{}{imageBase + "slow": make(chan struct{})}}
	p := open(t, h, `<img id=i src=slow onload="log('loaded')" onerror="log('error')"><script>i.decode().catch(e=>log(e.name))</script>`, options_{heavy: true})
	deadline := time.Now().Add(time.Minute)
	for {
		h.mu.Lock()
		started := len(h.asks) > 0
		h.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing request")
		}
		time.Sleep(time.Millisecond)
	}
	p.eval(`for(let j=0;j<5000;j++)i.src="x"+j; i.src="last"`)
	p.settle()
	if got := h.take(); got != "EncodingError\nloaded" {
		t.Error(got)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != 2 || h.asks[1].URL != imageBase+"last" {
		t.Error(len(h.asks))
	}
}

func TestImageLimit(t *testing.T) {
	h := &host{}
	p := open(t, h, strings.Repeat("<img src=missing>", 2000), options_{heavy: true}).settle()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != maxImages {
		t.Error(len(h.asks))
	}
	if got := p.eval(`Array.from(document.images).every(i=>i.complete)`); got != "true" {
		t.Error(got)
	}
}

type endlessImage struct{ read int }

func (b *endlessImage) Read(p []byte) (int, error) { b.read += len(p); return len(p), nil }
func (*endlessImage) Close() error                 { return nil }

type imageHost struct {
	host
	body *endlessImage
}

func (h *imageHost) Fetch(context.Context, Request) (*Response, error) {
	return &Response{Status: 200, Body: h.body}, nil
}

func TestImageEndless(t *testing.T) {
	h := &imageHost{body: &endlessImage{}}
	w := Window{host: h}
	_, _, err := w.get(context.Background(), Request{Destination: "image"}, maxImageBytes)
	if err == nil || h.body.read != maxImageBytes+1 {
		t.Fatal(err, h.body.read)
	}
}

func TestImageLazy(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "a": imageFile(t)}}
	o := laidOut
	o.heavy = true
	p := open(t, h, `<!doctype html><div style="height:3000px"></div><img id=i src=a loading=lazy onload="log('image')"><script>onload=()=>log('window')</script>`, o).settle()
	if got := h.take(); got != "window" {
		t.Error(got)
	}
	if got := p.eval(`i.complete`); got != "false" {
		t.Error(got)
	}
	p.eval(`window.scrollTo(0,3000)`)
	p.settle()
	if got := h.take(); got != "image" {
		t.Error(got)
	}
}

func TestImageLazyScrollIntoViewOnWindowLoad(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "a": imageFile(t), imageBase + "resources/image.png": imageFile(t)}}
	o := laidOut
	o.heavy = true
	p := open(t, h, `<!doctype html><picture><source sizes="50vw" srcset="resources/image.png"><img id=i src=missing loading=lazy onload="log('image')"></picture><div style="height:10000px"></div><script>onload=()=>i.scrollIntoView()</script>`, o).settle()
	if got := h.take(); got != "image" {
		t.Fatalf("lazy image did not load after window load scrolled it into view: %q", got)
	}
	if got := p.eval(`i.complete`); got != "true" {
		t.Fatal("image is incomplete after settle:", got)
	}
}

func TestImageLazyScrollIntoViewAfterSlowLoad(t *testing.T) {
	gate := make(chan struct{})
	nearGate := make(chan struct{})
	nearImage := sizedImageFile(t, 330, 254)
	h := &host{
		files: map[string]string{
			imageBase + "resources/image.png?in_viewport_img":     nearImage,
			imageBase + "resources/image.png?lazy_attribute_img":  imageFile(t),
			imageBase + "resources/image.png?eager_attribute_img": imageFile(t),
			imageBase + "slow.js":                                 "",
		},
		wait: map[string]chan struct{}{imageBase + "slow.js": gate, imageBase + "resources/image.png?in_viewport_img": nearGate},
	}
	o := laidOut
	o.heavy = true
	p := open(t, h, `<!doctype html><picture><source sizes="50vw" srcset="resources/image.png?in_viewport_img"><img id=near src=missing loading=lazy onload="log('near')"></picture><div style="height:10000px"></div><picture><source sizes="50vw" srcset="resources/image.png?lazy_attribute_img"><img id=i src=missing loading=lazy onload="log('image')"></picture><picture><source sizes="50vw" srcset="resources/image.png?eager_attribute_img"><img id=eager src=missing loading=eager onload="log('eager')"></picture><script>onload=()=>{log('window:'+i.currentSrc+':'+i.complete);i.scrollIntoView()}</script><script async src=slow.js></script>`, o)
	deadline := time.Now().Add(10 * time.Second)
	for {
		h.mu.Lock()
		started := false
		for _, req := range h.asks {
			if req.URL == imageBase+"slow.js" {
				started = true
				break
			}
		}
		h.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			close(gate)
			t.Fatal("slow script did not start")
		}
		time.Sleep(time.Millisecond)
	}
	// Let window load scroll the second image into view while the image above
	// it still has an empty box. Then let the first image acquire its height.
	close(gate)
	deadline = time.Now().Add(10 * time.Second)
	for {
		if y, _ := strconv.ParseFloat(p.eval(`scrollY`), 64); y > 0 {
			break
		}
		if time.Now().After(deadline) {
			close(nearGate)
			t.Fatal("window load did not scroll before the preceding image loaded")
		}
		time.Sleep(time.Millisecond)
	}
	close(nearGate)
	p.settle()
	got := h.take()
	if !strings.Contains(got, "\nimage") || !strings.Contains(got, "near") || !strings.Contains(got, "eager") || !strings.Contains(got, "window:") {
		t.Fatalf("lazy image state after window load: events=%q complete=%s", got, p.eval(`[near.complete,i.complete,eager.complete].join()`))
	}
}

// A lazy image outside the document waits until it is inserted, or not lazy.
func TestImageLazyDetached(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "a": imageFile(t)}}
	o := laidOut
	o.heavy = true
	p := open(t, h, `<!doctype html><body><script>
function make(name) { let i = new Image; i.loading = "lazy"; i.onload = () => log(name); i.src = "a"; return i }
var i = make("inserted"), j = make("eager")
</script>`, o).settle()
	if got := h.take(); got != "" {
		t.Error("loaded early:", got)
	}
	p.eval(`document.body.append(i)`)
	p.settle()
	if got := h.take(); got != "inserted" {
		t.Error(got)
	}
	p.eval(`j.loading = "eager"`)
	p.settle()
	if got := h.take(); got != "eager" {
		t.Error(got)
	}
}

func TestImagePolicy(t *testing.T) {
	h := &host{}
	p := open(t, h, `<img id=i src=a onerror="log('broken')">`, options_{heavy: true, policies: []string{"img-src 'none'"}}).settle()
	if got := p.eval(`[i.complete,i.naturalWidth].join()`); got != "true,0" {
		t.Error(got)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != 0 {
		t.Error(h.asks)
	}
}
