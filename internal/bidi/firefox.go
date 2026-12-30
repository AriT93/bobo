package bidi

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/procenv"
)

var ErrFirefoxMissing = errors.New("cannot find the Firefox executable")

func FindFirefox() (string, error) {
	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = []string{"/Applications/Firefox.app/Contents/MacOS/firefox", "/opt/homebrew/bin/firefox"}
	case "windows":
		for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if dir := os.Getenv(key); dir != "" {
				paths = append(paths, filepath.Join(dir, "Mozilla Firefox", "firefox.exe"))
			}
		}
	case "linux":
		paths = []string{"/usr/bin/firefox", "/snap/bin/firefox"}
	}
	for _, path := range append([]string{"firefox"}, paths...) {
		if exe, err := exec.LookPath(path); err == nil {
			return exe, nil
		}
	}
	return "", ErrFirefoxMissing
}

func IsSnap(path string) bool {
	if strings.HasPrefix(filepath.Clean(path), "/snap/") {
		return true
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	if strings.HasPrefix(resolved, "/snap/") {
		return true
	}
	f, err := os.Open(resolved)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	return err == nil && strings.HasPrefix(string(data), "#!") && strings.Contains(string(data), "/snap/bin/firefox")
}

func profileDir(path, home string, snap bool) (string, func() error, error) {
	base := ""
	if snap {
		resolved, err := filepath.EvalSymlinks(home)
		if err != nil {
			return "", nil, err
		}
		home = resolved
		base = filepath.Join(home, "snap", "firefox", "common", "bobo")
	}
	if path == "" {
		if snap {
			if err := os.MkdirAll(base, 0700); err != nil {
				return "", nil, err
			}
		}
		dir, err := os.MkdirTemp(base, "bobo-firefox-")
		if err != nil {
			return "", nil, err
		}
		return dir, func() error { return os.RemoveAll(dir) }, nil
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	if snap {
		// Resolve existing ancestors before creating a profile through a symlink.
		ancestor := dir
		for {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err == nil {
				suffix, err := filepath.Rel(ancestor, dir)
				if err != nil {
					return "", nil, err
				}
				dir = filepath.Join(resolved, suffix)
				break
			}
			if !os.IsNotExist(err) || ancestor == filepath.Dir(ancestor) {
				return "", nil, err
			}
			ancestor = filepath.Dir(ancestor)
		}
		rel, err := filepath.Rel(home, dir)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") ||
			strings.HasPrefix(rel, ".") || strings.HasPrefix(rel, "snap/") && !strings.HasPrefix(rel, "snap/firefox/common/") {
			return "", nil, fmt.Errorf("profile %q is inaccessible to the Firefox snap, use %s", path, base)
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", nil, err
	}
	return dir, func() error { return nil }, nil
}

// Launch starts an isolated headless Firefox. An empty profile uses a private
// temporary directory. Close stops the browser and removes temporary files.
func Launch(ctx context.Context, path string) (*Client, error) {
	return LaunchFirefox(ctx, "", path)
}

func DefaultProfileDir() (string, error) {
	exe, err := FindFirefox()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "linux" && IsSnap(exe) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "snap", "firefox", "common", "bobo", "profile"), nil
	}
	base, err := privatedir.StateBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "firefox"), nil
}

func LaunchFirefox(ctx context.Context, exe, path string) (*Client, error) {
	return launchFirefox(ctx, exe, path, true)
}

// LaunchVisible opens a desktop window on a bobo profile for sign-in.
func LaunchVisible(ctx context.Context, exe, path string) (*Client, error) {
	if path == "" {
		return nil, errors.New("visible sign-in needs a persistent profile")
	}
	return launchFirefox(ctx, exe, path, false)
}

func launchFirefox(ctx context.Context, exe, path string, headless bool) (*Client, error) {
	var err error
	if exe == "" {
		exe, err = FindFirefox()
	} else {
		exe, err = exec.LookPath(exe)
	}
	if err != nil {
		return nil, err
	}
	snap := runtime.GOOS == "linux" && IsSnap(exe)
	var home string
	if snap {
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	dir, remove, err := profileDir(path, home, snap)
	if err != nil {
		return nil, err
	}
	if err := privatedir.Ensure(dir, "profile dir"); err != nil {
		return nil, errors.Join(err, remove())
	}
	if owner, err := CheckProfileInUse(dir); err != nil {
		return nil, errors.Join(err, remove())
	} else if owner != nil {
		return nil, errors.Join(owner, remove())
	}
	if err := prepareProfile(dir); err != nil {
		return nil, errors.Join(err, remove())
	}
	lock, err := lockProfile(dir)
	if err != nil {
		return nil, errors.Join(err, remove())
	}
	cleanupProfile := func() error { return errors.Join(lock.Close(), remove()) }
	if err := writePrefs(dir); err != nil {
		return nil, errors.Join(err, cleanupProfile())
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"--no-remote", "--remote-debugging-port=0", "-profile", dir}
	if headless {
		args = append(args, "--headless")
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = procenv.WithoutCredentials(cmd.Environ())
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, cleanupProfile())
	}
	cmd.Stdout = writer
	cmd.Stderr = writer
	finish, err := startProcess(cmd)
	writer.Close()
	if err != nil {
		reader.Close()
		return nil, errors.Join(err, cleanupProfile())
	}
	exited := make(chan struct{})
	graceful := false
	cleanup := func() error {
		force := true
		if graceful {
			select {
			case <-exited:
				force = false
			case <-time.After(5 * time.Second):
			}
		}
		err := finish(force)
		reader.Close()
		return errors.Join(err, cleanupProfile())
	}
	address, err := endpoint(ctx, reader, exited)
	if err != nil {
		return nil, errors.Join(err, cleanup())
	}
	c, err := Dial(ctx, address)
	if err != nil {
		return nil, errors.Join(err, cleanup())
	}
	c.cleanup = cleanup
	s, err := c.New(ctx, map[string]any{"alwaysMatch": map[string]any{"unhandledPromptBehavior": "dismiss"}})
	version, _ := s.Capabilities["browserVersion"].(string)
	major, _, _ := strings.Cut(version, ".")
	c.Version, _ = strconv.Atoi(major)
	if err != nil {
		return nil, errors.Join(err, c.Close())
	}
	graceful = true
	c.shutdown = func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = c.Call(ctx, "browser.close", nil, nil)
	}
	return c, nil
}

func endpoint(ctx context.Context, reader io.Reader, exited chan struct{}) (string, error) {
	addresses := make(chan string, 1)
	go func() {
		defer close(addresses)
		defer close(exited)
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			_, address, ok := strings.Cut(scanner.Text(), "WebDriver BiDi listening on ")
			if ok {
				addresses <- strings.TrimSpace(address)
				break
			}
		}
		io.Copy(io.Discard, reader)
	}()
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for Firefox BiDi: %w", ctx.Err())
	case address := <-addresses:
		if address == "" {
			return "", errors.New("waiting for BiDi: Firefox exited before announcing an address")
		}
		u, err := url.Parse(address)
		if err != nil {
			return "", err
		}
		u.Path = "/session"
		u.RawQuery = ""
		return u.String(), nil
	}
}
