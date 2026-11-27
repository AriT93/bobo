package browser

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Field must never grow a value-bearing member: listing forms is safe to
// expose to agents only while it cannot carry what the user typed.
func TestFieldHasNoValueMember(t *testing.T) {
	rt := reflect.TypeOf(Field{})
	for i := 0; i < rt.NumField(); i++ {
		n := strings.ToLower(rt.Field(i).Name)
		if n == "value" || n == "text" || n == "content" || strings.Contains(n, "password") {
			t.Errorf("Field.%s could carry a secret", rt.Field(i).Name)
		}
	}
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// Filling and listing must not write the secret to the diagnostics log or
// into the field listing.
func TestFillDoesNotLeakToLogOrListing(t *testing.T) {
	const secret = "FAKE-PW-do-not-leak"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form><input type="password" id="p" name="p"></form>`))
	}))
	defer srv.Close()

	probe := newTestBrowser(t) // skip when Chrome is missing
	probe.Close()
	path := FindChrome()
	if path == "" {
		path = "/usr/bin/google-chrome"
	}
	logs := &lockedBuf{}
	b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, Log: logs})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, _ := b.FormFields(ctx)
	if err := b.FillField(ctx, fields[0].Origin, fields[0], secret); err != nil {
		t.Fatal(err)
	}
	after, _ := b.FormFields(ctx)
	if strings.Contains(logs.String(), secret) || strings.Contains(strings.Join(fieldStrings(after), "|"), secret) {
		t.Error("secret leaked to log or field listing")
	}
	// An error path (no such element) must not echo the secret either.
	missing := fields[0]
	missing.Selector = "#missing"
	err = b.FillField(ctx, missing.Origin, missing, secret)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("err = %v", err)
	}
}

func fieldStrings(fs []Field) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Selector, f.Type, f.Name, f.ID, f.Label, f.Autocomplete)
	}
	return out
}
