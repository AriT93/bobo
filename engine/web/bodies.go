package web

import (
	"errors"
	"time"
)

// bodyIdle is how long a response may stay open while no script reads it. An
// open response holds one of the requests that the page may have at one time,
// and a connection of the broker. Tests shorten it.
var bodyIdle = 30 * time.Second

var errIdle = errors.New("the response was not read in time")

// completer is a body that knows when all of it has arrived.
type completer interface{ Complete() bool }

// rest starts the time that the body may wait for its next read.
func (x *exchange) rest() {
	if x.body == nil {
		return
	}
	if x.idle != nil {
		x.idle.Reset(bodyIdle)
		return
	}
	// The timer does not hold x, so that a dropped response can go.
	body, cancel, expired := x.body, x.cancel, x.expired
	x.idle = time.AfterFunc(bodyIdle, func() {
		// What has arrived in full keeps nothing open and may be read later.
		if c, ok := body.(completer); ok && c.Complete() {
			return
		}
		expired.Store(true)
		cancel()
		body.Close()
	})
}

// wake stops the time.
func (x *exchange) wake() {
	if x.idle != nil {
		x.idle.Stop()
	}
}
