//go:build darwin || linux

package secrets

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"
)

const (
	testKPItem   = "00112233445566778899aabbccddeeff"
	testKPURL    = "https://local.test/login?view=1"
	testKPID     = "bobo test"
	testKPSecret = "fixture-password"
)

type fakeKPStep struct {
	action string
	code   string
	// On success, check the decrypted request and build the reply.
	respond func(map[string]json.RawMessage) (map[string]any, error)
}

func fakeKP(t *testing.T, sessions ...[]fakeKPStep) *keePassXC {
	t.Helper()
	// Keep the socket name below macOS's 104-byte limit.
	dir, err := os.MkdirTemp("/tmp", "bobo-kp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "socket")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "state", "keepassxc.json")
	done := make(chan error, 1)
	go func() {
		for _, steps := range sessions {
			conn, err := ln.Accept()
			if err != nil {
				done <- err
				return
			}
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			err = serveKPSession(conn, steps)
			conn.Close()
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	t.Cleanup(func() {
		ln.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return &keePassXC{
		paths:     func(context.Context) []string { return []string{filepath.Join(dir, "missing"), path} },
		statePath: func() (string, error) { return state, nil },
	}
}

func serveKPSession(conn net.Conn, steps []fakeKPStep) error {
	// Model the BrowserServer wire format directly. The outer envelopes
	// are adjacent JSON objects without a length prefix or newline.
	var change struct {
		Action, ClientID, Nonce, PublicKey string
	}
	dec := json.NewDecoder(conn)
	if err := dec.Decode(&change); err != nil {
		return err
	}
	var client [32]byte
	clientBytes, err := base64.StdEncoding.DecodeString(change.PublicKey)
	if err != nil || len(clientBytes) != len(client) || change.Action != "change-public-keys" || change.ClientID == "" {
		return errors.New("bad key exchange")
	}
	copy(client[:], clientBytes)
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	nonce, err := fixtureNonce(change.Nonce)
	if err != nil {
		return err
	}
	write := func(m map[string]any) error {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		_, err = conn.Write(b)
		return err
	}
	if err := write(map[string]any{"action": "change-public-keys", "nonce": fixtureResponseNonce(nonce),
		"success": "true", "publicKey": base64.StdEncoding.EncodeToString(pub[:])}); err != nil {
		return err
	}
	for _, step := range steps {
		var req struct{ Action, ClientID, Message, Nonce string }
		if err := dec.Decode(&req); err != nil {
			return fmt.Errorf("receive %s: %w", step.action, err)
		}
		if req.Action != step.action || req.ClientID != change.ClientID {
			return fmt.Errorf("expected %s request", step.action)
		}
		nonce, err := fixtureNonce(req.Nonce)
		if err != nil {
			return err
		}
		ciphertext, err := base64.StdEncoding.DecodeString(req.Message)
		if err != nil {
			return errors.New("invalid request ciphertext")
		}
		plain, ok := box.Open(nil, ciphertext, &nonce, &client, priv)
		if !ok {
			return errors.New("could not authenticate request")
		}
		var msg map[string]json.RawMessage
		if json.Unmarshal(plain, &msg) != nil || field(msg, "action") != step.action {
			return errors.New("invalid encrypted request")
		}
		if step.code != "" {
			if err := write(map[string]any{"action": step.action, "errorCode": step.code, "error": testKPSecret}); err != nil {
				return err
			}
			continue
		}
		result, err := step.respond(msg)
		if err != nil {
			return err
		}
		if step.action == "associate" && field(msg, "key") != change.PublicKey {
			return errors.New("association does not identify the transport key")
		}
		n := fixtureResponseNonce(nonce)
		result["nonce"], result["success"] = n, "true"
		response, err := json.Marshal(result)
		if err != nil {
			return err
		}
		replyNonce, _ := fixtureNonce(n)
		sealed := box.Seal(nil, response, &replyNonce, &client, priv)
		if step.action == "get-logins" {
			if err := write(map[string]any{"action": "database-unlocked"}); err != nil {
				return err
			}
		}
		if err := write(map[string]any{"action": step.action, "nonce": n,
			"message": base64.StdEncoding.EncodeToString(sealed)}); err != nil {
			return err
		}
	}
	return nil
}

func fixtureNonce(s string) ([24]byte, error) {
	var nonce [24]byte
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || copy(nonce[:], b) != len(nonce) || len(b) != len(nonce) {
		return nonce, errors.New("invalid nonce")
	}
	return nonce, nil
}

func fixtureResponseNonce(n [24]byte) string {
	// Independent implementation of sodium_increment for the fake.
	for i, b := range n {
		n[i] = b + 1
		if b < 255 {
			break
		}
	}
	return base64.StdEncoding.EncodeToString(n[:])
}

func field(msg map[string]json.RawMessage, name string) string {
	var s string
	_ = json.Unmarshal(msg[name], &s)
	return s
}

func TestKeePassXCBrowserProtocol(t *testing.T) {
	var key string
	associate := fakeKPStep{action: "associate", respond: func(req map[string]json.RawMessage) (map[string]any, error) {
		key = field(req, "idKey")
		b, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(b) != 32 || key == field(req, "key") {
			return nil, errors.New("expected a separate identification key")
		}
		return map[string]any{"id": testKPID}, nil
	}}
	test := fakeKPStep{action: "test-associate", respond: func(req map[string]json.RawMessage) (map[string]any, error) {
		if field(req, "id") != testKPID || field(req, "key") != key {
			return nil, errors.New("stored association was not reused")
		}
		return map[string]any{"id": testKPID}, nil
	}}
	logins := func(httpAuth bool) fakeKPStep {
		return fakeKPStep{action: "get-logins", respond: func(req map[string]json.RawMessage) (map[string]any, error) {
			var keys []map[string]string
			if json.Unmarshal(req["keys"], &keys) != nil ||
				!reflect.DeepEqual(keys, []map[string]string{{"id": testKPID, "key": key}}) ||
				field(req, "id") != testKPID || field(req, "url") != testKPURL ||
				(field(req, "httpAuth") == "true") != httpAuth {
				return nil, errors.New("unexpected login search URL, HTTP auth or association")
			}
			return map[string]any{"entries": []map[string]string{
				{"uuid": testKPItem, "name": "Example", "login": "alice", "password": testKPSecret, "group": "Work"},
				{"uuid": "ffeeddccbbaa99887766554433221100", "name": "Other", "login": "bob", "password": "other"},
			}}, nil
		}}
	}
	totp := fakeKPStep{action: "get-totp", respond: func(req map[string]json.RawMessage) (map[string]any, error) {
		if field(req, "uuid") != testKPItem {
			return nil, errors.New("wrong item in get-totp")
		}
		return map[string]any{"totp": "012345"}, nil
	}}
	client := fakeKP(t, []fakeKPStep{associate, logins(false)}, []fakeKPStep{test, logins(false)},
		[]fakeKPStep{test, logins(false), totp}, []fakeKPStep{test, logins(true)}, []fakeKPStep{test, logins(true)})
	ctx := t.Context()
	items, err := client.Find(ctx, Lookup{URL: strings.Replace(testKPURL, "://", "://user:secret@", 1) + "#secret"})
	if err != nil || len(items) != 2 || items[0].ID != testKPItem || items[0].Username != "alice" || items[0].Vault != "Work" {
		t.Fatalf("unexpected login matches: %v", err)
	}

	path, _ := client.statePath()
	for p, mode := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != mode {
			t.Fatalf("wrong state permissions for %s: %v", filepath.Base(p), err)
		}
	}
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), testKPSecret) {
		t.Fatal("missing association or stored a password")
	}

	// Use a fresh provider instance to verify persistence across runs.
	reopened := *client
	cr, err := reopened.Credentials(ctx, items[0])
	if err != nil || cr.Username != "alice" || cr.Password.Reveal() != testKPSecret {
		t.Fatalf("wrong credentials: %v", err)
	}
	if code, err := reopened.OTP(ctx, items[0]); err != nil || code.Reveal() != "012345" {
		t.Fatalf("wrong TOTP: %v", err)
	}
	items, err = reopened.Find(ctx, Lookup{URL: testKPURL, HTTPAuth: true})
	if err != nil || len(items) != 2 {
		t.Fatalf("unexpected HTTP auth matches: %v", err)
	}
	items[0].ID = "ffffffffffffffffffffffffffffffff"
	if _, err := reopened.Credentials(ctx, items[0]); !errors.Is(err, errKeePassItem) {
		t.Fatalf("accepted an item outside the lookup: %v", err)
	}
}

func TestKeePassXCBrowserErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  Lookup
		steps []fakeKPStep
		want  error
	}{
		{"locked", Lookup{URL: testKPURL}, []fakeKPStep{{action: "associate", code: "1"}}, errKeePassLocked},
		{"unpaired HTTP auth", Lookup{URL: testKPURL, HTTPAuth: true}, nil, errKeePassUnpaired},
		{"association denied", Lookup{URL: testKPURL}, []fakeKPStep{{action: "associate", code: "6"}}, errKeePassDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeKP(t, tc.steps)
			items, err := client.Find(t.Context(), tc.opts)
			if len(items) != 0 || !errors.Is(err, tc.want) || strings.Contains(err.Error(), testKPSecret) {
				t.Fatalf("wrong result: %v", err)
			}
			path, _ := client.statePath()
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed association wrote state")
			}
		})
	}
}

func TestKeePassXCCancel(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var req json.RawMessage
		_ = json.NewDecoder(server).Decode(&req)
		cancel()
	}()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	_, err := newKPSession(ctx, client)
	<-done
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context cancellation, got %v", err)
	}
}

func TestKeePassXCRejectsUntrustedReply(t *testing.T) {
	for _, fault := range []string{"outer nonce", "inner nonce", "ciphertext"} {
		t.Run(fault, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			pub, priv, _ := box.GenerateKey(rand.Reader)
			otherPub, otherPriv, _ := box.GenerateKey(rand.Reader)
			reader := &io.LimitedReader{R: client, N: kpMaxReply}
			s := kpSession{ctx: t.Context(), conn: client, reader: reader, decoder: json.NewDecoder(reader),
				private: priv, server: *otherPub}
			go func() {
				defer server.Close()
				var req kpEnvelope
				if json.NewDecoder(server).Decode(&req) != nil {
					return
				}
				n, _ := fixtureNonce(req.Nonce)
				expected := fixtureResponseNonce(n)
				replyNonce, _ := fixtureNonce(expected)
				payloadNonce := expected
				if fault == "inner nonce" {
					payloadNonce = req.Nonce
				}
				payload, _ := json.Marshal(map[string]string{"success": "true", "nonce": payloadNonce, "totp": testKPSecret})
				sealed := box.Seal(nil, payload, &replyNonce, pub, otherPriv)
				if fault == "ciphertext" {
					sealed[len(sealed)-1] ^= 1
				}
				if fault == "outer nonce" {
					expected = req.Nonce
				}
				_ = json.NewEncoder(server).Encode(kpEnvelope{Action: req.Action, Nonce: expected, Message: kpEncode(sealed)})
			}()
			_, err := s.call(kpGetTOTP, map[string]any{})
			if !errors.Is(err, errKeePassReply) {
				t.Fatalf("invalid reply was accepted: %v", err)
			}
		})
	}
}

func TestNewVaultSelectsProvider(t *testing.T) {
	fakeOp(t, "ok")
	if _, ok := NewVault(ProviderAuto).(*Client); !ok {
		t.Fatal("auto should prefer an installed op")
	}
	if _, ok := NewVault(ProviderKeePassXC).(*keePassXC); !ok {
		t.Fatal("explicit KeePassXC should win over installed op")
	}
	t.Setenv("PATH", t.TempDir())
	if _, ok := NewVault(ProviderAuto).(*keePassXC); !ok {
		t.Fatal("auto should use KeePassXC when op is absent")
	}
	if _, ok := NewVault(Provider1Password).(*Client); !ok {
		t.Fatal("explicit 1Password should still use op")
	}
}
