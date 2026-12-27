package broker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/storage"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/safefile"
)

const loginLimit = 64 << 20

var errLogin = errors.New("could not import sign-in into the profile")

// The journal is the commit point. A broker must finish both writes before
// serving pages. Replaying after a crash is safe, even between the writes.
type loginJournal struct {
	Cookies []fetch.StoredCookie
	Local   *diskArea
}

func loginPath(profile string) string {
	return filepath.Join(profile, "login.json")
}

func recoverLogin(profile string, jar *fetch.Jar) error {
	path := loginPath(profile)
	if err := privatedir.CheckFile(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return errLogin
	}
	f, err := os.Open(path)
	if err != nil {
		return errLogin
	}
	var journal loginJournal
	err = json.NewDecoder(io.LimitReader(f, loginLimit)).Decode(&journal)
	f.Close()
	if err != nil {
		return errLogin
	}
	if local := journal.Local; local != nil {
		dir := filepath.Join(profile, "storage")
		if privatedir.Ensure(dir, "storage") != nil {
			return errLogin
		}
		err := safefile.Replace(filepath.Join(dir, fileName(local.Origin)), func(w io.Writer) error {
			return json.NewEncoder(w).Encode(local)
		})
		if err != nil {
			return errLogin
		}
	}
	if jar.RestoreLogin(journal.Cookies) != nil || os.Remove(path) != nil {
		return errLogin
	}
	return nil
}

func (s *server) importLogin(ctx context.Context, body io.Reader) (ipc.LoginResult, error) {
	var result ipc.LoginResult
	if body == nil || !s.loginOnly || s.b.config.profile == "" {
		return result, errLogin
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imported {
		return result, errLogin
	}
	data, err := io.ReadAll(io.LimitReader(body, loginLimit+1))
	var login ipc.Login
	if err != nil || len(data) > loginLimit || ipc.Decode(data, &login) != nil || login.Skipped < 0 {
		return result, errLogin
	}
	var journal loginJournal
	journal.Cookies, result = s.b.config.Client.Jar().LoginSnapshot(login)
	if len(login.Storage) > 0 {
		u, err := url.Parse(login.Origin, nil)
		if err != nil || u.Origin() == "null" || u.Origin() != login.Origin || len(login.Origin) > maxOriginLength {
			return result, errLogin
		}
		var a storage.Area
		for _, entry := range login.Storage {
			if _, err := a.Apply(storage.Change{Key: []byte(entry[0]), Value: []byte(entry[1])}); err != nil {
				return result, errLogin
			}
		}
		journal.Local = &diskArea{1, login.Origin, a.Snapshot()}
	}
	if result.Cookies == 0 && journal.Local == nil {
		return result, nil
	}
	err = safefile.Replace(loginPath(s.b.config.profile), func(w io.Writer) error {
		data, err := json.Marshal(journal)
		if err != nil || len(data) > loginLimit {
			return errLogin
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return result, errLogin
	}
	s.imported = true
	return result, nil
}
