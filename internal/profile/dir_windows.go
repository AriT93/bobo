//go:build windows

package profile

import "os"

// Windows ACL ownership is enforced by the operating system profile location.
func checkOwner(os.FileInfo, string) error { return nil }
func CurrentUID() int                      { return -1 }
