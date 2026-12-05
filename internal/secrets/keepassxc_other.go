//go:build !darwin && !linux

package secrets

import (
	"context"
	"errors"
)

type unavailableKeePassXC struct{}

func newKeePassXC() Vault { return unavailableKeePassXC{} }

var errKeePassUnsupported = errors.New("KeePassXC browser integration is available on Linux and macOS")

func (unavailableKeePassXC) Find(context.Context, Lookup) ([]Item, error) {
	return nil, errKeePassUnsupported
}

func (unavailableKeePassXC) Credentials(context.Context, Item) (Credentials, error) {
	return Credentials{}, errKeePassUnsupported
}

func (unavailableKeePassXC) OTP(context.Context, Item) (Secret, error) {
	return "", errKeePassUnsupported
}
