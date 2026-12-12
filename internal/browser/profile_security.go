package browser

import (
	"fmt"
	"os"
	"path/filepath"
)

func checkPrivateDir(dir, label string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: not a directory", label)
	}
	if err := checkOwner(fi, label); err != nil {
		return err
	}
	if fi.Mode().Perm()&0o700 != 0o700 || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s: permissions %o are not private and usable (want 700)", label, fi.Mode().Perm())
	}
	return nil
}

func ensurePrivateDir(dir, label string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return checkPrivateDir(dir, label)
}

func checkSandbox(opts Options) error {
	if currentUID() == 0 && !opts.NoSandbox {
		return fmt.Errorf("refusing to start Chromium as root without its sandbox; run as a non-root user or explicitly pass -no-sandbox")
	}
	return nil
}

func defaultProfileBase() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "bobo"), nil
}
