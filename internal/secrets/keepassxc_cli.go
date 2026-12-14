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
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// KeePassXCCLI uses keepassxc-cli for databases without Browser Integration.
// Its master password is supplied through stdin and retained only in memory.
type KeePassXCCLI struct {
	Database string
	KeyFile  string
	Bin      string
	Timeout  time.Duration

	mu       sync.Mutex
	password string
}

func newKeePassXCCLI() Vault {
	db := os.Getenv("BOBO_KEEPASSXC_DATABASE")
	if strings.HasPrefix(db, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			db = filepath.Join(home, db[2:])
		}
	}
	return &KeePassXCCLI{Database: db, KeyFile: os.Getenv("BOBO_KEEPASSXC_KEY_FILE")}
}

func (c *KeePassXCCLI) NeedsPassword() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.password == ""
}

func (c *KeePassXCCLI) SetPassword(password string) {
	c.mu.Lock()
	c.password = password
	c.mu.Unlock()
}

func (c *KeePassXCCLI) bin() string {
	if c.Bin != "" {
		return c.Bin
	}
	return "keepassxc-cli"
}

func (c *KeePassXCCLI) run(ctx context.Context, args ...string) ([]byte, error) {
	path, err := exec.LookPath(c.bin())
	if err != nil {
		return nil, ErrNotInstalled
	}
	c.mu.Lock()
	password := c.password
	c.mu.Unlock()
	if password == "" {
		return nil, ErrNotSignedIn
	}
	if c.Database == "" {
		return nil, errors.New("KeePassXC database path is not configured (BOBO_KEEPASSXC_DATABASE)")
	}
	args = append(args, "--pw-stdin")
	if c.KeyFile != "" {
		args = append(args, "--key-file", c.KeyFile)
	}
	args = append(args, c.Database)
	args = compactArgs(args)
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	cmd.Stdin = strings.NewReader(password + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("keepassxc-cli: %w", ctx.Err())
		}
		msg := strings.ToLower(stderr.String())
		if strings.Contains(msg, "password") || strings.Contains(msg, "key file") || strings.Contains(msg, "decrypt") {
			return nil, ErrNotSignedIn
		}
		return nil, errors.New("keepassxc-cli command failed")
	}
	return stdout.Bytes(), nil
}

func compactArgs(args []string) []string {
	out := args[:0]
	for _, arg := range args {
		if arg != "" {
			out = append(out, arg)
		}
	}
	return out
}

type kpCLIEntry struct {
	Title    string `json:"title"`
	Username string `json:"username"`
	Password string `json:"password"`
	URL      string `json:"url"`
	TOTP     string `json:"totp"`
}

func (c *KeePassXCCLI) Find(ctx context.Context, lookup Lookup) ([]Item, error) {
	u, err := url.Parse(lookup.URL)
	if err != nil || u.Hostname() == "" {
		return nil, nil
	}
	out, err := c.run(ctx, "show", "--all", "--totp", "--format", "json", ".")
	if err != nil {
		return nil, err
	}
	var entries []kpCLIEntry
	if json.Unmarshal(out, &entries) != nil {
		return nil, errors.New("keepassxc-cli show: unexpected output")
	}
	var items []Item
	for _, entry := range entries {
		rank := matchRank(hostOf(lookup.URL), hostOf(entry.URL))
		if rank < 0 {
			continue
		}
		items = append(items, Item{ID: entry.Title, Title: pickerLabel(entry.Title), Username: pickerLabel(entry.Username), URLs: []string{entry.URL}, Rank: rank, lookup: lookup})
	}
	return items, nil
}

func (c *KeePassXCCLI) entry(ctx context.Context, item Item) (kpCLIEntry, error) {
	if item.ID == "" || filepath.IsAbs(item.ID) || strings.Contains(item.ID, "..") {
		return kpCLIEntry{}, errors.New("invalid KeePassXC entry")
	}
	out, err := c.run(ctx, "show", "--totp", "--format", "json", item.ID)
	if err != nil {
		return kpCLIEntry{}, err
	}
	var entry kpCLIEntry
	if json.Unmarshal(out, &entry) != nil {
		return kpCLIEntry{}, errors.New("keepassxc-cli show: unexpected output")
	}
	return entry, nil
}

func (c *KeePassXCCLI) Credentials(ctx context.Context, item Item) (Credentials, error) {
	entry, err := c.entry(ctx, item)
	if err != nil {
		return Credentials{}, err
	}
	if entry.Password == "" {
		return Credentials{}, ErrNoPassword
	}
	return Credentials{Username: entry.Username, Password: Secret(entry.Password)}, nil
}

func (c *KeePassXCCLI) OTP(ctx context.Context, item Item) (Secret, error) {
	entry, err := c.entry(ctx, item)
	if err != nil {
		return "", err
	}
	if entry.TOTP == "" {
		return "", errors.New("item has no one-time password")
	}
	return Secret(entry.TOTP), nil
}
