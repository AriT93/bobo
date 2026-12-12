//go:build windows

package browser

import "os"

// Windows ACL ownership is enforced by the operating system profile location.
func checkOwner(os.FileInfo, string) error { return nil }
func currentUID() int                      { return -1 }
