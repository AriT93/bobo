package secrets

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func providerFixture(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

func TestBitwardenProviderUsesFakeCLI(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls")
	fixture := `echo "$*" >> "$CALL_LOG"
case "$1 $2" in
 "status ") echo '{"status":"unlocked"}' ;;
 "list items") echo '[{"id":"abc123","type":1,"name":"Work","login":{"username":"alice","password":"fake-pw","totp":"otpauth://secret","uris":[{"uri":"https://example.test/login"}]}}]' ;;
 "get item") echo '{"id":"abc123","type":1,"name":"Work","login":{"username":"alice","password":"fake-pw"}}' ;;
 "get totp") echo '123456' ;;
esac`
	providerFixture(t, "bw", fixture)
	t.Setenv("CALL_LOG", log)
	b := newBitwarden().(*bitwarden)
	items, err := b.Find(context.Background(), Lookup{URL: "https://example.test/path"})
	if err != nil || len(items) != 1 || items[0].Rank != 0 || items[0].Username != "alice" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	cr, err := b.Credentials(context.Background(), items[0])
	if err != nil || cr.Password.Reveal() != "fake-pw" || cr.Username != "alice" {
		t.Fatalf("credentials=%+v err=%v", cr, err)
	}
	otp, err := b.OTP(context.Background(), items[0])
	if err != nil || otp.Reveal() != "123456" {
		t.Fatalf("otp=%v err=%v", otp, err)
	}
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "fake-pw") || strings.Contains(string(calls), "secret") {
		t.Fatalf("secret in argv log: %s", calls)
	}
}

func TestPassAndGopassProvidersUseFakeCLIs(t *testing.T) {
	for _, name := range []string{"pass", "gopass"} {
		t.Run(name, func(t *testing.T) {
			fixture := `case "$1" in
 ls) echo 'example/login' ;;
 show) printf 'fake-pw\nuser: alice\nurl: https://example.test/login\ntotp: otpauth://secret\n' ;;
 otp) echo 654321 ;;
esac`
			providerFixture(t, name, fixture)
			p := newPass(name).(*passProvider)
			items, err := p.Find(context.Background(), Lookup{URL: "https://example.test/"})
			if err != nil || len(items) != 1 || items[0].Username != "alice" {
				t.Fatalf("items=%+v err=%v", items, err)
			}
			cr, err := p.Credentials(context.Background(), items[0])
			if err != nil || cr.Password.Reveal() != "fake-pw" {
				t.Fatalf("credentials=%+v err=%v", cr, err)
			}
			otp, err := p.OTP(context.Background(), items[0])
			if err != nil || otp.Reveal() != "654321" {
				t.Fatalf("otp=%s err=%v", otp, err)
			}
		})
	}
}

func TestProviderErrorRedactionAndStatus(t *testing.T) {
	providerFixture(t, "bw", `echo 'Vault is locked; secret=LEAK' >&2; exit 1`)
	b := newBitwarden().(*bitwarden)
	_, err := b.Find(context.Background(), Lookup{URL: "https://example.test"})
	if err != ErrNotSignedIn || strings.Contains(err.Error(), "LEAK") {
		t.Fatalf("error=%v", err)
	}
	var got bwItem
	if err := json.Unmarshal([]byte(`{"id":"abc","type":1,"login":{"uris":[{"uri":"https://example.test"}]}}`), &got); err != nil || got.Type != 1 || len(got.Login.URIs) != 1 {
		t.Fatalf("item=%+v err=%v", got, err)
	}
}

func TestProviderNamesSelectImplementations(t *testing.T) {
	for name, want := range map[string]any{
		ProviderBitwarden: (*bitwarden)(nil),
		ProviderPass:      (*passProvider)(nil),
		ProviderGopass:    (*passProvider)(nil),
	} {
		if !ValidProvider(name) {
			t.Errorf("%q is not a valid provider", name)
		}
		got := NewVault(name)
		switch want.(type) {
		case *bitwarden:
			if _, ok := got.(*bitwarden); !ok {
				t.Errorf("NewVault(%q) = %T", name, got)
			}
		case *passProvider:
			if p, ok := got.(*passProvider); !ok || p.Name != name {
				t.Errorf("NewVault(%q) = %#v", name, got)
			}
		}
	}
}
