//go:build windows

package browser

func checkProfileInUse(string) (*ProfileInUseError, error) { return nil, nil }
