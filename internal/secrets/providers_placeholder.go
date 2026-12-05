package secrets

import "context"

type unavailableProvider struct{}

func newBitwarden() Vault                                                { return unavailableProvider{} }
func newPass(string) Vault                                               { return unavailableProvider{} }
func (unavailableProvider) Find(context.Context, Lookup) ([]Item, error) { return nil, ErrNotInstalled }
func (unavailableProvider) Credentials(context.Context, Item) (Credentials, error) {
	return Credentials{}, ErrNotInstalled
}
func (unavailableProvider) OTP(context.Context, Item) (Secret, error) { return "", ErrNoPassword }
