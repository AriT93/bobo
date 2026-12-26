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
		{true, "::ffff:127.0.0.1 ::ffff:100.64.0.1 ::10.0.0.1 64:ff9b::192.168.0.1 64:ff9b:1:ac10:0:100:: 2002:7f00:1::1"},
		{false, "::ffff:8.8.8.8 ::8.8.8.8 64:ff9b::8.8.8.8 64:ff9b:1:808:8:800:: 2002:808:808::1"},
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
	if doc.AddressSpace != AddressLocal {
		t.Fatal("direct peer")
	}
	cached, _ := read(t, c, Request{URL: doc.URL})
	if cached.AddressSpace != AddressUnknown {
		t.Fatal("cache hit")
	}
	r := Request{URL: parse(t, s.URL+"/next"), Origin: doc.URL.Origin()}
	reject(t, c, r, ErrBlocked)
	r.InitiatorAddressSpace = AddressPublic
	reject(t, c, r, ErrBlocked)
	r.InitiatorAddressSpace = doc.AddressSpace
	res, _ := read(t, c, r)
	if !res.Redirected || res.AddressSpace != AddressLocal {
		t.Fatal("same-origin redirect")
	}
	r.URL = parse(t, s.URL+"/other")
	reject(t, c, r, ErrBlocked)
	r.URL = parse(t, other.URL)
	reject(t, c, r, ErrBlocked)
	if hits.Load() != 0 {
		t.Fatal("different local origin reached")
	}
	r.URL = doc.URL
	deny := New(Config{Policy: func(context.Context, Connection) error { return ErrBlocked }})
	reject(t, deny, r, ErrBlocked)
}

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
	conn.IP = netip.MustParseAddr("127.0.0.1")
	if c.allowed(t.Context(), &r, conn) {
		t.Fatal("rebound address")
	}
	r.InitiatorAddressSpace = AddressLocal
	if !c.allowed(t.Context(), &r, conn) {
		t.Fatal("local document")
	}
	r.tainted = true
	if c.allowed(t.Context(), &r, conn) {
		t.Fatal("cross-origin redirect returned to local origin")
	}
}
