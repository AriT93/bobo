// Package images fetches, decodes, and downscales page images for inline
// display. It returns PNG bytes ready for the Kitty graphics protocol.
package images

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // register decoders
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxBytes bounds a downloaded image.
const MaxBytes = 10 << 20

// MinSide is the smallest width or height worth showing; smaller images
// are icons, spacers, or tracking pixels.
const MinSide = 24

// ErrTooSmall is returned for images below MinSide.
var ErrTooSmall = errors.New("image too small")

// Image is a decoded, display-ready image.
type Image struct {
	PNG  []byte
	W, H int // pixel size of PNG
}

// Fetcher downloads images.
type Fetcher struct {
	Client    *http.Client
	UserAgent string
}

// Get fetches src (http, https, file, or data URL), decodes it, and
// downscales it to at most maxW pixels wide.
func (f *Fetcher) Get(ctx context.Context, src, referer string, maxW int) (*Image, error) {
	raw, err := f.fetch(ctx, src, referer)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return Prepare(img, maxW)
}

// Prepare downscales img to at most maxW pixels wide and encodes PNG.
func Prepare(img image.Image, maxW int) (*Image, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < MinSide || h < MinSide {
		return nil, ErrTooSmall
	}
	if maxW > 0 && w > maxW {
		nh := max(h*maxW/w, 1)
		dst := image.NewRGBA(image.Rect(0, 0, maxW, nh))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img, w, h = dst, maxW, nh
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &Image{PNG: buf.Bytes(), W: w, H: h}, nil
}

func (f *Fetcher) fetch(ctx context.Context, src, referer string) ([]byte, error) {
	if strings.HasPrefix(src, "data:") {
		return decodeDataURL(src)
	}
	u, err := url.Parse(src)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "file":
		fh, err := os.Open(u.Path)
		if err != nil {
			return nil, err
		}
		defer fh.Close()
		return readLimited(fh)
	case "http", "https":
	default:
		return nil, fmt.Errorf("unsupported image scheme %q", u.Scheme)
	}
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp,image/*;q=0.8")
	if f.UserAgent != "" {
		req.Header.Set("User-Agent", f.UserAgent)
	}
	if referer != "" && !strings.HasPrefix(referer, "file:") {
		req.Header.Set("Referer", referer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image: HTTP %d", resp.StatusCode)
	}
	return readLimited(resp.Body)
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBytes {
		return nil, errors.New("image too large")
	}
	return b, nil
}

func decodeDataURL(s string) ([]byte, error) {
	meta, data, ok := strings.Cut(strings.TrimPrefix(s, "data:"), ",")
	if !ok {
		return nil, errors.New("malformed data URL")
	}
	if strings.HasSuffix(meta, ";base64") {
		return base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	}
	d, err := url.PathUnescape(data)
	return []byte(d), err
}
