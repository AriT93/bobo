package fetch

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAddressRanges(t *testing.T) {
	for _, test := range []struct {
		local     bool
		addresses string
	}{
		{true, "0.0.0.0 0.255.255.255 10.0.0.0 10.255.255.255 100.64.0.0 100.127.255.255"},
		{false, "1.0.0.0 9.255.255.255 11.0.0.0 100.63.255.255 100.128.0.0"},
		{true, "127.0.0.0 127.255.255.255 169.254.0.0 169.254.255.255 172.16.0.0 172.31.255.255"},
		{false, "126.255.255.255 128.0.0.0 169.253.255.255 169.255.0.0 172.15.255.255 172.32.0.0"},
		{true, "192.0.0.0 192.0.0.255 192.168.0.0 192.168.255.255 198.18.0.0 198.19.255.255"},
		{false, "191.255.255.255 192.0.1.0 192.167.255.255 192.169.0.0 198.17.255.255 198.20.0.0"},
		{true, "224.0.0.0 239.255.255.255 240.0.0.0 255.255.255.255"},
		{false, "223.255.255.255"},
		{false, "192.0.1.255 192.0.3.0 192.88.98.255 192.88.100.0 198.51.99.255 198.51.101.0 203.0.112.255 203.0.114.0"},
		{true, "192.0.2.1 192.88.99.1 198.51.100.1 203.0.113.1 :: ::1 fe80::1%en0 febf::1 fc00:: fdff::1 ff02::1%en0 2001:db8::1 3fff::1"},
		{false, "2001:4860::1 2606:4700::1%en0 2001:db7::1 2001:db9::1 3ffe::1 2001:ffff::1 2001:0:808:808:0:0:f7f7:f7f7"},
		{true, "::ffff:127.0.0.1 ::ffff:100.64.0.1 ::10.0.0.1 64:ff9b::192.168.0.1 64:ff9b:1:ac10:0:100:: 64:ff9b:1:808:8:800:: 2002:7f00:1::1"},
		{false, "::ffff:8.8.8.8 ::8.8.8.8 64:ff9b::8.8.8.8 2002:808:808::1"},
		{true, "2001:0:808:808:0:0:80ff:fffe 2001:0:a00:1:0:0:f7f7:f7f7"},
		{false, "2001:1::1 2003::1"},
	} {
		for _, raw := range strings.Fields(test.addresses) {
			if got := local("example.com", netip.MustParseAddr(raw)); got != test.local {
				t.Errorf("%s: local=%v", raw, got)
			}
		}
	}
}

func TestUnspecifiedTarget(t *testing.T) {
	var hits atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	target := parse(t, s.URL)
	target.SetHostname("0.0.0.0")
	if target.Hostname() != "0.0.0.0" {
		t.Fatal("target")
	}
	c := New(Config{})
	for _, origin := range []string{"http://evil.example", "null"} {
		reject(t, c, Request{URL: target, Origin: origin}, ErrBlocked)
	}
	if hits.Load() != 0 {
		t.Fatal("unspecified address reached listener")
	}
}

func TestLocalDocument(t *testing.T) {
	var hits atomic.Int32
	other := server(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/next":
			http.Redirect(w, r, "/resource", http.StatusFound)
		case "/other":
			http.Redirect(w, r, other.URL, http.StatusFound)
		default:
			w.Header().Set("Cache-Control", "max-age=60")
		}
	})
	cache, _ := NewCache(8192, "")
	c := New(Config{Cache: cache})
	doc, _ := read(t, c, Request{URL: parse(t, s.URL)})
	if doc.AddressSpace != AddressLoopback {
		t.Fatal("direct peer")
	}
	cached, _ := read(t, c, Request{URL: doc.URL})
	if cached.AddressSpace != AddressLoopback {
		t.Fatal("cache hit")
	}
	r := Request{URL: parse(t, s.URL+"/next"), Origin: doc.URL.Origin()}
	for _, space := range []AddressSpace{AddressUnknown, AddressPublic, AddressLocal} {
		r.InitiatorAddressSpace = space
		reject(t, c, r, ErrBlocked)
	}
	r.InitiatorAddressSpace = doc.AddressSpace
	res, _ := read(t, c, r)
	if !res.Redirected || res.AddressSpace != AddressLoopback {
		t.Fatal("same-origin redirect")
	}
	// Another port on this computer: by redirect and directly.
	r = Request{URL: parse(t, s.URL+"/other"), Origin: doc.URL.Origin(), InitiatorAddressSpace: doc.AddressSpace, Mode: Navigate}
	read(t, c, r)
	r.URL = parse(t, other.URL)
	r.Method = "POST"
	read(t, c, r)
	if hits.Load() != 2 {
		t.Fatal("page to API on another port", hits.Load())
	}
	r.URL = doc.URL
	deny := New(Config{Policy: func(context.Context, Connection) error { return ErrBlocked }})
	reject(t, deny, r, ErrBlocked)
}

func TestAddressSpacePairs(t *testing.T) {
	c := New(Config{})
	const origin = "http://page.example"
	for _, target := range []struct {
		host, ip string
		min      AddressSpace // least initiator space that passes
	}{
		{"a.example", "8.8.8.8", AddressUnknown},
		{"a.example", "10.0.0.1", AddressLocal},
		{"a.example", "169.254.0.1", AddressLocal},
		{"a.example", "fd00::1", AddressLocal},
		{"host.local", "8.8.8.8", AddressLocal},
		{"a.example", "127.0.0.1", AddressLoopback},
		{"a.example", "::1", AddressLoopback},
		{"a.example", "::ffff:127.0.0.1", AddressLoopback},
		{"a.example", "0.0.0.0", AddressLoopback},
		{"a.example", "64:ff9b::7f00:1", AddressLoopback},
		{"localhost", "8.8.8.8", AddressLoopback},
	} {
		for _, from := range []AddressSpace{AddressUnknown, AddressPublic, AddressLocal, AddressLoopback} {
			// The URL's own origin gives no extra reach.
			r := &Request{URL: parse(t, origin), InitiatorAddressSpace: from}
			conn := Connection{Origin: origin, Host: target.host, IP: netip.MustParseAddr(target.ip)}
			if got := c.allowed(t.Context(), r, conn); got != (from >= target.min) {
				t.Errorf("space %d to %s %s: allowed=%v", from, target.host, target.ip, got)
			}
		}
	}
	for ip, want := range map[string]AddressSpace{"127.0.0.1": AddressLoopback, "::1": AddressLoopback,
		"10.0.0.1": AddressLocal, "8.8.8.8": AddressPublic} {
		if got := AddressSpaceOf(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: space %d", ip, got)
		}
	}
}

// A document connected to a public address keeps no access when its name
// later resolves to this computer or the network.
func TestRebinding(t *testing.T) {
	c := New(Config{})
	r := Request{URL: parse(t, "http://example.org/"), Origin: "http://example.org", InitiatorAddressSpace: AddressPublic}
	if err := r.init(); err != nil {
		t.Fatal(err)
	}
	conn := Connection{Origin: r.Origin, Host: r.URL.Hostname(), IP: netip.MustParseAddr("8.8.8.8")}
	if !c.allowed(t.Context(), &r, conn) {
		t.Fatal("public address")
	}
	for _, ip := range []string{"127.0.0.1", "192.168.0.1"} {
		conn.IP = netip.MustParseAddr(ip)
		if c.allowed(t.Context(), &r, conn) {
			t.Fatal("rebound address", ip)
		}
	}
}
