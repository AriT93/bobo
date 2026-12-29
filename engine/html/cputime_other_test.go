//go:build !unix

package html

import "time"

var testStart = time.Now()

func cpuTime() time.Duration { return time.Since(testStart) }
