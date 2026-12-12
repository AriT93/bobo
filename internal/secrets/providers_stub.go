//go:build !darwin && !linux && !windows

package secrets

import "context"

func newKeePassXCCLI() Vault                                       { return &KeePassXCCLI{} }
func (*KeePassXCCLI) Find(context.Context, Lookup) ([]Item, error) { return nil, ErrNotInstalled }
func (*KeePassXCCLI) Credentials(context.Context, Item) (Credentials, error) {
	return Credentials{}, ErrNotInstalled
}
func (*KeePassXCCLI) OTP(context.Context, Item) (Secret, error) { return "", ErrNoPassword }
