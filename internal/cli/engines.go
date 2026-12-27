package cli

import (
	"fmt"

	"github.com/AriT93/bobo/internal/boboengine"
	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/firefox"
	"github.com/AriT93/bobo/internal/httpengine"
)

// engines lists the web engines in this binary. Other packages see only
// internal/engine. Tests add fakes.
var engines = engine.Registry{browser.Backend(), firefox.Backend(), httpengine.Backend(), browser.Lightpanda(), boboengine.Backend()}

// unsupported reports a feature that the chosen engine lacks.
func unsupported(b engine.Backend, feature string) error {
	return cliError{2, fmt.Errorf("the %s engine does not support %s", b.Name, feature)}
}

// resolveProfile turns a -profile value into a directory for b's engine.
func resolveProfile(b engine.Backend, profile string) (string, error) {
	if b.ResolveProfile == nil {
		if profile != "" {
			return "", unsupported(b, "profiles; pass -profile \"\"")
		}
		return "", nil
	}
	dir, err := b.ResolveProfile(profile)
	if err != nil {
		return "", cliError{2, err}
	}
	return dir, nil
}
