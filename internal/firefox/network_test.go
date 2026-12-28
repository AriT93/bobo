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
	if page.block(req, true) {
		t.Error("loopback redirect blocked")
	}
	g.allowed[public] = true
	req.RedirectCount = 0
	req.Request.Request = "after-grant"
	if page.block(req, false) {
		t.Error("grant ignored")
	}
}

// The first requests of a page can overtake the event that commits it.
func TestRequestBeforeCommit(t *testing.T) {
	const local, lan, public = "http://127.0.0.1:8000", "http://192.168.1.2", "http://public.example"
	for _, tc := range []struct {
		old, pending, referrer, dest string
		blocked                      bool
	}{
		{"", local, local + "/", local, false},
		{public, local, local + "/", local, false},
		{"", lan, lan + "/", lan, false},
		{"", lan, lan + "/", local, true},
		{"", local, "", local, true},
		{public, local, public + "/", local, true},
		{public, local, "", local, true},
		{local, public, public + "/", local, true},
		{public, public, local + "/", local, true},
	} {
		h := &host{tabs: map[string]*tab{}, frames: map[string]*frame{}}
		page := &tab{id: "page", group: &group{host: h, reported: map[string]bool{}}}
		doc := document{origin: tc.old, committed: tc.old != "", pending: tc.pending + "/"}
		page.document = doc
		h.tabs[page.id] = page
		h.frames["frame"] = &frame{parent: page.id, document: doc}
		h.frames["inner"] = &frame{parent: page.id}
		req := bidi.Request{URL: tc.dest + "/x"}
		if tc.referrer != "" {
			req.Headers = []bidi.Header{{Name: "Referer", Value: bidi.Text(tc.referrer)}}
		}
		for id, destination := range map[string]string{"page": "script", "frame": "script", "inner": "iframe"} {
			req.Destination = destination
			if got := page.block(bidi.NetworkEvent{Context: id, Request: req}, false); got != tc.blocked {
				t.Errorf("%s: %q to %q, referrer %q, request to %s: blocked=%v", id, tc.old, tc.pending, tc.referrer, tc.dest, got)
			}
		}
	}
}

func TestTypedRedirect(t *testing.T) {
	const lan = "http://192.168.1.2"
	const loop = "http://127.0.0.1"
	const public = "http://public.example"
	for _, tc := range []struct {
		source, first, next string
		blocked             bool
	}{
		{"", lan, lan, false}, {public, lan, "http://10.0.0.1", false}, {public, lan, loop, true}, {loop, public, lan, true}, {public, loop, lan, false},
	} {
		page := &tab{id: "page", group: &group{host: &host{}, reported: map[string]bool{}}, direct: true, directOrigin: tc.first}
		page.origin = tc.source
		n := bidi.NetworkEvent{Context: page.id, Request: bidi.Request{Request: "request", URL: tc.first, Destination: "document"}}
		if page.block(n, true) {
			t.Fatalf("typed %s blocked", tc.first)
		}
		n.RedirectCount = 1
		n.Request.URL = tc.next
		if got := page.block(n, true); got != tc.blocked {
			t.Errorf("%s to %s: blocked=%v", tc.first, tc.next, got)
		}
	}
}

func TestTypedAuthRetry(t *testing.T) {
	const address = "http://127.0.0.1:8000"
	t1 := &tab{id: "page", group: &group{host: &host{}, reported: map[string]bool{}}, direct: true, directOrigin: address}
	t1.origin = "https://public.example"
	n := bidi.NetworkEvent{Context: t1.id, Request: bidi.Request{Request: "auth", URL: address, Destination: "document"}}
	if t1.block(n, true) {
		t.Fatal("typed URL blocked")
	}
	t1.response = n
	t1.response.Response.Status = 401
	if t1.block(n, true) {
		t.Fatal("authentication retry blocked")
	}
	n.Request.Request = "another"
	if !t1.block(n, true) {
		t.Fatal("new request inherited the retry's authority")
	}
}

func TestFrameNavigatesTop(t *testing.T) {
	const local, public = "http://127.0.0.1:8000", "http://public.example"
	for _, framebusting := range []bool{false, true} {
		h := &host{tabs: map[string]*tab{}, frames: map[string]*frame{}, framebusting: framebusting}
		page := &tab{id: "page", group: &group{host: h, reported: map[string]bool{}}}
		page.origin, page.committed = local, true
		h.tabs[page.id] = page
		h.frames["ad"] = &frame{parent: page.id, document: document{origin: public, committed: true}}
		n := bidi.NetworkEvent{Context: page.id}
		if _, space := page.initiator(n, true); (space == page.access(local)) != framebusting {
			t.Errorf("framebusting %v: navigation has access %v", framebusting, space)
		}
	}
}

func TestOpaqueFrames(t *testing.T) {
	const local, public = "http://127.0.0.1:8000", "http://public.example"
	h := &host{tabs: map[string]*tab{}, frames: map[string]*frame{}}
	page := &tab{id: "page", group: &group{host: h, reported: map[string]bool{}}}
	page.origin, page.committed = local, true
	h.tabs[page.id] = page
	commit := func(id, url string) {
		n := bidi.NavigationEvent{Context: id, Navigation: bidi.Navigation{Navigation: url, URL: url}}
		h.frameEvent(id, h.frames[id], bidi.NavigationStarted, n)
		h.frameEvent(id, h.frames[id], bidi.NavigationCommitted, n)
	}
	h.frames["blank"] = &frame{parent: page.id}
	commit("blank", "about:blank")
	if got := h.frames["blank"].origin; got != local {
		t.Fatalf("blank frame of a local page: %q", got)
	}
	// A public frame that becomes a data document stays public.
	h.frames["self"] = &frame{parent: page.id}
	commit("self", public+"/")
	commit("self", "data:text/html,x")
	if got := h.frames["self"].origin; got != public {
		t.Fatalf("public frame turned data: %q", got)
	}
	// It can also make a sibling into one.
	commit("blank", "data:text/html,x")
	if got := h.frames["blank"].origin; got != public {
		t.Fatalf("sibling of a public frame: %q", got)
	}
	commit("blank", "blob:"+local+"/id")
	if got := h.frames["blank"].origin; got != local {
		t.Fatalf("blob frame: %q", got)
	}
}
