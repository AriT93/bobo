package wpt

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/AriT93/bobo/engine/web"
)

func TestFetchAPIHandlers(t *testing.T) {
	h := &pageHost{apis: true}
	request := func(path, method string, headers http.Header) *answer {
		t.Helper()
		u, err := url.Parse("http://web-platform.test" + path)
		if err != nil {
			t.Fatal(err)
		}
		w := web.Request{URL: u.String(), Method: method}
		for name, values := range headers {
			for _, value := range values {
				w.Header = append(w.Header, [2]string{name, value})
			}
		}
		a, err := h.serve(u, w, "http://web-platform.test")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	a := request("/fetch/api/resources/redirect-empty-location.py?status=307", "GET", nil)
	if a.status != http.StatusTemporaryRedirect || len(a.header["location"]) != 1 || a.header["location"][0] != "" {
		t.Fatalf("empty Location response = %#v", a)
	}
	a = request("/xhr/resources/parse-headers.py?my-custom-header=x%00x", "GET", nil)
	if got := a.header["my-custom-header"]; len(got) != 1 || got[0] != "x\x00x" {
		t.Fatalf("null response header = %#v", got)
	}
	a = request("/common/redirect.py?location=%2Ftarget", "GET", nil)
	if a.status != http.StatusFound || a.header["location"][0] != "/target" || len(a.header["access-control-allow-origin"]) != 0 {
		t.Fatalf("common redirect without CORS = %#v", a)
	}
	a = request("/common/redirect.py?location=%2Ftarget&enable-cors", "GET", nil)
	if a.header["access-control-allow-origin"][0] != "http://web-platform.test" {
		t.Fatalf("common redirect with CORS = %#v", a)
	}

	a = request("/fetch/api/resources/preflight.py?token=t&control_request_headers=1", "OPTIONS", http.Header{
		"Access-Control-Request-Method": {"POST"}, "Access-Control-Request-Headers": {"x-test"}, "Accept": {"*/*"},
	})
	if a.status != http.StatusOK {
		t.Fatalf("preflight status = %d", a.status)
	}
	a = request("/fetch/api/resources/preflight.py?token=t&options-count=1", "GET", nil)
	if string(a.body) != "1" {
		t.Fatalf("preflight count = %q", a.body)
	}
	a = request("/fetch/api/resources/preflight.py?token=t", "GET", nil)
	if a.header["x-did-preflight"][0] != "1" || a.header["x-control-request-headers"][0] != "x-test" {
		t.Fatalf("preflight state = %#v", a.header)
	}
	a = request("/fetch/api/resources/clean-stash.py?token=t", "GET", nil)
	if string(a.body) != "1" {
		t.Fatalf("clean-stash = %q", a.body)
	}
	a = request("/fetch/api/resources/preflight.py?token=t", "GET", nil)
	if a.header["x-did-preflight"][0] != "0" {
		t.Fatalf("stash survived clean-stash: %#v", a.header)
	}

	a = request("/fetch/api/resources/authentication.py", "GET", http.Header{"Authorization": {"Basic dXNlcjpwYXNzd29yZA=="}})
	if a.status != http.StatusOK || string(a.body) != "Authentication done" {
		t.Fatalf("authentication = %#v", a)
	}
}

func TestApplyPipeAppendsHeaders(t *testing.T) {
	u, err := url.Parse("http://web-platform.test/top.txt?pipe=header(Set-Cookie,a%3D1%2CTrue)|header(Set-Cookie,b%3D2%2CTrue)")
	if err != nil {
		t.Fatal(err)
	}
	header := map[string][]string{}
	applyPipe(u, header, http.StatusOK)
	if got := header["set-cookie"]; len(got) != 2 || got[0] != "a=1" || got[1] != "b=2" {
		t.Fatalf("Set-Cookie values = %#v", got)
	}
}

func TestServeContentLengthMatchesFetchRequest(t *testing.T) {
	h := &pageHost{apis: true}
	u, err := url.Parse("http://web-platform.test/fetch/api/resources/method.py")
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.serve(u, web.Request{URL: u.String(), Method: "GET"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.header["x-request-content-length"][0]; got != "NO" {
		t.Fatalf("GET with null body Content-Length = %q", got)
	}
	a, err = h.serve(u, web.Request{URL: u.String(), Method: "POST"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.header["x-request-content-length"][0]; got != "0" {
		t.Fatalf("POST with null body Content-Length = %q", got)
	}
}
