package fetch

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

type stream struct {
	ctx       context.Context
	reader    io.Reader
	source    io.ReadCloser
	remaining int64
	stop      func() bool
	once      sync.Once
}

func bounded(ctx context.Context, source io.ReadCloser, limit int64) *stream {
	b := &stream{ctx: ctx, reader: source, source: source, remaining: limit}
	if _, ok := source.(*decoder); !ok {
		b.stop = context.AfterFunc(ctx, b.closeSource)
	}
	return b
}

func (b *stream) closeSource() { b.once.Do(func() { b.source.Close() }) }
func (b *stream) Close() error {
	if b.stop != nil {
		b.stop()
	}
	b.closeSource()
	return nil
}

func (b *stream) Read(p []byte) (int, error) {
	if b.ctx.Err() != nil {
		return 0, b.ctx.Err()
	}
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining < 0 {
		return 0, ErrTooLarge
	}
	if b.remaining == 0 {
		var extra [1]byte
		n, err := b.reader.Read(extra[:])
		if n > 0 {
			b.remaining = -1
			return 0, ErrTooLarge
		}
		return 0, err
	}
	n, err := b.reader.Read(p[:min(int64(len(p)), b.remaining)])
	b.remaining -= int64(n)
	if err != nil && err != io.EOF {
		if errors.Is(err, ErrTooLarge) {
			return n, ErrTooLarge
		}
		return n, failure(b.ctx, ErrNetwork)
	}
	return n, err
}

type decoder struct {
	io.Reader
	source io.ReadCloser
	close  func()
}

func (d *decoder) Close() error {
	d.close()
	return d.source.Close()
}

func decode(ctx context.Context, res *Response, limit int64) error {
	encodings := strings.Split(strings.Join(res.Header.Values("Content-Encoding"), ","), ",")
	if len(encodings) > 4 {
		res.Body.Close()
		return ErrEncoding
	}
	for i := len(encodings) - 1; i >= 0; i-- {
		coding := strings.ToLower(strings.TrimSpace(encodings[i]))
		if coding == "" || coding == "identity" {
			continue
		}
		source := bounded(ctx, res.Body, limit)
		d := &decoder{source: source, close: func() {}}
		var err error
		switch coding {
		case "gzip", "x-gzip":
			var gz *gzip.Reader
			gz, err = gzip.NewReader(source)
			if err == nil {
				d.Reader = gz
				d.close = func() { gz.Close() }
			}
		case "deflate":
			buf := bufio.NewReader(source)
			head, _ := buf.Peek(2)
			var reader io.ReadCloser
			if len(head) == 2 && head[0]&15 == 8 && (int(head[0])*256+int(head[1]))%31 == 0 {
				reader, err = zlib.NewReader(buf)
			} else {
				reader = flate.NewReader(buf)
			}
			if err == nil {
				d.Reader = reader
				d.close = func() { reader.Close() }
			}
		case "br":
			d.Reader = brotli.NewReader(source)
		case "zstd":
			var z *zstd.Decoder
			z, err = zstd.NewReader(source, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20), zstd.WithDecoderMaxWindow(32<<20))
			if err == nil {
				d.Reader = z
				d.close = z.Close
			}
		default:
			err = ErrEncoding
		}
		if err != nil {
			source.Close()
			return failure(ctx, ErrEncoding)
		}
		res.Body = d
	}
	res.Body = bounded(ctx, res.Body, limit)
	return nil
}

func verify(metadata string, body []byte) bool {
	strength := 0
	var hashes [][]byte
	for _, entry := range strings.Fields(metadata) {
		algorithm, value, ok := strings.Cut(entry, "-")
		if !ok {
			continue
		}
		value, _, _ = strings.Cut(value, "?")
		bits := map[string]int{"sha256": 256, "sha384": 384, "sha512": 512}[algorithm]
		if bits == 0 || bits < strength {
			continue
		}
		value = strings.NewReplacer("-", "+", "_", "/").Replace(value)
		sum, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(value, "="))
		if err != nil {
			continue
		}
		if bits > strength {
			hashes = nil
			strength = bits
		}
		hashes = append(hashes, sum)
	}
	var actual []byte
	switch strength {
	case 256:
		sum := sha256.Sum256(body)
		actual = sum[:]
	case 384:
		sum := sha512.Sum384(body)
		actual = sum[:]
	case 512:
		sum := sha512.Sum512(body)
		actual = sum[:]
	default:
		return true
	}
	for _, sum := range hashes {
		if subtle.ConstantTimeCompare(actual, sum) == 1 {
			return true
		}
	}
	return false
}

type bufferedBody struct {
	*bufio.Reader
	io.Closer
}

func (c *Client) finish(ctx context.Context, r *Request, res *Response) (*Response, error) {
	if r.RequireScript && !JavaScriptMIME(res.Header.Get("Content-Type")) {
		res.Body.Close()
		return nil, ErrMIME
	}
	if r.Mode == NoCORS && !r.sameOrigin() && httpURL(r.URL) {
		if err := sniff(r, res); err != nil {
			res.Body.Close()
			return nil, err
		}
		if r.Integrity != "" {
			res.Body.Close()
			return nil, ErrIntegrity
		}
		if r.OpaqueBody && (r.Method == "" || r.Method == "GET") {
			return opaqueBody(res, r.Destination)
		}
		res.Body.Close()
		return hidden(Opaque), nil
	}
	if r.Integrity != "" {
		data, release, err := c.buffer(ctx, r.TopLevelSite, res.Body)
		if err != nil {
			return nil, err
		}
		if !verify(r.Integrity, data) {
			release()
			return nil, ErrIntegrity
		}
		res.Body = bounded(ctx, &releasing{bytes.NewReader(data), release}, c.config.MaxBody)
	}
	if err := sniff(r, res); err != nil {
		res.Body.Close()
		return nil, err
	}
	res.Type = Basic
	if r.Mode == CORS && !r.sameOrigin() && httpURL(r.URL) {
		res.Type = CORSResponse
		res.Header = exposed(res.Header, r.Credentials == Include)
	}
	res.Header.Del("Set-Cookie")
	res.Header.Del("Set-Cookie2")
	return res, nil
}

// opaqueBody restricts what an element can bring into the process.
func opaqueBody(res *Response, destination Destination) (*Response, error) {
	m := res.MIME
	if m == "" {
		m = mediaType(res.Header.Get("Content-Type"))
	}
	style := destination == "style"
	if destination == "image" && !strings.HasPrefix(m, "image/") || style && m != "text/css" {
		res.Body.Close()
		return nil, ErrBlocked
	}
	if destination != "image" && !style && !javascript(m) {
		for _, no := range []string{"html", "json", "xml", "pdf", "zip", "gzip", "multipart", "protobuf", "msword", "octet-stream"} {
			if strings.Contains(m, no) {
				res.Body.Close()
				return nil, ErrBlocked
			}
		}
		if err := blockData(res); err != nil || res.Status == http.StatusPartialContent {
			res.Body.Close()
			return nil, ErrBlocked
		}
	}
	return &Response{Type: Opaque, Status: res.Status, MIME: m, Header: http.Header{"Content-Type": res.Header.Values("Content-Type")}, Body: res.Body}, nil
}

func mediaType(s string) string {
	essence, _, _ := strings.Cut(s, ";")
	major, minor, ok := strings.Cut(strings.TrimSpace(essence), "/")
	if !ok || !token(major) || !token(strings.TrimRight(minor, " \t")) {
		return ""
	}
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(essence), " \t"))
}

// JavaScriptMIME reports whether a content type identifies a script.
func JavaScriptMIME(kind string) bool {
	return javascript(mediaType(kind))
}

func javascript(m string) bool {
	switch m {
	case "text/javascript", "application/javascript", "application/ecmascript", "text/ecmascript", "text/jscript", "text/livescript", "application/x-javascript", "application/x-ecmascript", "text/x-javascript", "text/x-ecmascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2", "text/javascript1.3", "text/javascript1.4", "text/javascript1.5":
		return true
	}
	return false
}

func sniff(r *Request, res *Response) error {
	var m string
	for _, value := range res.Header.Values("Content-Type") {
		if t := mediaType(value); t != "" && t != "*/*" {
			m = t
		}
	}
	flag, _, _ := strings.Cut(res.Header.Get("X-Content-Type-Options"), ",")
	nosniff := strings.EqualFold(strings.TrimSpace(flag), "nosniff")
	switch r.Destination {
	case "script", "worker", "sharedworker", "serviceworker", "audioworklet", "paintworklet":
		if nosniff && !javascript(m) || strings.HasPrefix(m, "image/") || strings.HasPrefix(m, "audio/") || strings.HasPrefix(m, "video/") || m == "text/csv" {
			return ErrMIME
		}
	case "style":
		if nosniff && m != "text/css" {
			return ErrMIME
		}
	}
	if !nosniff && r.Method != "HEAD" && (m == "" || m == "unknown/unknown" || m == "application/unknown" || m == "*/*" || m == "text/plain" || r.Destination == "image") {
		buf := bufio.NewReaderSize(res.Body, 512)
		res.Body = &bufferedBody{buf, res.Body}
		// A short first read must not stall a streaming response.
		_, err := buf.Peek(1)
		data, _ := buf.Peek(min(512, buf.Buffered()))
		if err != nil && err != io.EOF {
			return err
		}
		detected := mediaType(http.DetectContentType(data))
		if m == "text/plain" {
			if bytes.IndexFunc(data, func(r rune) bool { return r <= 8 || r == 11 || r > 13 && r < 32 }) >= 0 {
				m = detected
			}
		} else if r.Destination != "image" || strings.HasPrefix(detected, "image/") || m == "" {
			m = detected
		}
	}
	res.MIME = m
	return nil
}
