package secrets

import "os/exec"

const (
	ProviderAuto      = "auto"
	Provider1Password = "1password"
	ProviderKeePassXC = "keepassxc"
)

// ValidProvider reports whether name is a supported provider preference.
func ValidProvider(name string) bool {
	switch name {
	case ProviderAuto, Provider1Password, ProviderKeePassXC:
		return true
	}
	return false
}

// NewVault selects the provider for this TUI session. Auto keeps 1Password
// first when op is installed and otherwise uses KeePassXC.
func NewVault(name string) Vault {
	if name == ProviderAuto {
		if _, err := exec.LookPath("op"); err == nil {
			name = Provider1Password
		} else {
			name = ProviderKeePassXC
		}
	}
	if name == ProviderKeePassXC {
		return newKeePassXC()
	}
	return &Client{}
}
