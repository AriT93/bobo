package browser

import (
	"fmt"
	"os"
	"path/filepath"
)

// checkPrivateDir accepts a directory owned by the current user with mode
// 0700. A symlink is followed only when the link itself is the user's, so a
// profile kept on another disk still works but a planted link does not.
func checkPrivateDir(dir, label string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		if err := checkOwner(fi, label+" link"); err != nil {
			return err
		}
		if fi, err = os.Stat(dir); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s: not a directory", label)
	}
	if err := checkOwner(fi, label); err != nil {
		return err
	}
	if fi.Mode().Perm() != 0o700 {
		// The directory is the user's own, so tightening it is safe and
		// spares people whose mkdir made it 0755.
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if fi, err = os.Stat(dir); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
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

// CheckProfileInUse reports whether Chrome's SingletonLock belongs to a live
// process on this host. It does not modify the profile directory.
func CheckProfileInUse(dir string) (*ProfileInUseError, error) {
	return checkProfileInUse(dir)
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
