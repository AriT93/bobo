package cli

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/archive"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/ui"
	"github.com/AriT93/bobo/internal/warm"
)

func TestLoginCLIUsage(t *testing.T) {
	t.Setenv("BOBO_PRIVATE", "true")
	if err := runTest([]string{"-login"}); exitCode(err) != 2 || !strings.Contains(err.Error(), "-private") {
		t.Fatalf("private login: %v", err)
	}
	for _, args := range [][]string{
		{"-login", "-private=false", "-dump", "https://login.test"},
		{"-login", "-private=false", "-offline"},
		{"-login", "-private=false", "https://login.test", "https://other.test"},
		{"-login", "-private=false", "--", "--incognito"},
	} {
		if err := runTest(args); exitCode(err) != 2 {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestLoginNoDisplay(t *testing.T) {
	for _, env := range []map[string]string{
		{},
		{"DISPLAY": ":0"},
		{"WAYLAND_DISPLAY": "wayland-0"},
	} {
		err := checkLoginDisplay("linux", func(key string) string { return env[key] })
		if (err != nil) != (len(env) == 0) {
			t.Errorf("%v: %v", env, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "no display") || !strings.Contains(err.Error(), "-wait-login")) {
			t.Errorf("missing guidance: %v", err)
		}
	}
}

func TestLoginCommand(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_RUNTIME_DIR", "")
	for _, tc := range []struct {
		args                          []string
		profile, wantProfile, wantURL string
	}{
		{nil, "", filepath.Join(state, "bobo", "profile"), "about:blank"},
		{[]string{"https://login.test/path"}, filepath.Join(state, "custom"), filepath.Join(state, "custom"), "https://login.test/path"},
	} {
		var out bytes.Buffer
		called := false
		target, err := loginTarget(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		backend := engines[0]
		backend.VisibleLogin = func(_ context.Context, opts engine.Options, target string) error {
			called = true
			if target != tc.wantURL || opts.ProfileDir != tc.wantProfile || opts.ExecPath != "/custom/chrome" || !opts.NoSandbox {
				t.Errorf("launch: %q %+v", target, opts)
			}
			return nil
		}
		err = loginCommand(context.Background(), backend, target, tc.profile, engine.Options{ExecPath: "/custom/chrome", NoSandbox: true}, &out)
		if err != nil || !called || out.String() != "sign in, then close the window\n" {
			t.Fatalf("called=%v output=%q error=%v", called, out.String(), err)
		}
	}
}

func TestWarmBrowserAcknowledgesProfileRelease(t *testing.T) {
	handler := warmHandler("chrome", nil, archive.Client{})
	resp := handler(context.Background(), warm.Request{ReleaseProfile: true})
	if resp.ExitCode != 0 || len(resp.Stdout) != 0 || len(resp.Stderr) != 0 || resp.Error != "" {
		t.Fatalf("profile release: %+v", resp)
	}
}

func TestBrowserOwnerVisibleLoginHandoff(t *testing.T) {
	for _, launchErr := range []error{nil, errors.New("launch failed")} {
		var events []string
		o := &browserOwner{open: func() (ui.Loader, closer, error) {
			events = append(events, "start headless")
			return nopLoader{}, loginCloser(func() { events = append(events, "close headless") }), nil
		}}
		if _, err := o.Start(); err != nil {
			t.Fatal(err)
		}
		err := o.signIn(context.Background(), func() error {
			events = append(events, "run visible")
			return launchErr
		})
		if err != launchErr {
			t.Fatalf("sign-in: %v", err)
		}
		if _, err := o.Start(); err != nil {
			t.Fatal(err)
		}
		o.Close()
		want := []string{"start headless", "close headless", "run visible", "start headless", "close headless"}
		if !slices.Equal(events, want) {
			t.Errorf("got %v, want %v", events, want)
		}
	}
}

type loginCloser func()

func (c loginCloser) Close() { c() }
