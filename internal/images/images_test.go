package images

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.RGBA{255, 0, 0, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGetDataURLScales(t *testing.T) {
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t, 400, 200))
	img, err := (&Fetcher{}).Get(context.Background(), src, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if img.W != 100 || img.H != 50 {
		t.Errorf("scaled to %dx%d", img.W, img.H)
	}
	if _, err := png.Decode(bytes.NewReader(img.PNG)); err != nil {
		t.Errorf("output is not PNG: %v", err)
	}
}

func TestPrepareFitCapsDimensionsAndEncodedSize(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1800, 1800))
	// Deterministic high entropy pixels keep PNG compression from hiding the cap.
	x := uint32(1)
	for y := 0; y < 1800; y++ {
		for xx := 0; xx < 1800; xx++ {
			x = x*1664525 + 1013904223
			img.SetRGBA(xx, y, color.RGBA{uint8(x), uint8(x >> 8), uint8(x >> 16), 255})
		}
	}
	got, err := PrepareFit(img, 900, 700)
	if err != nil {
		t.Fatal(err)
	}
	if got.W > 900 || got.H > 700 {
		t.Fatalf("dimensions %dx%d exceed target", got.W, got.H)
	}
	if len(got.PNG) > MaxEncodedBytes {
		t.Fatalf("encoded PNG is %d bytes", len(got.PNG))
	}
	decoded, err := png.Decode(bytes.NewReader(got.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != got.W || decoded.Bounds().Dy() != got.H {
		t.Fatal("reported dimensions do not match PNG")
	}
}

func TestTinyImagesSkipped(t *testing.T) {
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t, 1, 1))
	if _, err := (&Fetcher{}).Get(context.Background(), src, "", 100); err != ErrTooSmall {
		t.Errorf("want ErrTooSmall, got %v", err)
	}
}

func TestPublicDial(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "0.0.0.0", "224.0.0.1", "100.64.0.1", "8.8.8.8"} {
		t.Run(address, func(t *testing.T) {
			called := false
			lookup := func(context.Context, string) ([]net.IPAddr, error) {
				return []net.IPAddr{{IP: net.ParseIP(address)}}, nil
			}
			dial := func(_ context.Context, _, target string) (net.Conn, error) {
				called = true
				if target != net.JoinHostPort(address, "80") {
					t.Fatalf("unvalidated dial target %s", target)
				}
				return nil, errors.New("test dial")
			}
			_, _ = dialPublic(context.Background(), "tcp", "rebind.test:80", lookup, dial)
			if called != (address == "8.8.8.8") {
				t.Fatalf("dial called = %v", called)
			}
		})
	}
}

func TestPublicAddressPolicy(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		zone string
		want bool
	}{
		// One representative address from each special-purpose block.
		{"this network 0/8", "0.1.2.3", "", false},
		{"private 10/8", "10.0.0.1", "", false},
		{"CGNAT 100.64/10", "100.64.0.1", "", false},
		{"loopback 127/8", "127.0.0.1", "", false},
		{"link-local 169.254/16", "169.254.1.1", "", false},
		{"private 172.16/12", "172.16.0.1", "", false},
		{"IETF protocol 192.0.0/24", "192.0.0.8", "", false},
		{"documentation 192.0.2/24", "192.0.2.1", "", false},
		{"6to4 relay 192.88.99/24", "192.88.99.1", "", false},
		{"private 192.168/16", "192.168.1.1", "", false},
		{"benchmark 198.18/15", "198.18.0.1", "", false},
		{"documentation 198.51.100/24", "198.51.100.1", "", false},
		{"documentation 203.0.113/24", "203.0.113.1", "", false},
		{"multicast 224/4", "224.0.0.1", "", false},
		{"reserved 240/4", "240.0.0.1", "", false},
		{"broadcast 255.255.255.255", "255.255.255.255", "", false},
		{"unspecified ::", "::", "", false},
		{"loopback ::1", "::1", "", false},
		{"unique local fc00::/7", "fd00::1", "", false},
		{"link-local fe80::/10", "fe80::1", "", false},
		{"multicast ff00::/8", "ff02::1", "", false},
		{"documentation 2001:db8::/32", "2001:db8::1", "", false},
		{"discard 100::/64", "100::1", "", false},

		// Transition prefixes are refused outright, even when the embedded
		// IPv4 address (8.8.8.8) is public.
		{"NAT64 64:ff9b::/96", "64:ff9b::808:808", "", false},
		{"local-use NAT64 64:ff9b:1::/48", "64:ff9b:1::1", "", false},
		{"6to4 2002::/16", "2002:808:808::1", "", false},
		{"Teredo 2001::/32", "2001::1", "", false},

		// IPv4-mapped forms are unmapped before the IPv4 checks run.
		{"mapped private ::ffff:10.0.0.1", "::ffff:10.0.0.1", "", false},
		{"mapped loopback ::ffff:127.0.0.1", "::ffff:127.0.0.1", "", false},
		{"mapped public ::ffff:8.8.8.8", "::ffff:8.8.8.8", "", true},

		// Zoned addresses are refused even when the address is public.
		{"zoned public IPv6", "2606:4700:4700::1111", "eth0", false},

		// Public addresses stay allowed.
		{"public 8.8.8.8", "8.8.8.8", "", true},
		{"public 1.1.1.1", "1.1.1.1", "", true},
		{"public 2606:4700:4700::1111", "2606:4700:4700::1111", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookup := func(context.Context, string) ([]net.IPAddr, error) {
				return []net.IPAddr{{IP: net.ParseIP(tt.ip), Zone: tt.zone}}, nil
			}
			_, err := publicAddresses(context.Background(), "image.test", lookup)
			if got := err == nil; got != tt.want {
				t.Fatalf("%s: allowed = %v, want %v (err %v)", tt.ip, got, tt.want, err)
			}
		})
	}
}

func TestPrivateImageAndRedirectBlocked(t *testing.T) {
	f := &Fetcher{}
	if _, err := f.fetch(context.Background(), "http://127.0.0.1:1/action", "https://example.com"); err == nil {
		t.Fatal("private image allowed")
	}
	client, err := f.safeClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"http://127.0.0.1/action", "http://[::1]/action", "file:///tmp/image"} {
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := client.CheckRedirect(req, nil); err == nil {
			t.Fatalf("redirect allowed: %s", target)
		}
	}
}

func TestDecodeConfigRejectsOversizedImages(t *testing.T) {
	for _, dims := range [][2]int{{MaxDimension + 1, 24}, {24, MaxDimension + 1}, {4096, 4096}} {
		raw := pngBytes(t, 24, 24)
		binary.BigEndian.PutUint32(raw[16:20], uint32(dims[0]))
		binary.BigEndian.PutUint32(raw[20:24], uint32(dims[1]))
		binary.BigEndian.PutUint32(raw[29:33], crc32.ChecksumIEEE(raw[12:29]))
		// No pixel data: a Decode call would fail differently; only the header
		// inspection can report the dimensions error.
		raw = raw[:33]
		src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
		_, err := (&Fetcher{}).Get(context.Background(), src, "", 100)
		if err == nil || !strings.Contains(err.Error(), "dimensions too large") {
			t.Fatalf("%v: %v", dims, err)
		}
	}
}

func TestDataURLLimits(t *testing.T) {
	for _, src := range []string{
		"data:," + strings.Repeat("a", MaxBytes+1),
		"data:;base64," + base64.StdEncoding.EncodeToString(make([]byte, MaxBytes+1)),
		"data:," + strings.Repeat("%41", MaxBytes+1),
		"data:," + strings.Repeat("x", 3*MaxBytes+1024),
	} {
		if _, err := decodeDataURL(src); err == nil {
			t.Fatal("oversized data URL accepted")
		}
	}
	if data, err := decodeDataURL("data:," + strings.Repeat("a", MaxBytes)); err != nil || len(data) != MaxBytes {
		t.Fatalf("limit boundary: %d, %v", len(data), err)
	}
}

func TestFileImagesRequireLocalPageAndRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, pngBytes(t, 24, 24), 0600); err != nil {
		t.Fatal(err)
	}
	src := (&url.URL{Scheme: "file", Path: path}).String()
	f := &Fetcher{}
	for _, page := range []string{"https://example.com/", "http://example.com/", "data:text/html,hello", "", ":invalid"} {
		if _, err := f.Get(context.Background(), src, page, 100); err == nil {
			t.Fatalf("file read allowed for %q", page)
		}
	}
	if _, err := f.Get(context.Background(), src, "file:///tmp/page.html", 100); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, t.TempDir(), "/dev/null"} {
		_, err := f.fetch(context.Background(), (&url.URL{Scheme: "file", Path: path}).String(), "file:///tmp/page.html")
		if err == nil || !strings.Contains(err.Error(), "not regular") {
			t.Fatalf("%s: %v", path, err)
		}
	}
}

func TestImageNoReferrer(t *testing.T) {
	f := &Fetcher{}
	for _, target := range []string{"https://example.com/image", "https://third-party.test/image", "http://example.com/image"} {
		req, err := f.imageRequest(context.Background(), target)
		if err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Referer"); got != "" {
			t.Fatalf("initial referrer leaked: %q", got)
		}
	}
	client, err := f.safeClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"https://8.8.8.8/image", "http://8.8.8.8/image"} {
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Referer", "https://user:password@example.com/reset?token=secret#fragment")
		if err := client.CheckRedirect(req, nil); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Referer"); got != "" {
			t.Fatalf("redirect referrer leaked: %q", got)
		}
	}
}
