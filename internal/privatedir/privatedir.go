// Package privatedir keeps engine profile directories private to the user.
package privatedir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// HTTPMarker is the file that names a directory as an http engine profile.
// Chrome must not use such a directory.
const HTTPMarker = "bobo-http-profile"
const BoboMarker = "bobo-bobo-profile"

// Check accepts a directory owned by the current user with mode 0700. A
// symlink is followed only when the link itself is the user's, so a profile
// kept on another disk still works but a planted link does not.
func Check(dir, label string) error {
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

// Ensure creates dir if needed, then applies Check.
func Ensure(dir, label string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return Check(dir, label)
}

// StateBase is $XDG_STATE_HOME/bobo, or ~/.local/state/bobo.
func StateBase() (string, error) {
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

// CheckFile refuses links and files that are not private to this user.
func CheckFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 && runtime.GOOS != "windows" {
		return fmt.Errorf("unsafe profile file")
	}
	return checkOwner(info, "profile file")
}
