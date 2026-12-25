package docs

import (
	"bytes"
	"fmt"
	"html"
	"image"
	"mime"
	"net/url"
	"path"
	"strings"

	"github.com/AriT93/bobo/internal/images"
)

func init() {
	Register(Image, func(body []byte, base *url.URL) (string, Meta, error) {
		return ImageDocument(body, base, "")
	})
}

// ImageDocument keeps the original bytes out of HTML and serialized metadata.
func ImageDocument(body []byte, base *url.URL, media string) (string, Meta, error) {
	name, src := "Image", ""
	if base != nil {
		if file := path.Base(base.Path); file != "." && file != "/" {
			name = file
		}
		src = base.String()
	}
	media, _, _ = mime.ParseMediaType(media)
	format := strings.TrimPrefix(media, "image/")
	if !strings.HasPrefix(media, "image/") {
		format = strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	}
	if format == "" {
		format = "image"
	}
	meta := Meta{Title: name, TitleInBody: true}
	var size string
	cfg, decoded, err := image.DecodeConfig(bytes.NewReader(body))
	svg := format == "svg" || format == "svg+xml"
	if err == nil {
		format = decoded
		size = fmt.Sprintf(" · %d × %d px", cfg.Width, cfg.Height)
	} else if w, h, ok := images.SVGSize(body); ok {
		svg = true
		format = "svg"
		size = fmt.Sprintf(" · %d × %d px", w, h)
	} else if svg {
		format = "svg"
	}
	if len(body) <= images.MaxBytes && (err == nil || svg) {
		meta.Picture = &images.Picture{Data: body, SVG: svg && err != nil}
	}
	header := fmt.Sprintf("%s · %s%s · %d bytes", name, strings.ToUpper(format), size, len(body))
	return fmt.Sprintf(`<html><body><div>%s</div><img src="%s" alt="%s — x to open externally"></body></html>`, html.EscapeString(header), html.EscapeString(src), html.EscapeString(name)), meta, nil
}
