package fetch

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	neturl "net/url"
	"testing"
)

// unknownNames is a resolver that knows IP literals and the proxy's address,
// and reports every other name as err.
func unknownNames(err error) func(context.Context, string, string) ([]netip.Addr, error) {
	return func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if ip, e := netip.ParseAddr(host); e == nil {
			return []netip.Addr{ip}, nil
		}
		return nil, err
	}
}

var noSuchHost = &net.DNSError{Err: "no such host", IsNotFound: true}

// named is a Client behind a proxy of the given scheme, whose local resolver
// fails with err.
func named(config Config, proxy string, err error) *Client {
	u, _ := neturl.Parse(proxy)
	config.Proxy = func(*http.Request) (*neturl.URL, error) { return u, nil }
	c := New(config)
	c.config.LookupIP = unknownNames(err)
	return c
}

func get(t *testing.T, c *Client, r Request) error {
	t.Helper()
	res, err := c.Do(t.Context(), r)
	if err == nil {
		res.Body.Close()
		if res.AddressSpace != AddressUnknown {
			t.Error("address space", res.AddressSpace)
		}
	}
	return err
}

func TestProxyResolvesName(t *testing.T) {
	var seen []string
	proxy := server(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.RequestURI+" "+r.Host)
		io.WriteString(w, "ok")
	})
	var asked []Connection
	c := named(Config{Policy: func(_ context.Context, conn Connection) error {
		if !conn.Proxy {
			asked = append(asked, conn)
		}
		return nil
	}}, proxy.URL, noSuchHost)
	if err := get(t, c, Request{URL: parse(t, "http://www.example.com:8080/a?b"), Mode: Navigate}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "http://www.example.com:8080/a?b www.example.com:8080" {
		t.Fatal(seen)
	}
	if len(asked) != 1 || asked[0].Host != "www.example.com" || asked[0].IP.IsValid() {
		t.Fatal(asked)
	}
}

func TestProxyConnectByName(t *testing.T) {
	var seen []string
	proxy := server(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.RequestURI)
		w.WriteHeader(http.StatusForbidden)
	})
	// The tunnel is refused. What was asked for is what matters.
	c := named(Config{}, proxy.URL, noSuchHost)
	if err := get(t, c, Request{URL: parse(t, "https://www.example.com/"), Mode: Navigate}); !errors.Is(err, ErrNetwork) {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "CONNECT www.example.com:443" {
		t.Fatal(seen)
	}
}

// socks serves one SOCKS5 connect per connection and reports the target.
func socks(t *testing.T) (address string, targets <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	seen := make(chan string, 4)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				buf := make([]byte, 512)
				// Greeting, then the connect request with a domain name.
				if _, err := io.ReadFull(conn, buf[:2]); err != nil {
					return
				}
				io.ReadFull(conn, buf[:buf[1]])
				conn.Write([]byte{5, 0})
				if _, err := io.ReadFull(conn, buf[:5]); err != nil || buf[3] != 3 {
					seen <- "address type"
					return
				}
				n := int(buf[4])
				io.ReadFull(conn, buf[:n+2])
				seen <- string(buf[:n])
			}()
		}
	}()
	return l.Addr().String(), seen
}

func TestSOCKSResolution(t *testing.T) {
	address, targets := socks(t)
	req := func() Request { return Request{URL: parse(t, "http://www.example.com/"), Mode: Navigate} }
	// socks5 resolves locally, so an unknown name never reaches the proxy.
	if err := get(t, named(Config{}, "socks5://"+address, noSuchHost), req()); !errors.Is(err, ErrNetwork) {
		t.Fatal(err)
	}
	select {
	case got := <-targets:
		t.Fatal("socks5 asked for", got)
	default:
	}
	// The stand-in hangs up after the request.
	get(t, named(Config{}, "socks5h://"+address, noSuchHost), req())
	select {
	case got := <-targets:
		if got != "www.example.com" {
			t.Fatal(got)
		}
	default:
		t.Fatal("socks5h did not ask")
	}
}

func TestProxyNameRefusals(t *testing.T) {
	var reached int
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	t.Cleanup(proxy.Close)
	const page = "http://page.example"
	fromPage := func(target string) Request {
		return Request{URL: parse(t, target), Origin: page, Mode: Navigate}
	}
	passes := func(c *Client, r Request) {
		t.Helper()
		before := reached
		if err := get(t, c, r); err != nil || reached != before+1 {
			t.Error(r.URL.Href(), err)
		}
	}
	blocked := func(c *Client, r Request, want error) {
		t.Helper()
		before := reached
		if err := get(t, c, r); !errors.Is(err, want) || reached != before {
			t.Error(r.URL.Href(), err)
		}
	}
	open := named(Config{}, proxy.URL, noSuchHost)
	granted := named(Config{LocalAccess: []string{page}}, proxy.URL, noSuchHost)

	// Only a definite not-found answer goes to the proxy.
	public := "http://www.example.com/"
	passes(open, fromPage(public))
	for _, err := range []error{
		&net.DNSError{Err: "timeout", IsTimeout: true},
		&net.DNSError{Err: "server misbehaving", IsTemporary: true},
		&net.DNSError{Err: "both", IsNotFound: true, IsTimeout: true},
		errors.New("no such host"),
	} {
		blocked(named(Config{}, proxy.URL, err), fromPage(public), ErrNetwork)
	}

	// Names of one network need a grant for a page, not for the user.
	for _, host := range []string{"wiki", "wiki.", "printer.local", "db.internal", "nas.home.arpa", "NAS.LAN"} {
		target := "http://" + host + "/"
		var local *LocalError
		if _, err := open.Do(t.Context(), fromPage(target)); !errors.As(err, &local) || local.Origin != page {
			t.Error(host, err)
		}
		blocked(open, fromPage(target), ErrBlocked)
		passes(granted, fromPage(target))
		passes(open, Request{URL: parse(t, target), Mode: Navigate})
		// A local page gets no further: the address is unknown.
		r := fromPage(target)
		r.InitiatorAddressSpace = AddressLoopback
		blocked(open, r, ErrBlocked)
	}

	// Policy decides about an unknown address too.
	veto := named(Config{LocalAccess: []string{page}, Policy: func(_ context.Context, conn Connection) error {
		if !conn.IP.IsValid() {
			return ErrBlocked
		}
		return nil
	}}, proxy.URL, noSuchHost)
	blocked(veto, fromPage(public), ErrBlocked)
	passes(veto, fromPage("http://8.8.8.8/"))

	// Localhost names keep needing to resolve here.
	loopback := named(Config{LocalAccess: []string{page}}, proxy.URL, nil)
	loopback.config.LookupIP = answer("127.0.0.1")
	for _, host := range []string{"localhost", "a.localhost", "localhost."} {
		blocked(granted, fromPage("http://"+host+"/"), ErrNetwork)
		passes(loopback, fromPage("http://"+host+"/"))
	}
	// Local addresses keep the local network rule.
	for _, host := range []string{"127.0.0.1", "0x7f.1", "2130706433", "[::1]", "[::ffff:10.0.0.1]", "10.0.0.1"} {
		blocked(open, fromPage("http://"+host+"/"), ErrBlocked)
		passes(granted, fromPage("http://"+host+"/"))
	}
	// So do names that resolve here to local addresses.
	inside := named(Config{}, proxy.URL, nil)
	inside.config.LookupIP = answer("10.0.0.1")
	blocked(inside, fromPage(public), ErrBlocked)
	allowed := named(Config{LocalAccess: []string{page}}, proxy.URL, nil)
	allowed.config.LookupIP = answer("10.0.0.1")
	passes(allowed, fromPage(public))
}

// answer resolves every name to ip, and IP literals to themselves.
func answer(ip string) func(context.Context, string, string) ([]netip.Addr, error) {
	return func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if own, err := netip.ParseAddr(host); err == nil {
			return []netip.Addr{own}, nil
		}
		return []netip.Addr{netip.MustParseAddr(ip)}, nil
	}
}

// A redirect from a server that only the proxy resolves has no local reach.
func TestProxyNameRedirect(t *testing.T) {
	var reached int
	proxy := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "www.example.com" {
			http.Redirect(w, r, "http://wiki/", http.StatusFound)
			return
		}
		reached++
	})
	req := func() Request {
		return Request{URL: parse(t, "http://www.example.com/"), Mode: Navigate, GuardRedirects: true}
	}
	var local *LocalError
	if err := get(t, named(Config{}, proxy.URL, noSuchHost), req()); !errors.As(err, &local) || local.Origin != "http://www.example.com" || reached != 0 {
		t.Fatal(err, reached)
	}
	if err := get(t, named(Config{LocalAccess: []string{"http://www.example.com"}}, proxy.URL, noSuchHost), req()); err != nil || reached != 1 {
		t.Fatal(err, reached)
	}
}

// Without a proxy an unknown name still fails.
func TestDirectUnknownName(t *testing.T) {
	c := New(Config{Proxy: func(*http.Request) (*neturl.URL, error) { return nil, nil }})
	c.config.LookupIP = unknownNames(noSuchHost)
	if err := get(t, c, Request{URL: parse(t, "http://www.example.com/"), Mode: Navigate}); !errors.Is(err, ErrNetwork) {
		t.Fatal(err)
	}
}

func TestProxyName(t *testing.T) {
	for _, host := range []string{"example.com", "example.com.", "xn--bcher-kva.de", "a_b.example", "1.example", "wiki", "0xg"} {
		if !proxyName(host) {
			t.Error("refused", host)
		}
	}
	for _, host := range []string{"", ".", "localhost", "A.LocalHost.", "127.0.0.1", "127.1", "0x7f.0.0.1", "a.0x", "example.123",
		"::1", "[::1]", "fe80::1%en0", "a..b", "a.b..", "a b", "a%2eb", "a*b"} {
		if proxyName(host) {
			t.Error("allowed", host)
		}
	}
}
