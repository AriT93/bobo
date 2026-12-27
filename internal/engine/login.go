package engine

import (
	"context"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// LoginError is a fixed message safe to show without browser diagnostics.
type LoginError string

func (e LoginError) Error() string { return string(e) }

// LoginCapture is used only with a fresh browser profile.
type LoginCapture struct {
	Headless bool                 // tests
	Finish   func(ipc.Login) bool // tests
	Login    ipc.Login
}

func (c *LoginCapture) AddCookie(cookie ipc.LoginCookie) {
	cookie.HostOnly = !strings.HasPrefix(cookie.Domain, ".")
	cookie.Domain = strings.TrimPrefix(cookie.Domain, ".")
	c.Login.Cookies = append(c.Login.Cookies, cookie)
}

// WatchLogin keeps the last successful readings across navigations and
// shutdown. Browsers may stay alive after their last window closes.
func WatchLogin(ctx context.Context, done <-chan struct{}, poll func(context.Context) bool) error {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return ctx.Err()
		case <-tick.C:
			check, cancel := context.WithTimeout(ctx, 3*time.Second)
			open := poll(check)
			cancel()
			if !open {
				return ctx.Err()
			}
		}
	}
}
