// Package opclock is an operation timeout that stops while a prompt is open.
package opclock

import (
	"sync"
	"time"
)

// Clock is an operation timeout that can be paused while the user is
// answering an authentication prompt.
type Clock struct {
	mu     sync.Mutex
	timer  *time.Timer
	left   time.Duration
	since  time.Time
	paused int
	fire   func()
}

// New starts a clock that calls fire after d.
func New(d time.Duration, fire func()) *Clock {
	return &Clock{timer: time.AfterFunc(d, fire), left: d, since: time.Now(), fire: fire}
}

// Pause stops the clock. Pauses nest. A nil Clock does nothing.
func (c *Clock) Pause() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused++; c.paused == 1 && c.timer.Stop() {
		c.left = max(c.left-time.Since(c.since), time.Millisecond)
	}
}

// Resume undoes one Pause.
func (c *Clock) Resume() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused--; c.paused == 0 {
		c.since = time.Now()
		c.timer = time.AfterFunc(c.left, c.fire)
	}
}

// Stop ends the clock for good.
func (c *Clock) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timer.Stop()
	c.paused = 1 << 20 // later resumes must not restart it
}
