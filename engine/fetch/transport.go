package fetch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	neturl "net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/url"
)

// Connection identifies a proposed dial. For proxy connections Host and IP
// describe the proxy. The target is checked separately before proxying.
//
// IP is the zero Addr, so IP.IsValid is false, for a target that only the
// proxy can resolve. Its address is unknown.
type Connection struct {
	Origin string
	Host   string
	IP     netip.Addr
	Proxy  bool
}

// Policy can veto any resolved address, and any target that is left to the
// proxy to resolve. An error denies it.
type Policy func(context.Context, Connection) error

func isIP(host string) bool { return net.ParseIP(strings.Trim(host, "[]")) != nil }

func matches(pattern, origin string) bool {
	scheme, rest, ok := strings.Cut(strings.ToLower(pattern), "://")
	if !ok || (scheme != "http" && scheme != "https") || strings.ContainsAny(rest, "/?#@ ") {
		return false
	}
	suffix, wild := strings.CutPrefix(rest, "*.")
	if wild {
		rest = "x." + suffix
	}
	u, err := url.Parse(scheme+"://"+rest, nil)
	if err != nil {
		return false
	}
	if !wild {
		return u.Origin() == origin
	}
	tail := strings.TrimPrefix(u.Origin(), scheme+"://x")
	return strings.HasPrefix(origin, scheme+"://") && strings.HasSuffix(origin, tail) && len(origin) > len(scheme+"://")+len(tail)
}

// LocalError reports a request refused by the local network rule. It
// matches ErrBlocked.
type LocalError struct {
	// Origin needs a LocalAccess grant for the request to pass.
	Origin string
}

func (e *LocalError) Error() string {
	return "fetch blocked: local network access from " + e.Origin
}

func (e *LocalError) Unwrap() error { return ErrBlocked }

func (c *Client) granted(origin string) bool {
	c.grants.RLock()
	defer c.grants.RUnlock()
	for _, pattern := range c.config.LocalAccess {
		if matches(pattern, origin) {
			return true
		}
	}
	return false
}

func (c *Client) allowed(ctx context.Context, r *Request, conn Connection) bool {
	return (c.config.Policy == nil || c.config.Policy(ctx, conn) == nil) && c.localRule(r, conn) == ""
}

// localRule returns the origin that lacks a grant to make conn, or "".
func (c *Client) localRule(r *Request, conn Connection) string {
	if conn.Proxy || !local(conn.Host, conn.IP) {
		return ""
	}

	need := AddressLocal
	if loopbackTarget(conn.Host, conn.IP) {
		need = AddressLoopback
	}
	if r.guard != "" && r.guardSpace < need && !c.granted(r.guard) {
		return r.guard
	}
	for _, e := range r.Embedders {
		if e.Space < need && !c.granted(e.Origin) {
			return e.Origin
		}
	}
	if conn.Origin == "" || r.InitiatorAddressSpace >= need || c.granted(conn.Origin) {
		return ""
	}
	return conn.Origin
}

// errNotFound is a definite answer that a name does not exist here.
var errNotFound = fmt.Errorf("%w: name not found", ErrNetwork)

// byName decides whether a proxy may resolve a target that the local
// resolver does not know.
func (c *Client) byName(ctx context.Context, r *Request, host string) error {
	if !proxyName(host) {
		return errNotFound
	}
	vetoed := c.config.Policy != nil && c.config.Policy(ctx, Connection{Origin: r.initiatorOrigin, Host: host}) != nil
	// With no address to judge, a name that looks local needs a grant for
	// the page that started the request, whatever its address space.
	if localName(host) {
		origins := []string{r.guard, r.initiatorOrigin}
		for _, e := range r.Embedders {
			origins = append(origins, e.Origin)
		}
		for _, origin := range origins {
			if origin != "" && !c.granted(origin) {
				return &LocalError{Origin: origin}
			}
		}
	}
	if vetoed {
		return ErrBlocked
	}
	r.pinned = AddressUnknown
	return nil
}

func (c *Client) resolve(ctx context.Context, r *Request, host string, proxy bool) ([]netip.Addr, error) {
	lookup := c.config.LookupIP
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound && !dns.IsTimeout && !dns.IsTemporary {
			return nil, failure(ctx, errNotFound)
		}
		return nil, failure(ctx, ErrNetwork)
	}
	var allowed []netip.Addr
	refused := ""
	for _, ip := range ips {
		ip = ip.Unmap()
		conn := Connection{Origin: r.initiatorOrigin, Host: host, IP: ip, Proxy: proxy}
		if c.allowed(ctx, r, conn) {
			allowed = append(allowed, ip)
		} else if o := c.localRule(r, conn); o != "" {
			refused = o
		}
	}
	if len(allowed) == 0 {
		if refused != "" {
			return nil, failure(ctx, &LocalError{Origin: refused})
		}
		return nil, failure(ctx, ErrBlocked)
	}
	if !proxy {
		r.pinned = AddressSpaceOf(allowed[0])
	}
	return allowed, nil
}

// Use a fresh transport for each hop. This keeps pooled connections from
// bypassing an origin grant or a policy change.
func (c *Client) transport(req *http.Request, r *Request) (*http.Transport, error) {
	choose := c.config.Proxy
	if choose == nil {
		choose = http.ProxyFromEnvironment
	}
	proxy, err := choose(req)
	if err != nil {
		return nil, ErrNetwork
	}
	return c.pinnedTransport(req, r, proxy)
}

func (c *Client) pinnedTransport(req *http.Request, r *Request, proxy *neturl.URL) (*http.Transport, error) {
	ctx := req.Context()
	host := req.URL.Hostname()
	if proxy != nil && proxy.Scheme != "http" && proxy.Scheme != "https" && proxy.Scheme != "socks5" && proxy.Scheme != "socks5h" {
		return nil, ErrBlocked
	}
	ips, err := c.resolve(ctx, r, host, false)
	// Some networks resolve public names only at the proxy. socks5, unlike
	// socks5h, asks for local resolution.
	unresolved := errors.Is(err, errNotFound) && proxy != nil && proxy.Scheme != "socks5"
	if unresolved {
		err = failure(ctx, c.byName(ctx, r, host))
	}
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		DisableKeepAlives:      true,
		DisableCompression:     true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  c.config.HeaderTimeout,
		MaxResponseHeaderBytes: 1 << 20,
	}
	var proxyTLS string
	if proxy != nil {
		// Pin the target even for CONNECT. Preserve the original Host and SNI.
		// An unresolved target goes to the proxy by name.
		if !unresolved {
			port := req.URL.Port()
			if port == "" {
				if req.URL.Scheme == "https" {
					port = "443"
				} else {
					port = "80"
				}
			}
			req.URL.Host = net.JoinHostPort(ips[0].String(), port)
		}
		if proxy.Scheme == "https" {
			// The proxy and the origin need independent TLS server names.
			proxyTLS = proxy.Hostname()
			copy := *proxy
			copy.Scheme = "http"
			if copy.Port() == "" {
				copy.Host = net.JoinHostPort(proxyTLS, "443")
			}
			proxy = &copy
		}
		if req.URL.Scheme == "https" {
			tr.TLSClientConfig = &tls.Config{ServerName: host}
		} else if proxy.Scheme == "http" && !unresolved {
			// net/http normally constructs the absolute URI from Host.
			req.URL.Opaque = "//" + req.URL.Host + req.URL.EscapedPath()
		}
		tr.Proxy = http.ProxyURL(proxy)
		ips, err = c.resolve(ctx, r, proxy.Hostname(), true)
		if err != nil {
			return nil, err
		}
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ErrNetwork
		}
		dialer := net.Dialer{Timeout: 10 * time.Second}
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err != nil {
				continue
			}
			if proxyTLS == "" {
				return conn, nil
			}
			secure := tls.Client(conn, &tls.Config{ServerName: proxyTLS})
			tlsCtx, cancel := context.WithTimeout(ctx, tr.TLSHandshakeTimeout)
			err = secure.HandshakeContext(tlsCtx)
			cancel()
			if err == nil {
				return secure, nil
			}
			conn.Close()
		}
		return nil, ErrNetwork
	}
	return tr, nil
}

func (c *Client) send(ctx context.Context, r *Request, method string, h http.Header) (*Response, error) {
	var body io.Reader
	if method == r.Method && h.Get("Access-Control-Request-Method") == "" {
		body = r.Body
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL.Serialize(true), body)
	if err != nil {
		return nil, ErrRequest
	}
	req.Header = h
	req.GetBody = nil
	tr, err := c.transport(req, r)
	if err != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, err
	}
	return roundTrip(tr, req, r)
}

// The resolver can return several addresses. Only the connected peer
// determines the document's address space.
func roundTrip(tr *http.Transport, req *http.Request, r *Request) (*Response, error) {
	ctx := req.Context()
	var connected atomic.Pointer[netip.Addr]
	if tr.Proxy == nil {
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
			peer, ok := info.Conn.RemoteAddr().(*net.TCPAddr)
			if !ok {
				return
			}
			addr := peer.AddrPort().Addr()
			connected.Store(&addr)
		}}
		req = req.WithContext(httptrace.WithClientTrace(ctx, trace))
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return nil, failure(ctx, ErrNetwork)
	}
	var ip netip.Addr
	if addr := connected.Load(); addr != nil {
		ip = *addr
	}
	return &Response{peer: ip, AddressSpace: AddressSpaceOf(ip), URL: r.URL, Status: resp.StatusCode, StatusText: reasonPhrase(resp), Header: resp.Header, Body: resp.Body}, nil
}

func reasonPhrase(r *http.Response) string {
	_, text, _ := strings.Cut(r.Status, " ")
	return text
}
