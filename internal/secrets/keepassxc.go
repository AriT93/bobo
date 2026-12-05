//go:build darwin || linux

package secrets

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/nacl/box"

	"git.turetzky.org/ari/bobo/internal/history"
)

const keePassSocketName = "org.keepassxc.KeePassXC.BrowserServer"

var (
	errKeePassUnavailable = errors.New("start KeePassXC with Browser Integration enabled")
	errKeePassState       = errors.New("KeePassXC needs a private bobo state directory and a 0600 keepassxc.json")
	errKeePassItem        = errors.New("selected KeePassXC login is no longer available")
	keePassUUID           = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
)

type keePassXC struct {
	paths     func(context.Context) []string
	statePath func() (string, error)
}

func newKeePassXC() Vault {
	return &keePassXC{paths: keePassSocketPaths, statePath: func() (string, error) {
		dir, err := history.StateDir()
		return filepath.Join(dir, "keepassxc.json"), err
	}}
}

type kpAssociation struct {
	ID  string
	Key Secret // permanent identification public key
}

func (c *keePassXC) Find(ctx context.Context, lookup Lookup) ([]Item, error) {
	u, err := url.Parse(lookup.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, nil
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	lookup.URL = u.String()
	var items []Item
	err = c.withSession(ctx, !lookup.HTTPAuth, func(s *kpSession, a kpAssociation) error {
		entries, err := s.logins(a, lookup)
		if errors.Is(err, errKeePassNoLogins) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if keePassUUID.MatchString(e.ID) {
				items = append(items, Item{
					ID: e.ID, Title: pickerLabel(e.Title), Username: pickerLabel(e.Username.Reveal()),
					Vault: pickerLabel(e.Group), lookup: lookup,
				})
			}
		}
		return nil
	})
	return items, err
}

func pickerLabel(label string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(label))
}

func (c *keePassXC) Credentials(ctx context.Context, item Item) (Credentials, error) {
	var cred Credentials
	err := c.withEntry(ctx, item, func(_ *kpSession, e kpEntry) error {
		cred = Credentials{Username: e.Username.Reveal(), Password: e.Password}
		if cred.Password == "" {
			return ErrNoPassword
		}
		return nil
	})
	return cred, err
}

func (c *keePassXC) OTP(ctx context.Context, item Item) (Secret, error) {
	var code Secret
	err := c.withEntry(ctx, item, func(s *kpSession, e kpEntry) error {
		result, err := s.call(kpGetTOTP, map[string]any{"uuid": e.ID})
		if err != nil {
			return err
		}
		code = result.TOTP
		if code == "" {
			return errors.New("item has no one-time password")
		}
		return nil
	})
	return code, err
}

// Re-query the original URL for the chosen UUID. This keeps passwords out
// of the picker and checks that KeePassXC still authorizes the item.
func (c *keePassXC) withEntry(ctx context.Context, item Item, use func(*kpSession, kpEntry) error) error {
	if !keePassUUID.MatchString(item.ID) || item.lookup.URL == "" {
		return errKeePassItem
	}
	return c.withSession(ctx, false, func(s *kpSession, a kpAssociation) error {
		entries, err := s.logins(a, item.lookup)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.ID == item.ID {
				return use(s, e)
			}
		}
		return errKeePassItem
	})
}

func (s *kpSession) logins(a kpAssociation, lookup Lookup) ([]kpEntry, error) {
	req := map[string]any{
		"id": a.ID, "url": lookup.URL,
		"keys": []map[string]string{{"id": a.ID, "key": a.Key.Reveal()}},
	}
	if lookup.HTTPAuth {
		req["httpAuth"] = "true"
	}
	result, err := s.call(kpGetLogins, req)
	return result.Entries, err
}

func (c *keePassXC) withSession(ctx context.Context, pair bool, use func(*kpSession, kpAssociation) error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	dialer := net.Dialer{Timeout: time.Second}
	for _, path := range c.paths(ctx) {
		conn, err := dialer.DialContext(ctx, "unix", path)
		if err != nil {
			continue
		}
		defer conn.Close()
		if !sameKeePassUser(conn.(*net.UnixConn)) {
			return errors.New("KeePassXC socket belongs to another user")
		}
		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			return errKeePassUnavailable
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		s, err := newKPSession(ctx, conn)
		if err != nil {
			return err
		}
		path, err = c.statePath()
		if err != nil {
			return errKeePassState
		}
		a, err := s.authorize(path, pair)
		if err != nil {
			return err
		}
		return use(s, a)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errKeePassUnavailable
}

func (s *kpSession) authorize(path string, pair bool) (kpAssociation, error) {
	a, err := s.testAssociation(path)
	if !pair || !errors.Is(err, errKeePassUnpaired) {
		return a, err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil || !privateState(dir, true) {
		return a, errKeePassState
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return a, errKeePassState
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return a, errors.New("KeePassXC association is in progress, retry shortly")
	}
	// Another bobo process may have completed association before the lock.
	a, err = s.testAssociation(path)
	if !errors.Is(err, errKeePassUnpaired) {
		return a, err
	}
	key, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return a, err
	}
	clear(priv[:]) // KeePassXC only uses the identification public key
	result, err := s.call(kpAssociate, map[string]any{"key": s.publicKey, "idKey": kpEncode(key[:])})
	if err != nil {
		return a, err
	}
	if result.ID == "" {
		return a, errKeePassReply
	}
	a = kpAssociation{ID: result.ID, Key: Secret(kpEncode(key[:]))}
	return a, saveKPAssociation(path, a)
}

func (s *kpSession) testAssociation(path string) (kpAssociation, error) {
	a, err := loadKPAssociation(path)
	if err != nil {
		return a, err
	}
	result, err := s.call(kpTest, map[string]any{"id": a.ID, "key": a.Key.Reveal()})
	if err == nil && result.ID != a.ID {
		err = errKeePassReply
	}
	return a, err
}

func privateState(path string, dir bool) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode().Perm()&0o077 != 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() &&
		((dir && fi.IsDir()) || (!dir && fi.Mode().IsRegular()))
}

func loadKPAssociation(path string) (kpAssociation, error) {
	var a kpAssociation
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return a, errKeePassUnpaired
	}
	if !privateState(filepath.Dir(path), true) || !privateState(path, false) {
		return a, errKeePassState
	}
	f, err := os.Open(path)
	if err != nil {
		return a, errKeePassState
	}
	defer f.Close()
	// Secret redacts on marshal. The state file is the one place that needs
	// the serialized identity key, so decode through a short-lived wire type.
	var saved struct{ ID, Key string }
	var key [32]byte
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.ID == "" || !kpDecode(saved.Key, key[:]) {
		return a, errors.New("invalid KeePassXC association file")
	}
	return kpAssociation{ID: saved.ID, Key: Secret(saved.Key)}, nil
}

func saveKPAssociation(path string, a kpAssociation) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".keepassxc-*")
	if err != nil {
		return errKeePassState
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(map[string]string{"id": a.ID, "key": a.Key.Reveal()})
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return errKeePassState
	}
	return nil
}
