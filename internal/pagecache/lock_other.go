//go:build !unix && !windows

package pagecache

import (
	"errors"
	"os"
)

func lockCache(*os.File) error {
	return errors.ErrUnsupported
}
