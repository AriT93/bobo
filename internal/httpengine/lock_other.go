//go:build !(linux || darwin || freebsd || netbsd || openbsd)

package httpengine

import "github.com/AriT93/bobo/internal/engine"

// Profiles are not locked here, as with Chrome profiles.
func lockProfile(string) (func(), *engine.ProfileInUseError, error) { return func() {}, nil, nil }

func profileOwner(string) (*engine.ProfileInUseError, error) { return nil, nil }
