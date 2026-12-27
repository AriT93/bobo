package fetch

import (
	"testing"

	"github.com/AriT93/bobo/engine/url"
)

// TestFrameRequests checks what sets a navigation of a frame apart from that of
// a page.
func TestFrameRequests(t *testing.T) {
	u, err := url.Parse("http://site.example/", nil)
	if err != nil {
		t.Fatal(err)
	}
	page := Request{URL: u, Method: "GET", Mode: Navigate, Destination: "document", Origin: "https://top.example", SecureContext: true, CrossSite: true}
	frame := page
	frame.Destination = "iframe"
	if err := mixed(&page); err != nil {
		t.Error("a page:", err)
	}
	if err := mixed(&frame); err != ErrBlocked {
		t.Error("a frame without TLS in a page with it:", err)
	}
	// Lax cookies go along with a page only.
	if !page.cookies().Navigation || frame.cookies().Navigation {
		t.Error("SameSite")
	}
}
