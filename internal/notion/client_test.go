package notion

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const testToken = "ntn_sensitive_test_token"

func testClient(t *testing.T, h http.Handler) (*Client, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if h != nil {
			h.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(s.Close)
	tr := s.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // test server certificate
	return &Client{Token: NewToken(testToken), HTTP: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, BaseURL: s.URL}, calls
}

func TestCreateRequestAndResponse(t *testing.T) {
	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/pages" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("Notion-Version") != APIVersion || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers %v", r.Header)
		}
		var got map[string]any
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &got); err != nil || got["markdown"] != "body" || got["markdown_version"] != "v2" {
			t.Errorf("body %#v, %v", got, err)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"url":"https://notion.so/page"}`)
	}))
	u, e := c.Create(context.Background(), []byte(`{"markdown":"body","markdown_version":"v2"}`))
	if e != nil || u != "https://notion.so/page" {
		t.Fatalf("Create = %q, %v", u, e)
	}
}

func TestRetry429AndDoNotRetryOther4xx(t *testing.T) {
	calls := new(atomic.Int32)
	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":"rate_limited","message":"slow"}`)
			return
		}
		fmt.Fprint(w, `{"url":"https://notion.so/ok"}`)
	}))
	if _, e := c.Create(context.Background(), nil); e != nil || calls.Load() != 2 {
		t.Fatalf("retry calls=%d err=%v", calls.Load(), e)
	}
	c, calls = testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"code":"validation_error","message":"bad"}`)
	}))
	_, e := c.Create(context.Background(), nil)
	if e == nil || calls.Load() != 1 {
		t.Fatalf("4xx calls=%d err=%v", calls.Load(), e)
	}
}

func TestRedirectRefusedAndErrorsRedactedWithHints(t *testing.T) {
	for _, tc := range []struct {
		code, msg, want string
		status          int
		location        string
	}{{"oops", testToken, "[redacted]", 400, ""}, {"object_not_found", "missing", "share the page or database with the connection", 404, ""}, {"validation_error", "bad", "title_property and url_property", 400, ""}, {"", "", "", 302, "https://example.org/"}} {
		c, calls := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.location != "" {
				w.Header().Set("Location", tc.location)
			}
			w.WriteHeader(tc.status)
			if tc.code != "" {
				fmt.Fprintf(w, `{"code":%q,"message":%q}`, tc.code, tc.msg)
			}
		}))
		_, err := c.Create(context.Background(), nil)
		if err == nil {
			t.Fatal("expected error")
		}
		if calls.Load() != 1 {
			t.Fatalf("redirect/retry count %d", calls.Load())
		}
		if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error %q lacks %q", err, tc.want)
		}
		if strings.Contains(err.Error(), testToken) {
			t.Errorf("token leaked: %v", err)
		}
	}
}

func TestTokenFormattingRedacted(t *testing.T) {
	tok := NewToken(testToken)
	for _, s := range []string{fmt.Sprintf("%v", tok), fmt.Sprintf("%+v", tok), fmt.Sprintf("%#v", tok)} {
		if strings.Contains(s, testToken) || s != "[redacted]" {
			t.Fatalf("format leaked: %q", s)
		}
	}
	b, e := json.Marshal(tok)
	if e != nil || string(b) != `"[redacted]"` || strings.Contains(string(b), testToken) {
		t.Fatalf("json %s %v", b, e)
	}
}
