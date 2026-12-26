package browser

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/privatedir"
)

// VisibleLogin opens a normal Chrome window on the supplied persistent
// profile. The caller must release its headless browser before calling it.
func VisibleLogin(ctx context.Context, opts Options, destination string) error {
	if err := checkSandbox(opts); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.ProfileDir == "" {
		return errors.New("visible sign-in needs a persistent profile")
	}
	if err := privatedir.Ensure(opts.ProfileDir, "profile dir"); err != nil {
		return err
	}
	if owner, err := CheckProfileInUse(opts.ProfileDir); err != nil {
		return err
	} else if owner != nil {
		return owner
	}
	path := chromeExecPath(opts)
	if path == "" {
		//lint:ignore ST1005 Chrome is a proper name.
		return errors.New("Chrome or Chromium is required for visible sign-in; set -chrome or BOBO_CHROME")
	}
	path, err := exec.LookPath(path)
	if err != nil {
		return errors.New("cannot run Chrome; check -chrome or BOBO_CHROME")
	}
	name := filepath.Base(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		name = filepath.Base(resolved)
	}
	if strings.Contains(name, "headless_shell") || strings.Contains(name, "headless-shell") {
		return errors.New("visible sign-in needs Chrome or Chromium; set -chrome to a binary with window support")
	}

	// Use the same cookie storage settings as headless Chromium so either
	// process can read the profile. Use Chrome's regular user agent.
	allocOpts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(path), chromedp.UserDataDir(opts.ProfileDir),
		chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck, chromedp.VisibleWindow,
		chromedp.Flag("disable-background-mode", true),
		chromedp.Flag("password-store", "basic"), chromedp.Flag("use-mock-keychain", true),
	}
	if opts.NoSandbox {
		allocOpts = append(allocOpts, chromedp.NoSandbox)
	}
	process, stopProcess := context.WithCancel(context.Background())
	defer stopProcess()
	alloc, cancelAlloc := chromedp.NewExecAllocator(process, allocOpts...)
	defer cancelAlloc()
	discard := func(string, ...any) {}
	tab, cancelTab := chromedp.NewContext(alloc, chromedp.WithLogf(discard), chromedp.WithErrorf(discard))
	defer cancelTab()

	startup, cancelStartup := context.WithTimeout(ctx, 30*time.Second)
	stopStartup := context.AfterFunc(startup, stopProcess)
	_, err = chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0"))
	stopStartup()
	cancelStartup()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Chromium diagnostics can include page URLs or credentials.
		return errors.New("could not start visible Chrome; check the display and close other browsers using this profile")
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(tab, 5*time.Second)
		defer cancel()
		if tab.Err() == nil {
			_ = chromedp.Cancel(shutdown)
		}
	}()

	if destination != "about:blank" {
		open, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := cdp.Call(open, chromedp.FromContext(tab).Target, page.Navigate, page.NavigateParams{URL: destination})
		cancel()
		if err != nil && tab.Err() == nil && ctx.Err() == nil {
			return errors.New("could not open the sign-in page in Chrome")
		}
	}
	return waitForLoginWindow(ctx, tab)
}

func waitForLoginWindow(ctx, tab context.Context) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-chromedp.FromContext(tab).Browser.LostConnection:
			return chromedp.WaitClosed(tab)
		case <-ticker.C:
			// On macOS Chrome can stay running after its last window
			// closes. A remaining page keeps the window session alive.
			check, cancel := context.WithTimeout(tab, time.Second)
			targets, err := chromedp.Targets(check)
			cancel()
			if err != nil {
				continue
			}
			open := false
			for _, t := range targets {
				if t.Type == "page" {
					open = true
					break
				}
			}
			if !open {
				return nil
			}
		}
	}
}
