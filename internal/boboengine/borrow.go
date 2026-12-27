package boboengine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engineproc"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/privatedir"
)

var errTemporary = errors.New("could not prepare a private sign-in profile")

// The lock lives beside the empty browser profile, so it also protects the
// interval before the browser takes its own lock.
func temporaryProfile(base string, browser engine.Backend) (string, func() error, error) {
	root := filepath.Join(base, "sign-in")
	if privatedir.Ensure(root, "sign-in") != nil {
		return "", nil, errTemporary
	}
	release, owner, err := httpengine.LockProfile(root)
	if err != nil || owner != nil {
		return "", nil, errTemporary
	}
	defer release()
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", nil, errTemporary
	}
	prefix := browser.Name + "-"
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		unlock, owner, err := httpengine.LockProfile(dir)
		if err != nil || owner != nil {
			continue
		}
		owner, err = browser.CheckProfileInUse(filepath.Join(dir, "profile"))
		if err == nil && owner == nil {
			_ = os.RemoveAll(dir)
		}
		unlock()
	}
	dir, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", nil, errTemporary
	}
	unlock, owner, err := httpengine.LockProfile(dir)
	if err != nil || owner != nil {
		_ = os.RemoveAll(dir)
		return "", nil, errTemporary
	}
	remove := func() error {
		defer unlock()
		return os.RemoveAll(dir)
	}
	profile := filepath.Join(dir, "profile")
	if os.Mkdir(profile, 0700) != nil {
		_ = remove()
		return "", nil, errTemporary
	}
	return profile, remove, nil
}

func BorrowLogin(ctx context.Context, opts engine.Options, target string, browser engine.Backend, base string) error {
	if opts.Version == "" {
		opts.Version = "dev"
	}
	if opts.ProfileDir == "" {
		return errors.New("visible sign-in needs a persistent profile")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.LoginBrowser != "" {
		if _, err := exec.LookPath(opts.LoginBrowser); err != nil {
			return errors.New("no browser found; check -chrome or BOBO_CHROME")
		}
	}
	if opts.LoginCapture == nil || !opts.LoginCapture.Headless {
		if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("no display for visible sign-in")
		}
		if strings.Contains(filepath.Base(opts.LoginBrowser), "headless") {
			return errors.New("visible sign-in needs a browser with window support")
		}
	}
	profile, remove, err := temporaryProfile(base, browser)
	if err != nil {
		return err
	}
	capture := &engine.LoginCapture{}
	if opts.LoginCapture != nil {
		capture.Headless = opts.LoginCapture.Headless
		capture.Finish = opts.LoginCapture.Finish
	}
	capture.Login.Origin = engine.Origin(target)
	err = browser.VisibleLogin(ctx, engine.Options{ExecPath: opts.LoginBrowser, ProfileDir: profile, NoSandbox: opts.NoSandbox, LoginCapture: capture}, target)
	if remove() != nil {
		return errors.New("could not remove the temporary sign-in profile")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		var safe engine.LoginError
		if errors.As(err, &safe) {
			return safe
		}
		return errors.New("could not open the sign-in window; check the browser and display")
	}
	if len(capture.Login.Cookies) == 0 && len(capture.Login.Storage) == 0 && capture.Login.Skipped == 0 {
		return errors.New("the window closed without setting any cookies or local storage")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	proc, err := engineproc.Start(ctx, engineproc.Options{Version: opts.Version, Path: opts.ExecPath,
		BrokerOptions: ipc.BrokerOptions{Profile: opts.ProfileDir, LoginOnly: true}})
	if err != nil {
		return errors.New("could not open the bobo profile for sign-in; check bobo-engine and close other sessions")
	}
	defer proc.Close()
	result, err := proc.ImportLogin(ctx, capture.Login)
	if err != nil {
		return errors.New("could not import sign-in into the bobo profile")
	}
	sites := "sites"
	if result.Sites == 1 {
		sites = "site"
	}
	report := fmt.Sprintf("signed in: %d cookies for %d %s", result.Cookies, result.Sites, sites)
	if result.Skipped > 0 {
		report += fmt.Sprintf(" (%d skipped)", result.Skipped)
	}
	if opts.LoginReport != nil {
		opts.LoginReport(report)
	}
	return nil
}
