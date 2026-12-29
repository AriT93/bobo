package fetch

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
)

func (c *Client) scheme(ctx context.Context, r *Request) (*Response, error) {
	if r.Method != "GET" {
		return nil, ErrRequest
	}
	res := &Response{URL: r.URL, Status: 200, Header: make(http.Header)}
	var contentType string
	var err error
	switch r.URL.Protocol() {
	case "data:":
		var data []byte
		data, contentType, err = parseData(r.URL.Serialize(true), c.config.MaxBody)
		if err != nil {
			return nil, err
		}
		res.Body = io.NopCloser(bytes.NewReader(data))
	case "about:":
		if r.URL.Pathname() != "blank" {
			return nil, ErrBlocked
		}
		res.Body = http.NoBody
		contentType = "text/html;charset=utf-8"
	case "blob:":
		if c.config.Blobs == nil || !r.sameOrigin() && !(r.Origin == "null" && r.URL.Origin() == "null") {
			return nil, ErrBlocked
		}
		res.Body, contentType, err = c.config.Blobs.OpenBlob(ctx, r.URL, r.Origin)
		if err != nil || res.Body == nil {
			if res.Body != nil {
				res.Body.Close()
			}
			return nil, failure(ctx, ErrNetwork)
		}
	case "file:":
		if !r.AllowFile || r.Origin != "" || r.Initiator != "" || r.Referrer != nil || r.SecureContext || r.URL.Hostname() != "" {
			return nil, ErrBlocked
		}
		path, err := neturl.PathUnescape(r.URL.Pathname())
		if err != nil {
			return nil, ErrRequest
		}
		path = filepath.FromSlash(path)
		if filepath.Separator == '\\' && len(path) > 2 && path[2] == ':' {
			path = path[1:]
		}
		if !filepath.IsAbs(path) || strings.HasPrefix(path, string(filepath.Separator)+string(filepath.Separator)) {
			return nil, ErrBlocked
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, ErrBlocked
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, ErrNetwork
		}
		info, err = f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			f.Close()
			return nil, ErrBlocked
		}
		res.Body = f
		contentType = mime.TypeByExtension(filepath.Ext(path))
	default:
		return nil, ErrBlocked
	}
	if contentType != "" {
		res.Header.Set("Content-Type", contentType)
	}
	res.Body = bounded(ctx, res.Body, c.config.MaxBody)
	return c.finish(ctx, r, res)
}

func parseData(raw string, limit int64) ([]byte, string, error) {
	meta, body, ok := strings.Cut(strings.TrimPrefix(raw, "data:"), ",")
	if !ok {
		return nil, "", ErrRequest
	}
	meta = strings.Trim(meta, " \t\n\r\f")
	i := strings.LastIndexByte(meta, ';')
	encoded := i >= 0 && strings.EqualFold(strings.TrimLeft(meta[i+1:], " "), "base64")
	if encoded {
		meta = meta[:i]
	}
	if strings.HasPrefix(meta, ";") {
		meta = "text/plain" + meta
	}
	if mediaType(meta) == "" {
		meta = "text/plain;charset=US-ASCII"
	}
	var data []byte
	for i := 0; i < len(body); i++ {
		b := body[i]
		if b == '%' && i+2 < len(body) {
			if decoded, err := neturl.PathUnescape(body[i : i+3]); err == nil {
				b = decoded[0]
				i += 2
			}
		}
		if encoded && strings.IndexByte(" \t\n\r\f", b) >= 0 {
			continue
		}
		data = append(data, b)
		if !encoded && int64(len(data)) > limit || encoded && int64(len(data))/4*3 > limit+2 {
			return nil, "", ErrTooLarge
		}
	}
	if encoded {
		decoder := base64.RawStdEncoding
		if len(data)%4 == 0 {
			decoder = base64.StdEncoding
		}
		n, err := decoder.Decode(data, data)
		if err != nil {
			return nil, "", ErrRequest
		}
		data = data[:n]
	}
	if int64(len(data)) > limit {
		return nil, "", ErrTooLarge
	}
	return data, meta, nil
}

// ParseDataURL decodes a data URL using the same rules and limit as fetch.
func ParseDataURL(raw string, limit int64) ([]byte, string, error) {
	return parseData(raw, limit)
}
