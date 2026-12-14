package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type bitwarden struct {
	Bin     string
	Timeout time.Duration
}
type passProvider struct {
	Name, Bin string
	Timeout   time.Duration
}

func newBitwarden() Vault       { return &bitwarden{} }
func newPass(name string) Vault { return &passProvider{Name: name} }

func runProvider(ctx context.Context, bin string, timeout time.Duration, args ...string) ([]byte, error) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, ErrNotInstalled
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", bin, ctx.Err())
		}
		low := strings.ToLower(stderr.String())
		if strings.Contains(low, "locked") || strings.Contains(low, "not logged in") || strings.Contains(low, "not signed in") || strings.Contains(low, "session key") {
			return nil, ErrNotSignedIn
		}
		return nil, fmt.Errorf("%s command failed", bin)
	}
	return stdout.Bytes(), nil
}

type bwItem struct {
	ID, Name, Notes string
	Type            int
	Login           struct {
		Username, Password, Totp string
		URIs                     []struct{ URI string }
	}
}

func (b *bitwarden) status(ctx context.Context) error {
	out, err := runProvider(ctx, "bw", b.Timeout, "status")
	if err != nil {
		return err
	}
	var state struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(out, &state) != nil {
		return errors.New("bw status: unexpected output")
	}
	if state.Status != "unlocked" {
		return ErrNotSignedIn
	}
	return nil
}

func (b *bitwarden) list(ctx context.Context) ([]bwItem, error) {
	if err := b.status(ctx); err != nil {
		return nil, err
	}
	out, err := runProvider(ctx, "bw", b.Timeout, "list", "items")
	if err != nil {
		return nil, err
	}
	var items []bwItem
	if json.Unmarshal(out, &items) != nil {
		return nil, errors.New("bw list items: unexpected output")
	}
	return items, nil
}

func (b *bitwarden) Find(ctx context.Context, lookup Lookup) ([]Item, error) {
	u, err := url.Parse(lookup.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, nil
	}
	items, err := b.list(ctx)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, item := range items {
		if item.Type != 0 && item.Type != 1 {
			continue
		}
		it := Item{ID: item.ID, Title: pickerLabel(item.Name), Username: pickerLabel(item.Login.Username), Rank: -1, lookup: lookup}
		for _, ref := range item.Login.URIs {
			if ref.URI == "" {
				continue
			}
			it.URLs = append(it.URLs, ref.URI)
			if r := matchRank(hostOf(lookup.URL), hostOf(ref.URI)); r >= 0 && (it.Rank < 0 || r < it.Rank) {
				it.Rank = r
			}
		}
		if it.Rank >= 0 {
			out = append(out, it)
		}
	}
	sortItems(out)
	return out, nil
}

func (b *bitwarden) get(ctx context.Context, item Item) (bwItem, error) {
	if !idRe.MatchString(item.ID) {
		return bwItem{}, errors.New("invalid item id")
	}
	if err := b.status(ctx); err != nil {
		return bwItem{}, err
	}
	out, err := runProvider(ctx, "bw", b.Timeout, "get", "item", item.ID)
	if err != nil {
		return bwItem{}, err
	}
	var got bwItem
	if json.Unmarshal(out, &got) != nil {
		return bwItem{}, errors.New("bw get item: unexpected output")
	}
	return got, nil
}
func (b *bitwarden) Credentials(ctx context.Context, item Item) (Credentials, error) {
	got, err := b.get(ctx, item)
	if err != nil {
		return Credentials{}, err
	}
	if got.Login.Password == "" {
		return Credentials{}, ErrNoPassword
	}
	return Credentials{Username: got.Login.Username, Password: Secret(got.Login.Password)}, nil
}
func (b *bitwarden) OTP(ctx context.Context, item Item) (Secret, error) {
	if !idRe.MatchString(item.ID) {
		return "", errors.New("invalid item id")
	}
	if err := b.status(ctx); err != nil {
		return "", err
	}
	out, err := runProvider(ctx, "bw", b.Timeout, "get", "totp", item.ID)
	if err != nil {
		return "", err
	}
	code := strings.TrimSpace(string(out))
	if code == "" {
		return "", errors.New("item has no one-time password")
	}
	return Secret(code), nil
}

type passEntry struct {
	username, password, totp string
	urls                     []string
}

func parsePassEntry(out []byte) passEntry {
	var e passEntry
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	if len(lines) > 0 {
		e.password = lines[0]
	}
	for _, line := range lines[1:] {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "user", "username", "login":
			if e.username == "" {
				e.username = v
			}
		case "url", "website":
			if v != "" {
				e.urls = append(e.urls, v)
			}
		case "totp", "otp", "otpauth":
			e.totp = v
		}
	}
	return e
}
func (p *passProvider) bin() string {
	if p.Bin != "" {
		return p.Bin
	}
	return p.Name
}
func (p *passProvider) list(ctx context.Context) ([]string, error) {
	out, err := runProvider(ctx, p.bin(), p.Timeout, "ls", "--flat")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "└── "))
		line = strings.TrimPrefix(line, "├── ")
		line = strings.TrimSuffix(line, ".gpg")
		if line != "" && !strings.HasSuffix(line, "/") {
			names = append(names, line)
		}
	}
	return names, nil
}
func (p *passProvider) read(ctx context.Context, id string) (passEntry, error) {
	if id == "" || strings.HasPrefix(id, "/") || strings.Contains(id, "..") || strings.ContainsAny(id, "\x00\n") {
		return passEntry{}, errors.New("invalid password entry")
	}
	out, err := runProvider(ctx, p.bin(), p.Timeout, "show", id)
	if err != nil {
		return passEntry{}, err
	}
	return parsePassEntry(out), nil
}
func (p *passProvider) Find(ctx context.Context, lookup Lookup) ([]Item, error) {
	u, err := url.Parse(lookup.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, nil
	}
	names, err := p.list(ctx)
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, name := range names {
		e, err := p.read(ctx, name)
		if err != nil {
			return nil, err
		}
		rank := -1
		for _, ref := range e.urls {
			if r := matchRank(hostOf(lookup.URL), hostOf(ref)); r >= 0 && (rank < 0 || r < rank) {
				rank = r
			}
		}
		if rank >= 0 {
			items = append(items, Item{ID: name, Title: pickerLabel(name), Username: pickerLabel(e.username), URLs: e.urls, Rank: rank, lookup: lookup})
		}
	}
	sortItems(items)
	return items, nil
}
func (p *passProvider) Credentials(ctx context.Context, item Item) (Credentials, error) {
	e, err := p.read(ctx, item.ID)
	if err != nil {
		return Credentials{}, err
	}
	if e.password == "" {
		return Credentials{}, ErrNoPassword
	}
	return Credentials{Username: e.username, Password: Secret(e.password)}, nil
}
func (p *passProvider) OTP(ctx context.Context, item Item) (Secret, error) {
	if _, err := p.read(ctx, item.ID); err != nil {
		return "", err
	}
	out, err := runProvider(ctx, p.bin(), p.Timeout, "otp", item.ID)
	if err != nil {
		return "", err
	}
	code := strings.TrimSpace(string(out))
	if code == "" {
		return "", errors.New("item has no one-time password")
	}
	return Secret(code), nil
}

func sortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Rank != items[j].Rank {
			return items[i].Rank < items[j].Rank
		}
		return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title)
	})
}
