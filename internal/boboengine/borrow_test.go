package boboengine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/engine"
)

func TestBorrowCleanup(t *testing.T) {
	base := t.TempDir()
	opts := engine.Options{LoginCapture: &engine.LoginCapture{Headless: true}, ProfileDir: filepath.Join(base, "profile")}
	browser := engine.Backend{Name: "chrome", CheckProfileInUse: func(dir string) (*engine.ProfileInUseError, error) {
		if strings.Contains(dir, "chrome-live") {
			return &engine.ProfileInUseError{}, nil
		}
		return nil, nil
	}}
	for _, name := range []string{"chrome-live", "chrome-stale"} {
		if err := os.MkdirAll(filepath.Join(base, "sign-in", name, "profile"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"error", "empty", "cancel"} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var profile string
		browser.VisibleLogin = func(_ context.Context, o engine.Options, target string) error {
			profile = o.ProfileDir
			fi, err := os.Stat(profile)
			if err != nil || fi.Mode().Perm() != 0700 || profile == opts.ProfileDir {
				t.Fatal("unsafe temporary profile")
			}
			if entries, err := os.ReadDir(profile); err != nil || len(entries) != 0 {
				t.Fatal("profile is not empty")
			}
			switch mode {
			case "cancel":
				cancel()
			case "error":
				return errors.New("private diagnostic")
			}
			return nil
		}
		err := BorrowLogin(ctx, opts, "https://example.test", browser, base)
		if err == nil || strings.Contains(err.Error(), "private diagnostic") || mode == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := os.Stat(profile); !os.IsNotExist(err) {
			t.Fatal("profile left behind")
		}
	}
	if _, err := os.Stat(filepath.Join(base, "sign-in", "chrome-stale")); !os.IsNotExist(err) {
		t.Fatal("stale profile left behind")
	}
	if _, err := os.Stat(filepath.Join(base, "sign-in", "chrome-live")); err != nil {
		t.Fatal("removed live profile")
	}
}
