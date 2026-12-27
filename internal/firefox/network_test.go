package firefox

import (
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

func TestLocalHost(t *testing.T) {
	for _, tc := range []struct {
		host  string
		local bool
	}{
		{"0.0.0.1", true}, {"0.255.255.255", true}, {"1.0.0.0", false},
		{"100.63.255.255", false}, {"100.64.0.0", true}, {"100.127.255.255", true}, {"100.128.0.0", false},
		{"198.17.255.255", false}, {"198.18.0.0", true}, {"198.19.255.255", true}, {"198.20.0.0", false},
		{"239.255.255.255", true}, {"240.0.0.0", true}, {"255.255.255.255", true},
		{"127.0.0.1", true}, {"[::1]", true}, {"[::ffff:100.64.0.1]", true},
		{"localhost.", true}, {"app.localhost", true}, {"printer.local", true},
		{"127.0.0.1.nip.io", false}, {"example.org", false}, {"8.8.8.8", false},
	} {
		if got := localHost("http://" + tc.host + ":80/"); got != tc.local {
			t.Errorf("%s: local=%v, want %v", tc.host, got, tc.local)
		}
	}
}

func TestLocalAccess(t *testing.T) {
	const loopback = "http://127.0.0.1:8000"
	const local = "http://192.168.1.2:8000"
	const public = "https://public.example"
	events := make(chan engine.Event, 8)
	g := &group{host: &host{}, opts: engine.Options{OnEvent: func(e engine.Event) { events <- e }}, reported: map[string]bool{}, allowed: map[string]bool{}}
	page := &tab{group: g, id: "page"}
	for _, tc := range []struct {
		source, dest string
		blocked      bool
	}{
		{loopback, "http://127.0.0.1:3000", false},
		{loopback, local, false},
		{"http://app.localhost", loopback, false},
		{"http://[::1]", local, false},
		{local, "http://10.1.2.3:9000", false},
		{local, loopback, true},
		{public, local, true},
		{public, loopback, true},
		{"http://127.0.0.1.nip.io", loopback, true},
		{"http://site.local", loopback, true},
		{"", loopback, true},
		{public, "https://other.example", false},
	} {
		page.origin = tc.source
		req := bidi.NetworkEvent{Context: page.id, Request: bidi.Request{URL: tc.dest}}
		if got := page.block(req, false); got != tc.blocked {
			t.Errorf("%s -> %s: blocked=%v, want %v", tc.source, tc.dest, got, tc.blocked)
		}
	}
	select {
	case e := <-events:
		if e.Kind != engine.EventLocalAccess {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("missing local access event")
	}
	page.origin = public
	req := bidi.NetworkEvent{Context: page.id, Request: bidi.Request{URL: loopback, Destination: "document"}}
	if !page.block(req, true) {
		t.Error("public page navigated to loopback")
	}
	page.direct = true
	page.directOrigin = loopback
	if page.block(req, true) {
		t.Error("user navigation blocked")
	}
	req.RedirectCount = 1
	if !page.block(req, true) {
		t.Error("redirect inherited direct access")
	}
	g.allowed[public] = true
	if page.block(req, false) {
		t.Error("grant ignored")
	}
}
