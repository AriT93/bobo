package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Credential fields must never carry values, in memory or serialized JSON.
// Ordinary controls may carry Value so the interactive editor can prefill them.
func TestFieldHasNoValueMember(t *testing.T) {
	rt := reflect.TypeOf(Field{})
	for i := 0; i < rt.NumField(); i++ {
		n := strings.ToLower(rt.Field(i).Name)
		if n == "text" || n == "content" || strings.Contains(n, "password") {
			t.Errorf("Field.%s could carry a secret", rt.Field(i).Name)
		}
	}
	srv := htmlServer(`<form><input type="password"><input autocomplete="new-password"><input autocomplete="section-login username"><input autocomplete="one-time-code"><input name="token"></form>`)
	defer srv.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) != 5 {
		t.Fatalf("fields=%+v err=%v", fields, err)
	}
	const secret = "credential-MUST-NOT-ESCAPE"
	for _, f := range fields {
		if err := b.FillField(ctx, f.Origin, f, secret); err != nil {
			t.Fatal(err)
		}
	}
	fields, err = b.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields {
		if f.Value != "" {
			t.Errorf("credential field %s exposes Value", f.Selector)
		}
		if strings.Contains(fmt.Sprintf("%+v", f), secret) {
			t.Error("credential value appears in Field")
		}
	}
	encoded, err := json.Marshal(fields)
	if err != nil || strings.Contains(string(encoded), secret) {
		t.Fatal("credential value appears in JSON")
	}
}

func TestFormFieldsNonCredentialValues(t *testing.T) {
	srv := htmlServer(`<input name="q" value="ordinary search"><textarea>ordinary text</textarea>`)
	defer srv.Close()
	b := newTestBrowser(t)
	ctx := context.Background()
	if _, err := b.Load(ctx, srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	fields, err := b.FormFields(ctx)
	if err != nil || len(fields) != 2 {
		t.Fatalf("fields=%+v err=%v", fields, err)
	}
	if fields[0].Value != "ordinary search" || fields[1].Value != "ordinary text" {
		t.Fatalf("missing non-credential values: %+v", fields)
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
	encoded, marshalErr := json.Marshal(after)
	if marshalErr != nil || strings.Contains(string(encoded), secret) {
		t.Fatal("password leaked in JSON")
	}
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
		out = append(out, f.Selector, f.Type, f.Name, f.ID, f.Label, f.Autocomplete, f.Value)
	}
	return out
}
