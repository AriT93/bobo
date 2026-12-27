package browser

import (
	"context"

	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/domstorage"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/storage"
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
		return engine.LoginError("visible sign-in needs a persistent profile")
	}
	if err := privatedir.Ensure(opts.ProfileDir, "profile dir"); err != nil {
		return engine.LoginError("cannot use the Chrome profile directory")
	}
	if owner, err := CheckProfileInUse(opts.ProfileDir); err != nil {
		return engine.LoginError("cannot check the Chrome profile directory")
	} else if owner != nil {
		return owner
	}
	path := chromeExecPath(opts)
	if path == "" {
		return engine.LoginError("Chrome or Chromium is required for visible sign-in; set -chrome or BOBO_CHROME")
	}
	path, err := exec.LookPath(path)
	if err != nil {
		return engine.LoginError("cannot run Chrome; check -chrome or BOBO_CHROME")
	}
	name := filepath.Base(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		name = filepath.Base(resolved)
	}
	if (opts.LoginCapture == nil || !opts.LoginCapture.Headless) && (strings.Contains(name, "headless_shell") || strings.Contains(name, "headless-shell")) {
		return engine.LoginError("visible sign-in needs Chrome or Chromium; set -chrome to a binary with window support")
	}

	// Use the same cookie storage settings as headless Chromium so either
	// process can read the profile. Use Chrome's regular user agent.
	allocOpts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(path), chromedp.UserDataDir(opts.ProfileDir),
		chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-background-mode", true),
		chromedp.Flag("password-store", "basic"), chromedp.Flag("use-mock-keychain", true),
	}
	if opts.LoginCapture != nil {
		allocOpts = append(allocOpts, chromedp.Flag("disable-sync", true), chromedp.Flag("disable-extensions", true))
	}
	if opts.LoginCapture != nil && opts.LoginCapture.Headless {
		allocOpts = append(allocOpts, chromedp.Headless)
	} else {
		allocOpts = append(allocOpts, chromedp.VisibleWindow)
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
		return engine.LoginError("could not start visible Chrome; check the display and close other browsers using this profile")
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
			return engine.LoginError("could not open the sign-in page in Chrome")
		}
	}
	return waitForLoginWindow(ctx, tab, opts.LoginCapture)
}

func waitForLoginWindow(ctx, tab context.Context, capture *engine.LoginCapture) error {
	c := chromedp.FromContext(tab)
	return engine.WatchLogin(ctx, c.Browser.LostConnection, func(check context.Context) bool {
		call, cancel := context.WithCancel(tab)
		defer cancel()
		stop := context.AfterFunc(check, cancel)
		defer stop()
		targets, err := chromedp.Targets(call)
		if err != nil {
			return true
		}
		for _, t := range targets {
			if t.Type == "page" {
				if capture != nil {
					readLogin(call, c, capture)
					if capture.Finish != nil && capture.Finish(capture.Login) {
						return false
					}
				}
				return true
			}
		}
		return false
	})
}

func readLogin(ctx context.Context, c *chromedp.Context, capture *engine.LoginCapture) {
	if result, err := cdp.Call(ctx, c.Browser, storage.GetCookies, storage.GetCookiesParams{}); err == nil {
		capture.Login.Cookies = nil
		capture.Login.Skipped = 0
		for _, cookie := range result.Cookies {
			item := ipc.LoginCookie{Name: cookie.Name, Value: cookie.Value, Domain: cookie.Domain, Path: cookie.Path, SameSite: string(cookie.SameSite), Secure: cookie.Secure, HTTPOnly: cookie.HTTPOnly}
			if !cookie.Session {
				item.Expiry = int64(cookie.Expires)
			}
			if cookie.PartitionKeyOpaque {
				capture.Login.Skipped++
				continue
			}
			if cookie.PartitionKey != nil {
				item.Partition = cookie.PartitionKey.TopLevelSite
			}
			capture.AddCookie(item)
		}
	}
	if capture.Login.Origin == "" {
		return
	}
	id := &domstorage.StorageID{SecurityOrigin: capture.Login.Origin, IsLocalStorage: true}
	result, err := cdp.Call(ctx, c.Target, domstorage.GetDOMStorageItems, domstorage.GetDOMStorageItemsParams{StorageID: id})
	if err == nil {
		capture.Login.Storage = nil
		for _, entry := range result.Entries {
			if len(entry) == 2 {
				capture.Login.Storage = append(capture.Login.Storage, [2]string(entry))
			}
		}
	}
}
