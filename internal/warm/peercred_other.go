//go:build unix && !linux && !darwin

package warm

import (
	"errors"
	"net"
)

var errNoPeerCred = errors.New("peer credentials unavailable")

// peerUID is unavailable here. The 0700 directory and 0600 socket still
// keep other users out.
func peerUID(*net.UnixConn) (uint32, error) { return 0, errNoPeerCred }
