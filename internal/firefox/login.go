package firefox

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

func denyDownloads(ctx context.Context, c *bidi.Client) error {
	return c.Call(ctx, "browser.setDownloadBehavior", map[string]any{"downloadBehavior": map[string]string{"type": "denied"}}, nil)
}

// The desktop window uses the same profile as the headless session.
// On systems that keep Firefox alive after the last window closes, the
// empty top-level context list ends the handoff.
func visibleLogin(ctx context.Context, opts engine.Options, address string) error {
	if address != "about:blank" && engine.Origin(address) == "" {
		return engine.LoginError("visible sign-in needs an HTTP or HTTPS URL")
	}
	launch := bidi.LaunchVisible
	if opts.LoginCapture != nil && opts.LoginCapture.Headless {
		launch = bidi.LaunchFirefox
	}
	c, err := launch(ctx, opts.ExecPath, opts.ProfileDir)
	if err != nil {
		if opts.LoginCapture != nil {
			if errors.Is(err, bidi.ErrFirefoxMissing) {
				return engine.LoginError("no browser found; install Firefox")
			}
			return engine.LoginError("could not start Firefox with the temporary sign-in profile")
		}
		return err
	}
	defer c.Close()
	if err := denyDownloads(ctx, c); err != nil {
		return engine.LoginError("could not turn off downloads in Firefox")
	}
	tabs, err := c.GetTree(ctx, bidi.Tree{})
	if err != nil || len(tabs) == 0 {
		return engine.LoginError("could not open a Firefox window")
	}
	if address != "about:blank" {
		if _, err := c.Navigate(ctx, bidi.NavigateOptions{Context: tabs[0].Context, URL: address, Wait: "none"}); err != nil {
			return engine.LoginError("could not open the sign-in page in Firefox")
		}
	}
	return engine.WatchLogin(ctx, c.Done(), func(check context.Context) bool {
		tabs, err := c.GetTree(check, bidi.Tree{})
		if err != nil {
			return true
		}
		if len(tabs) > 0 && opts.LoginCapture != nil {
			readLogin(check, c, tabs, opts.LoginCapture)
			if opts.LoginCapture.Finish != nil && opts.LoginCapture.Finish(opts.LoginCapture.Login) {
				return false
			}
		}
		return len(tabs) > 0
	})
}

func readLogin(ctx context.Context, c *bidi.Client, tabs []bidi.ContextInfo, capture *engine.LoginCapture) {
	if result, err := c.GetCookies(ctx, bidi.CookieQuery{}); err == nil {
		capture.Login.Cookies = nil
		capture.Login.Skipped = 0
		for _, cookie := range result.Cookies {
			value, err := cookie.Value.Bytes()
			if err != nil {
				capture.Login.Skipped++
				continue
			}
			item := ipc.LoginCookie{Name: cookie.Name, Value: string(value), Domain: cookie.Domain, Path: cookie.Path, SameSite: cookie.SameSite, Partition: result.PartitionKey.SourceOrigin}
			if cookie.Secure != nil {
				item.Secure = *cookie.Secure
			}
			if cookie.HTTPOnly != nil {
				item.HTTPOnly = *cookie.HTTPOnly
			}
			if cookie.Expiry != nil {
				item.Expiry = *cookie.Expiry
			}
			capture.AddCookie(item)
		}
	}
	for _, tab := range tabs {
		if capture.Login.Origin == "" || engine.Origin(tab.URL) != capture.Login.Origin {
			continue
		}
		result, err := c.Evaluate(ctx, bidi.Evaluation{
			ScriptOptions: bidi.ScriptOptions{Target: bidi.Target{Context: tab.Context, Sandbox: "bobo-login"}},
			Expression:    `JSON.stringify([location.origin,Object.entries(localStorage)])`,
		})
		var raw string
		var fields []json.RawMessage
		var origin string
		var entries [][2]string
		if err == nil && json.Unmarshal(result.Result.Value, &raw) == nil && json.Unmarshal([]byte(raw), &fields) == nil && len(fields) == 2 &&
			json.Unmarshal(fields[0], &origin) == nil && origin == capture.Login.Origin && json.Unmarshal(fields[1], &entries) == nil {
			capture.Login.Storage = entries
		}
	}
}
