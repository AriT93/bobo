package archive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClosest(t *testing.T) {
	const target = "https://example.org/a%2Fb?q=a%26b"
	const timestamp = "20190403100405"
	for _, tc := range []struct {
		name, body, wantError string
	}{
		{"available", `{"archived_snapshots":{"closest":{"available":true,"status":"200","timestamp":"` + timestamp + `","url":"http://web.archive.org/web/` + timestamp + `/` + target + `"}}}`, ""},
		{"empty", `{}`, "no archived copy"},
		{"malformed", `{"archived_snapshots":`, "decode"},
		{"wrong host", `{"archived_snapshots":{"closest":{"available":true,"timestamp":"` + timestamp + `","url":"https://elsewhere.test/web/` + timestamp + `/` + target + `"}}}`, "invalid replay URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/wayback/available" || r.URL.Query().Get("url") != target || r.URL.Query().Get("timestamp") != timestamp || r.UserAgent() != "bobo/test" {
					t.Errorf("unexpected availability request: %s %s (%s)", r.Method, r.URL, r.UserAgent())
				}
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			c := Client{BaseURL: srv.URL, Version: "test"}
			got, ts, err := c.Closest(context.Background(), target, timestamp)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if want := "https://web.archive.org/web/" + timestamp + "id_/" + target; err != nil || got != want || ts != timestamp {
				t.Fatalf("Closest = %q, %q, %v; want %q, %q", got, ts, err, want, timestamp)
			}
		})
	}
}

func TestClosestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	c := Client{BaseURL: srv.URL}
	if _, _, err := c.Closest(ctx, "https://example.org/", ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Closest error = %v, want deadline exceeded", err)
	}
}
