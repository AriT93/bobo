package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLoadCapturesServedSourceAndRedactsHeaders(t *testing.T, open sessionFactory) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Page", "fixture")
		w.Header().Set("Set-Cookie", "secret=hidden")
		w.Header().Set("Authorization", "Bearer hidden")
		_, _ = w.Write([]byte(`<html><body><p>served</p><script>document.body.innerHTML="rewritten"</script></body></html>`))
	}))
	defer srv.Close()
	b := open(t, Options{})
	p, err := b.Load(context.Background(), srv.URL, 10*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.ServedSource, "<p>served</p>") || strings.Contains(p.ServedSource, "<p>rewritten</p>") {
		t.Fatalf("served source = %q", p.ServedSource)
	}
	if !strings.Contains(p.HTML, "rewritten") {
		t.Fatalf("captured DOM = %q", p.HTML)
	}
	if p.HTTPStatus != http.StatusOK || p.ResponseHeaders["X-Page"] != "fixture" {
		t.Fatalf("response metadata = %d %+v", p.HTTPStatus, p.ResponseHeaders)
	}
	for k := range p.ResponseHeaders {
		if strings.EqualFold(k, "Set-Cookie") || strings.EqualFold(k, "Authorization") {
			t.Fatalf("sensitive header retained: %s", k)
		}
	}
}
