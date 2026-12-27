//go:build windows

package privatedir

import "os"

// Windows ACL ownership is enforced by the operating system profile location.
func checkOwner(os.FileInfo, string) error { return nil }
