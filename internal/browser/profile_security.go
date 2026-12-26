package browser

import "fmt"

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
