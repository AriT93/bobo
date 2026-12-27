package firefox

import (
	"context"
	"errors"
	"time"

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
		return errors.New("visible sign-in needs an HTTP or HTTPS URL")
	}
	c, err := bidi.LaunchVisible(ctx, opts.ExecPath, opts.ProfileDir)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := denyDownloads(ctx, c); err != nil {
		return err
	}
	tabs, err := c.GetTree(ctx, bidi.Tree{})
	if err != nil || len(tabs) == 0 {
		return errors.New("could not open a Firefox window")
	}
	if address != "about:blank" {
		if _, err := c.Navigate(ctx, bidi.NavigateOptions{Context: tabs[0].Context, URL: address, Wait: "none"}); err != nil {
			return errors.New("could not open the sign-in page in Firefox")
		}
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.Done():
			return nil
		case <-tick.C:
			check, cancel := context.WithTimeout(ctx, time.Second)
			tabs, err := c.GetTree(check, bidi.Tree{})
			cancel()
			if err == nil && len(tabs) == 0 {
				return nil
			}
		}
	}
}
