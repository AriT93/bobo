package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/boboengine"
	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/firefox"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/privatedir"
)

// engines lists the web engines in this binary. Other packages see only
// internal/engine. Tests add fakes.
var engines = engine.Registry{browser.Backend(), firefox.Backend(), httpengine.Backend(), browser.Lightpanda(), boboBackend()}

// unsupported reports a feature that the chosen engine lacks.
func unsupported(b engine.Backend, feature string) error {
	return cliError{2, fmt.Errorf("the %s engine does not support %s", b.Name, feature)}
}

// resolveProfile turns a -profile value into a directory for b's engine.
func resolveProfile(b engine.Backend, profile string) (string, error) {
	if b.ResolveProfile == nil {
		if profile != "" {
			return "", unsupported(b, "profiles; pass -profile \"\"")
		}
		return "", nil
	}
	dir, err := b.ResolveProfile(profile)
	if err != nil {
		return "", cliError{2, err}
	}
	return dir, nil
}

func loginNotice(backend engine.Backend, opts engine.Options) (string, error) {
	if backend.LoginNotice != nil {
		return backend.LoginNotice(opts)
	}
	return "sign in, then close the window", nil
}

func loginBrowser(opts engine.Options) (engine.Backend, string, error) {
	path := opts.LoginBrowser
	if path == "" {
		path = browser.FindChrome()
	}
	name := strings.ToLower(filepath.Base(path))
	if resolved, err := filepath.EvalSymlinks(path); err == nil && strings.Contains(filepath.Base(resolved), "headless") {
		name = "headless"
	}
	if path == "" || strings.Contains(name, "headless") {
		path, _ = bidi.FindFirefox()
		name = "firefox"
	}
	exe, err := exec.LookPath(path)
	if err != nil {
		return engine.Backend{}, "", errors.New("no browser found; install Chrome, Chromium or Firefox")
	}
	if strings.Contains(name, "firefox") {
		return firefox.Backend(), exe, nil
	}
	return browser.Backend(), exe, nil
}

func boboBackend() engine.Backend {
	backend := boboengine.Backend()
	backend.LoginNotice = func(opts engine.Options) (string, error) {
		b, exe, err := loginBrowser(opts)
		if err != nil {
			return "", err
		}
		name := "Chrome"
		if b.Name == "firefox" {
			name = "Firefox"
		} else if strings.Contains(strings.ToLower(exe), "chromium") {
			name = "Chromium"
		}
		return "Use " + name + ". Close to copy sign-in to bobo’s profile. Esc cancels.", nil
	}
	backend.VisibleLogin = func(ctx context.Context, opts engine.Options, target string) error {
		b, exe, err := loginBrowser(opts)
		if err != nil {
			return err
		}
		opts.LoginBrowser = exe
		base, err := privatedir.StateBase()
		if err != nil {
			return err
		}
		if strings.HasPrefix(exe, "/snap/") || b.Name == "firefox" && bidi.IsSnap(exe) {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			name := "chromium"
			if b.Name == "firefox" {
				name = "firefox"
			}
			base = filepath.Join(home, "snap", name, "common", "bobo")
		}
		return boboengine.BorrowLogin(ctx, opts, target, b, base)
	}
	return backend
}

func findChrome() string { return browser.FindChrome() }

func startChrome(opts engine.Options) (engine.Engine, error) { return browser.Backend().Start(opts) }

// sharedSession is a Chrome session that tells its owner when it ends. It
// embeds the browser so that the optional interfaces of the session stay.
type sharedSession struct {
	*browser.Browser
	once sync.Once
	done func()
}

func onClose(s engine.Session, done func()) engine.Session {
	return &sharedSession{Browser: s.(*browser.Browser), done: done}
}

func (s *sharedSession) Close() {
	s.once.Do(func() {
		s.Browser.Close()
		s.done()
	})
}
