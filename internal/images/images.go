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
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxBytes bounds a downloaded image.
const MaxBytes = 10 << 20

// MaxEncodedBytes keeps each Kitty upload well below clients' 10 MB limit.
const MaxEncodedBytes = 4 << 20

// Bound decoded allocations before invoking a decoder (up to 8 bytes/pixel).
const MaxDimension = 8192
const MaxPixels = 8 << 20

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
	Rasterize func(context.Context, []byte) ([]byte, error)
	Client    *http.Client
	UserAgent string
}

// Get fetches src (http, https, file, or data URL), decodes it, and
// downscales it to at most maxW pixels wide.
func (f *Fetcher) Get(ctx context.Context, src, referer string, maxW int) (*Image, error) {
	return f.GetFit(ctx, src, referer, maxW, 0)
}

// GetFit fetches and fits an image inside maxW by maxH pixels, then limits
// the encoded PNG size for Kitty clients with strict graphics limits.
func (f *Fetcher) GetFit(ctx context.Context, src, referer string, maxW, maxH int) (*Image, error) {
	raw, err := f.fetch(ctx, src, referer)
	if err != nil {
		return nil, err
	}
	_, _, svg := SVGSize(raw)
	return f.prepare(ctx, Picture{Data: raw, SVG: svg}, maxW, maxH, false)
}

// Picture is the bounded original of a directly opened image.
type Picture struct {
	Data []byte
	SVG  bool
}

// Display prepares a direct image at full resolution for resizing by Kitty.
func (f *Fetcher) Display(ctx context.Context, p Picture) (*Image, error) {
	return f.prepare(ctx, p, 0, 0, true)
}

func (f *Fetcher) prepare(ctx context.Context, p Picture, maxW, maxH int, direct bool) (*Image, error) {
	raw := p.Data
	if len(raw) > MaxBytes {
		return nil, errors.New("image too large")
	}
	if p.SVG {
		if f.Rasterize == nil {
			return nil, errors.New("SVG rasterizer unavailable")
		}
		var err error
		raw, err = f.Rasterize(ctx, raw)
		if err != nil {
			return nil, err
		}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > MaxDimension || config.Height > MaxDimension || config.Width > MaxPixels/config.Height {
		return nil, errors.New("image dimensions too large")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return prepareFit(img, maxW, maxH, direct)
}

// Prepare downscales img to at most maxW pixels wide and encodes PNG.
func Prepare(img image.Image, maxW int) (*Image, error) {
	return PrepareFit(img, maxW, 0)
}

// PrepareFit scales to the target pixel area and progressively reduces the
// raster until its PNG encoding is under MaxEncodedBytes.
func PrepareFit(img image.Image, maxW, maxH int) (*Image, error) {
	return prepareFit(img, maxW, maxH, false)
}
func prepareFit(img image.Image, maxW, maxH int, direct bool) (*Image, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if !direct && (w < MinSide || h < MinSide) {
		return nil, ErrTooSmall
	}
	if maxW > 0 && w > maxW || maxH > 0 && h > maxH {
		scale := 1.0
		if maxW > 0 && float64(maxW)/float64(w) < scale {
			scale = float64(maxW) / float64(w)
		}
		if maxH > 0 && float64(maxH)/float64(h) < scale {
			scale = float64(maxH) / float64(h)
		}
		w, h = max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	}
	for {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, dst); err != nil {
			return nil, err
		}
		if buf.Len() <= MaxEncodedBytes {
			return &Image{PNG: buf.Bytes(), W: w, H: h}, nil
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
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
		page, err := url.Parse(referer)
		if err != nil || page.Scheme != "file" {
			return nil, errors.New("file images require a local file page")
		}
		if u.Host != "" && u.Host != "localhost" {
			return nil, errors.New("nonlocal file image host")
		}
		// Nonblocking open prevents a swapped-in FIFO from tying up a worker.
		// Check the opened descriptor as well as the path to handle replacement.
		info, err := os.Stat(u.Path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("image file is not regular")
		}
		fh, err := os.OpenFile(u.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil, err
		}
		defer fh.Close()
		info, err = fh.Stat()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("image file is not regular")
		}
		return readLimited(fh)
	case "http", "https":
	default:
		return nil, fmt.Errorf("unsupported image scheme %q", u.Scheme)
	}
	client, err := f.safeClient()
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()
	req, err := f.imageRequest(ctx, src)
	if err != nil {
		return nil, err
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
	// Percent encoding needs at most three source bytes per decoded byte.
	if len(s) > 3*MaxBytes+1024 {
		return nil, errors.New("image data URL too large")
	}
	meta, data, ok := strings.Cut(strings.TrimPrefix(s, "data:"), ",")
	if !ok {
		return nil, errors.New("malformed data URL")
	}
	if strings.HasSuffix(meta, ";base64") {
		return readLimited(base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimSpace(data))))
	}
	d, err := url.PathUnescape(data)
	if err != nil {
		return nil, err
	}
	if len(d) > MaxBytes {
		return nil, errors.New("image too large")
	}
	return []byte(d), nil
}

// safeClient never delegates destination resolution to a proxy or an unchecked
// custom dialer. Apply this policy to every HTTP image, including redirects.
func (f *Fetcher) safeClient() (*http.Client, error) {
	client := http.Client{Timeout: 15 * time.Second}
	if f.Client != nil {
		client = *f.Client
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if client.Transport != nil {
		original, ok := client.Transport.(*http.Transport)
		if !ok {
			return nil, errors.New("unsupported image transport")
		}
		transport = original.Clone()
	}
	transport.Proxy = nil
	transport.DialContext = publicDialContext
	//lint:ignore SA1019 Clear legacy caller hooks so HTTPS uses publicDialContext.
	transport.DialTLS = nil
	transport.DialTLSContext = nil
	client.Transport = transport
	previous := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many image redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("unsupported image redirect")
		}
		if _, err := publicAddresses(req.Context(), req.URL.Hostname(), net.DefaultResolver.LookupIPAddr); err != nil {
			return err
		}
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
		}
		// net/http synthesizes a Referer on redirects even if the first
		// request omitted it. Clear it on every hop.
		req.Header.Del("Referer")
		return nil
	}
	return &client, nil
}

func publicAddresses(ctx context.Context, host string, lookup func(context.Context, string) ([]net.IPAddr, error)) ([]net.IPAddr, error) {
	addresses, err := lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errors.New("image host has no addresses")
	}
	for _, address := range addresses {
		if address.Zone != "" || !isPublicIP(address.IP) {
			return nil, errors.New("image destination is not public")
		}
	}
	return addresses, nil
}

// specialPurposePrefixes are the IANA special-purpose blocks image fetches
// must not reach. IPv4-mapped addresses are unmapped before matching, so
// the IPv4 entries also cover ::ffff:a.b.c.d.
var specialPurposePrefixes = mustPrefixes(
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"255.255.255.255/32",
	"::/128",
	"::1/128",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
	"2001:db8::/32",
	"100::/64",
)

// transitionPrefixes embed an IPv4 address or tunnel to one (NAT64, 6to4,
// Teredo). They are refused outright rather than unwrapping the embedded
// address.
var transitionPrefixes = mustPrefixes(
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"2002::/16",
	"2001::/32",
)

func mustPrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefixes = append(prefixes, netip.MustParsePrefix(value))
	}
	return prefixes
}

func isPublicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range specialPurposePrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	for _, prefix := range transitionPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func publicDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return dialPublic(ctx, network, address, net.DefaultResolver.LookupIPAddr, (&net.Dialer{Timeout: 15 * time.Second}).DialContext)
}

func dialPublic(ctx context.Context, network, address string, lookup func(context.Context, string) ([]net.IPAddr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := publicAddresses(ctx, host, lookup)
	if err != nil {
		return nil, err
	}
	for _, ip := range addresses {
		var conn net.Conn
		conn, err = dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
}

// imageRequest uses no-referrer: page URLs can contain credentials or tokens.
func (f *Fetcher) imageRequest(ctx context.Context, src string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp,image/*;q=0.8")
	if f.UserAgent != "" {
		req.Header.Set("User-Agent", f.UserAgent)
	}
	return req, nil
}
