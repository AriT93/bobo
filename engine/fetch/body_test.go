package fetch

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func compressed(t *testing.T, coding, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.WriteCloser
	switch coding {
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "deflate":
		w = zlib.NewWriter(&buf)
	case "raw":
		w, _ = flate.NewWriter(&buf, flate.DefaultCompression)
	case "br":
		w = brotli.NewWriter(&buf)
	case "zstd":
		w, _ = zstd.NewWriter(&buf, zstd.WithEncoderConcurrency(1))
	}
	if _, err := io.WriteString(w, body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecoding(t *testing.T) {
	const text = "compression test"
	for _, coding := range []string{"gzip", "deflate", "raw", "br", "zstd", "gzip, br"} {
		var data []byte
		name := coding
		switch coding {
		case "raw":
			name = "deflate"
			data = compressed(t, coding, text)
		case "gzip, br":
			data = compressed(t, "br", string(compressed(t, "gzip", text)))
		default:
			data = compressed(t, coding, text)
		}
		s := server(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Encoding", name)
			w.Write(data)
		})
		if _, body := read(t, New(Config{}), Request{URL: parse(t, s.URL)}); body != text {
			t.Fatal(coding, body)
		}
	}
}

func TestBadEncoding(t *testing.T) {
	bomb := compressed(t, "gzip", strings.Repeat("a", 1<<20))
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path == "/bad" {
			io.WriteString(w, "bad")
			return
		}
		w.Write(bomb)
	})
	c := New(Config{MaxBody: 4096})
	reject(t, c, Request{URL: parse(t, s.URL+"/bad")}, ErrEncoding)
	res, err := c.Do(t.Context(), Request{URL: parse(t, s.URL)})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != ErrTooLarge || len(data) != 4096 {
		t.Fatal(len(data), err)
	}
}
