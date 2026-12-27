//go:build unix

package browser

import "os"

func currentUID() int { return os.Geteuid() }
