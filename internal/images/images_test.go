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
