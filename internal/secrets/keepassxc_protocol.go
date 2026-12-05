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
	"strconv"

	"golang.org/x/crypto/nacl/box"
)

const (
	kpChangeKeys = "change-public-keys"
	kpAssociate  = "associate"
	kpTest       = "test-associate"
	kpGetLogins  = "get-logins"
	kpGetTOTP    = "get-totp"

	kpMaxReply = 1 << 20 // KeePassXC BrowserServer socket buffer limit
)

var (
	errKeePassLocked   = errors.New("unlock the database in KeePassXC and retry")
	errKeePassUnpaired = errors.New("KeePassXC association is missing or was revoked")
	errKeePassDenied   = errors.New("KeePassXC access was denied or cancelled")
	errKeePassNoLogins = errors.New("KeePassXC found no matching logins")
	errKeePassReply    = errors.New("invalid KeePassXC browser integration reply")
)

type kpEnvelope struct {
	Action    string          `json:"action"`
	ClientID  string          `json:"clientID,omitempty"`
	PublicKey string          `json:"publicKey,omitempty"`
	Nonce     string          `json:"nonce,omitempty"`
	Message   string          `json:"message,omitempty"`
	Success   string          `json:"success,omitempty"`
	ErrorCode json.RawMessage `json:"errorCode,omitempty"`
}

type kpSession struct {
	ctx       context.Context
	conn      net.Conn
	reader    *io.LimitedReader
	decoder   *json.Decoder
	clientID  string
	publicKey string
	private   *[32]byte
	server    [32]byte
}

func kpEncode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func kpDecode(s string, dst []byte) bool {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != len(dst) {
		return false
	}
	copy(dst, b)
	return true
}

func newKPSession(ctx context.Context, conn net.Conn) (*kpSession, error) {
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	var id, nonce [24]byte
	rand.Read(id[:])
	rand.Read(nonce[:])
	reader := &io.LimitedReader{R: conn, N: kpMaxReply}
	s := &kpSession{
		ctx: ctx, conn: conn, reader: reader, decoder: json.NewDecoder(reader),
		clientID: kpEncode(id[:]), publicKey: kpEncode(pub[:]), private: priv,
	}
	reply, err := s.exchange(kpEnvelope{
		Action: kpChangeKeys, ClientID: s.clientID, PublicKey: s.publicKey, Nonce: kpEncode(nonce[:]),
	}, nextKPNonce(nonce))
	if err != nil {
		return nil, err
	}
	if reply.Success != "true" || !kpDecode(reply.PublicKey, s.server[:]) {
		return nil, errKeePassReply
	}
	return s, nil
}

// The local socket carries plain JSON objects. Native messaging prefixes
// are only used between the browser extension and keepassxc-proxy.
func (s *kpSession) exchange(req kpEnvelope, expected [24]byte) (kpEnvelope, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return kpEnvelope{}, err
	}
	if _, err := s.conn.Write(payload); err != nil {
		return kpEnvelope{}, s.ioError("send")
	}
	s.reader.N = kpMaxReply
	for {
		var reply kpEnvelope
		if err := s.decoder.Decode(&reply); err != nil {
			return reply, s.ioError("read")
		}
		switch reply.Action {
		case "database-locked", "database-unlocked":
			continue // notifications can arrive between requests and replies
		}
		if reply.Action != req.Action {
			return reply, errKeePassReply
		}
		if len(reply.ErrorCode) != 0 {
			return reply, kpError(reply.ErrorCode)
		}
		if reply.Nonce != kpEncode(expected[:]) {
			return reply, errKeePassReply
		}
		return reply, nil
	}
}

func (s *kpSession) ioError(operation string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("could not %s KeePassXC browser integration message", operation)
}

func kpError(raw json.RawMessage) error {
	code, err := strconv.Atoi(string(raw))
	if err != nil {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return errKeePassReply
		}
		code, err = strconv.Atoi(text)
		if err != nil {
			return errKeePassReply
		}
	}
	switch code {
	case 1:
		return errKeePassLocked
	case 6, 19:
		return errKeePassDenied
	case 8, 11:
		return errKeePassUnpaired
	case 15:
		return errKeePassNoLogins
	default:
		return fmt.Errorf("KeePassXC browser integration error (%d)", code)
	}
}

func (s *kpSession) call(action string, req map[string]any) (kpResult, error) {
	req["action"] = action
	plain, err := json.Marshal(req)
	if err != nil {
		return kpResult{}, err
	}
	var nonce [24]byte
	rand.Read(nonce[:])
	sealed := box.Seal(nil, plain, &nonce, &s.server, s.private)
	expected := nextKPNonce(nonce)
	reply, err := s.exchange(kpEnvelope{
		Action: action, ClientID: s.clientID, Message: kpEncode(sealed), Nonce: kpEncode(nonce[:]),
	}, expected)
	if err != nil {
		return kpResult{}, err
	}
	ciphertext, err := base64.StdEncoding.DecodeString(reply.Message)
	if err != nil {
		return kpResult{}, errKeePassReply
	}
	decoded, ok := box.Open(nil, ciphertext, &expected, &s.server, s.private)
	if !ok {
		return kpResult{}, errKeePassReply
	}
	defer clear(decoded)
	var result kpResult
	if err := json.Unmarshal(decoded, &result); err != nil ||
		result.Nonce != reply.Nonce || result.Success != "true" {
		return kpResult{}, errKeePassReply
	}
	return result, nil
}

// KeePassXC uses sodium_increment, which increments the little-endian nonce.
func nextKPNonce(nonce [24]byte) [24]byte {
	for i := range nonce {
		nonce[i]++
		if nonce[i] != 0 {
			break
		}
	}
	return nonce
}

type kpResult struct {
	ID      string    `json:"id"`
	Nonce   string    `json:"nonce"`
	Success string    `json:"success"`
	Entries []kpEntry `json:"entries"`
	TOTP    Secret    `json:"totp"`
}

type kpEntry struct {
	ID       string `json:"uuid"`
	Title    string `json:"name"`
	Username Secret `json:"login"`
	Password Secret `json:"password"`
	Group    string `json:"group"`
}
