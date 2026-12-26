//go:build !unix

package warm

import (
	"context"
	"errors"
	"time"
)

var errUnsupported = errors.New("the warm browser daemon needs a Unix platform")

// Config is unused on this platform.
type Config struct {
	Dir     string
	Idle    time.Duration
	Handler Handler
	Engine  string
	Ready   func(path string)
}

// Serve is unsupported here.
func Serve(context.Context, Config) error { return errUnsupported }

// Do reports that no daemon can exist here.
func Do(Request) (*Response, error) { return nil, ErrNoDaemon }
