package browser

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/docs"
)

func TestImageSVGIsolation(t *testing.T) {
	b := newTestBrowser(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			return
		}
		if r.URL.Path != "/picture" {
			requests.Add(1)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 32"><rect width="64" height="32" fill="red"/><script>fetch('%s/script')</script><image href="%s/image" width="10" height="10"/></svg>`, "http://"+r.Host, "http://"+r.Host)
	}))
	defer server.Close()
	p, err := b.Load(t.Context(), server.URL+"/picture", 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.Doc.Kind != docs.Image || p.Doc.Meta.Picture == nil || !strings.Contains(p.HTML, "64 × 32 px") {
		t.Fatal(p.HTML)
	}
	data, err := b.RasterizeSVG(t.Context(), p.Doc.Meta.Picture.Data)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	red, green, _, _ := img.At(20, 20).RGBA()
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 32 || red != 65535 || green != 0 {
		t.Fatal(img.Bounds(), red, green)
	}
	if requests.Load() != 0 {
		t.Fatal("SVG made external requests")
	}
}
