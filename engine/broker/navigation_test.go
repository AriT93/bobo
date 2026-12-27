package broker

import (
	"testing"

	"github.com/AriT93/bobo/engine/ipc"
)

func TestCheckNavigation(t *testing.T) {
	const u = "https://a.test/"
	post := func(kind string, n int) ipc.Navigation {
		return ipc.Navigation{URL: u, Method: "POST", ContentType: kind, Body: make([]byte, n)}
	}
	for _, n := range []ipc.Navigation{
		{URL: u, Method: "GET"}, post("text/plain", 0), post("application/x-www-form-urlencoded", ipc.MaxNavigationBody),
		post("multipart/form-data; boundary=----BoboFormBoundary0a1b", 1),
	} {
		if err := checkNavigation(n); err != nil {
			t.Error(n.ContentType, err)
		}
	}
	for _, n := range []ipc.Navigation{
		{URL: u, Method: "PUT"}, {URL: u, Method: "GET", Body: []byte("a")}, {URL: u, Method: "POST"},
		post("text/plain\r\nCookie: a", 1), post("application/json", 1), post("text/plain", ipc.MaxNavigationBody+1),
		{URL: u + string(make([]byte, ipc.MaxNavigationURL)), Method: "GET"},
	} {
		if checkNavigation(n) == nil {
			t.Error("accepted", n.Method, n.ContentType, len(n.URL), len(n.Body))
		}
	}
	var b bucket
	taken := 0
	for range 1000 {
		if b.take() {
			taken++
		}
	}
	if taken < 100 || taken >= 1000 {
		t.Error("taken", taken)
	}
}
