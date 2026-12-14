package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/warm"
)

func checkLoginDisplay(goos string, getenv func(string) string) error {
	if goos == "linux" && getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("no display; sign in on another machine with -login and copy the profile, or use -wait-login")
	}
	return nil
}

func visibleLoginAvailability(private, offline bool, profile string) error {
	switch {
	case private:
		return errors.New("visible sign-in is unavailable in private mode")
	case offline:
		return errors.New("visible sign-in is unavailable in offline mode")
	}
	if err := checkLoginDisplay(runtime.GOOS, os.Getenv); err != nil {
		return err
	}
	if profile == "" {
		return errors.New("start bobo with -profile default (or -profile DIR) to sign in")
	}
	return nil
}

func loginTarget(args []string) (string, error) {
	if len(args) == 0 {
		return "about:blank", nil
	}
	if len(args) == 1 {
		u, err := url.Parse(args[0])
		if err == nil && ((u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" || args[0] == "about:blank") {
			return args[0], nil
		}
	}
	return "", cliError{2, errors.New("-login takes at most one HTTP or HTTPS URL")}
}

func loginCommand(ctx context.Context, target, profile string, opts browser.Options, out io.Writer,
	launch func(context.Context, browser.Options, string) error) error {
	if profile == "" {
		profile = "default"
	}
	dir, err := browser.ResolveProfile(profile)
	if err != nil {
		return cliError{2, err}
	}
	opts.ProfileDir = dir
	resp, err := warm.Do(warm.Request{ReleaseProfile: true})
	if err == nil && resp.ExitCode != 0 {
		return errors.New("stop bobo -serve before opening this profile")
	}
	fmt.Fprintln(out, "sign in, then close the window")
	return launch(ctx, opts, target)
}

// signIn owns the browser slot until visible Chrome has closed. A later
// Start opens a fresh browser on the same profile.
func (o *browserOwner) signIn(ctx context.Context, launch func() error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return errors.New("browser is shut down")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	o.closeBrowser()
	return launch()
}
