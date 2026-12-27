package fetch

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Upgrade opens a WebSocket connection with the rules of a request of a script.
// r.URL has the scheme http or https in the place of ws or wss. The mixed
// content rule, r.Allow, cookies and the rules for address spaces are those of
// Do. There is no CORS, so the server must check the Origin header, and there
// are no redirects. The caller does the framing and closes the connection.
func (c *Client) Upgrade(ctx context.Context, r Request, protocols []string) (io.ReadWriteCloser, string, error) {
	r.Method, r.Mode, r.Credentials, r.Cache, r.Redirect, r.Body = "GET", CORS, Include, NoStore, Follow, nil
	r.Header = http.Header{}
	if err := r.init(); err != nil {
		return nil, "", err
	}
	if !httpURL(r.URL) || r.Origin == "" {
		return nil, "", ErrRequest
	}
	for _, p := range protocols {
		if !token(p) {
			return nil, "", ErrRequest
		}
	}
	if err := mixed(&r); err != nil {
		return nil, "", err
	}
	if r.Allow != nil && !r.Allow(r.URL, false) {
		return nil, "", ErrBlocked
	}
	if !r.sameOrigin() {
		r.tainted = true
	}
	if r.TopLevelSite != Site(r.URL) {
		r.CrossSite = true
	}
	r.pinned = AddressUnknown
	var key [16]byte
	rand.Read(key[:])
	nonce := base64.StdEncoding.EncodeToString(key[:])
	h := c.headers(&r)
	h.Del("Accept-Encoding")
	h.Set("Origin", r.Origin)
	h.Set("Connection", "Upgrade")
	h.Set("Upgrade", "websocket")
	h.Set("Sec-WebSocket-Version", "13")
	h.Set("Sec-WebSocket-Key", nonce)
	if len(protocols) > 0 {
		h.Set("Sec-WebSocket-Protocol", strings.Join(protocols, ", "))
	}
	res, err := c.send(ctx, &r, "GET", h)
	if err != nil {
		return nil, "", failure(ctx, err)
	}
	fail := func() (io.ReadWriteCloser, string, error) {
		res.Body.Close()
		return nil, "", ErrNetwork
	}
	sum := sha1.Sum([]byte(nonce + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	protocol := res.Header.Get("Sec-WebSocket-Protocol")
	conn, ok := res.Body.(io.ReadWriteCloser)
	if !ok || res.Status != http.StatusSwitchingProtocols || !strings.EqualFold(res.Header.Get("Upgrade"), "websocket") ||
		res.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) ||
		len(res.Header.Values("Sec-WebSocket-Extensions")) > 0 ||
		(protocol == "") != (len(protocols) == 0) || protocol != "" && !slices.Contains(protocols, protocol) {
		return fail()
	}
	if r.credentials() && len(res.Header.Values("Set-Cookie")) > 0 {
		if c.config.Jar.SetCookies(r.URL, res.Header.Values("Set-Cookie"), r.cookies()) != nil {
			return fail()
		}
	}
	return conn, protocol, nil
}
