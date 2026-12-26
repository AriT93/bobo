package engine

import (
	"sync"
	"time"
)

// OpClock is an operation timeout that can be paused while the user is
// answering an authentication prompt.
type OpClock struct {
	mu     sync.Mutex
	timer  *time.Timer
	left   time.Duration
	since  time.Time
	paused int
	fire   func()
}

func NewOpClock(d time.Duration, fire func()) *OpClock {
	return &OpClock{timer: time.AfterFunc(d, fire), left: d, since: time.Now(), fire: fire}
}

func (c *OpClock) Pause() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused++; c.paused == 1 && c.timer.Stop() {
		c.left = max(c.left-time.Since(c.since), time.Millisecond)
	}
}

func (c *OpClock) Resume() {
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

func (c *OpClock) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timer.Stop()
	c.paused = 1 << 20 // later resumes must not restart it
}
