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

	"git.turetzky.org/bobo/bobo/internal/export"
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
	}{{"oops", testToken, "[redacted]", 400, ""}, {"object_not_found", "missing", "share the page or database with the connection", 404, ""}, {"validation_error", "bad", "check the data source and its configured properties", 400, ""}, {"", "", "", 302, "https://example.org/"}} {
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

func TestSendChecksCurrentSchema(t *testing.T) {
	for _, tc := range []struct {
		name, schema, titleProp, urlProp string
		wantURL, wantNote, wantError     bool
	}{
		{"valid", `{"Heading":{"type":"title"},"Link":{"type":"url"}}`, "Heading", "Link", true, false, false},
		{"missing URL", `{"Heading":{"type":"title"}}`, "Heading", "Link", false, true, false},
		{"wrong URL type", `{"Heading":{"type":"title"},"Link":{"type":"rich_text"}}`, "Heading", "Link", false, true, false},
		{"disabled URL", `{"Heading":{"type":"title"}}`, "Heading", "", false, false, false},
		{"same property", `{"Heading":{"type":"title"}}`, "Heading", "Heading", false, true, false},
		{"missing title", `{"Link":{"type":"url"}}`, "Heading", "Link", false, false, true},
		{"wrong title type", `{"Heading":{"type":"rich_text"}}`, "Heading", "", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Notion-Version") != APIVersion || r.Header.Get("Authorization") != "Bearer "+testToken {
					t.Error("request lacks the pinned version or token")
				}
				switch calls.Add(1) % 2 {
				case 1:
					if r.Method != "GET" || r.URL.Path != "/v1/data_sources/source" {
						t.Errorf("schema request: %s %s", r.Method, r.URL.Path)
					}
					fmt.Fprintf(w, `{"properties":%s}`, tc.schema)
				case 0:
					if r.Method != "POST" || r.URL.Path != "/v1/pages" {
						t.Errorf("page request: %s %s", r.Method, r.URL.Path)
					}
					var req export.NotionRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
					}
					want := 1
					if tc.wantURL {
						want++
					}
					if len(req.Properties) != want || req.Properties[tc.titleProp] == nil {
						t.Errorf("properties = %#v", req.Properties)
					}
					fmt.Fprint(w, `{"url":"https://notion.so/page"}`)
				}
			}))
			request := export.Notion("title", "body", "https://example.org", "source", tc.titleProp, tc.urlProp, 0)
			tries := 2
			if tc.wantError {
				tries = 1
			}
			for range tries {
				page, note, err := client.Send(context.Background(), request, tc.titleProp, tc.urlProp)
				if tc.wantError {
					if err == nil || !strings.Contains(err.Error(), `title property named "Heading"`) {
						t.Fatalf("title error = %v", err)
					}
				} else if err != nil || page != "https://notion.so/page" || (note != "") != tc.wantNote {
					t.Fatalf("send = %q, %q, %v", page, note, err)
				}
			}
			wantCalls := 2 * tries
			if tc.wantError {
				wantCalls = 1
			}
			if calls.Load() != int32(wantCalls) {
				t.Fatalf("requests = %d, want %d", calls.Load(), wantCalls)
			}
		})
	}
}

func TestSendRedactsSchemaErrorsAndPageURL(t *testing.T) {
	for _, fail := range []bool{false, true} {
		client, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" && fail {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprintf(w, `{"code":%q,"message":%q}`, testToken, testToken)
			} else if r.Method == "GET" {
				fmt.Fprint(w, `{"properties":{"Name":{"type":"title"}}}`)
			} else {
				fmt.Fprintf(w, `{"url":"https://notion.so/%s"}`, testToken)
			}
		}))
		req := export.Notion("title", "body", "", "source", "Name", "", 0)
		page, note, err := client.Send(context.Background(), req, "Name", "")
		var output string
		if fail {
			if err == nil {
				t.Fatal("expected a schema error")
			}
			output = err.Error()
		} else {
			if err != nil {
				t.Fatal(err)
			}
			output = page + note
		}
		if strings.Contains(output, testToken) || !strings.Contains(output, "[redacted]") {
			t.Fatal("Notion response was not redacted")
		}
	}
}
