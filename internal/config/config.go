// Package config reads bobo's TOML configuration file,
// $XDG_CONFIG_HOME/bobo/config.toml by default.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"

	"github.com/AriT93/bobo/internal/siterules"
)

// None as the config path disables the config file.
const None = "none"

// File is the parsed config file. A nil pointer means the key is not set.
type File struct {
	General  General            `toml:"general"`
	Diff     Diff               `toml:"diff"`
	Open     Open               `toml:"open"`
	Search   Search             `toml:"search"`
	Cache    Cache              `toml:"cache"`
	Feeds    Feeds              `toml:"feeds"`
	Secrets  Secrets            `toml:"secrets"`
	Notion   Notion             `toml:"notion"`
	Obsidian Obsidian           `toml:"obsidian"`
	SSO      SSO                `toml:"sso"`
	Keys     Keys               `toml:"keys"`
	Commands map[string]Command `toml:"commands"`
	LSP      map[string]LSP     `toml:"lsp"`
	Forge    map[string]Forge   `toml:"forge"`
	Site     []siterules.Spec   `toml:"site"`
}

// Notion controls the destination and credentials for Notion exports.
type Notion struct {
	DataSource   *string  `toml:"data_source"`
	TitleProp    *string  `toml:"title_prop"`
	URLProp      *string  `toml:"url_prop"`
	TokenCommand []string `toml:"token_command"`
}

// Obsidian controls page exports and quote appends into a local vault.
type Obsidian struct {
	Vault  *string `toml:"vault"`
	Folder *string `toml:"folder"`
	Tags   *string `toml:"tags"`
	Open   *string `toml:"open"`
	Inbox  *string `toml:"inbox"`
}

// LSP is one entry of the [lsp] table, keyed by a language name or alias
// ("go", "ruby", "rb", "typescript"). An empty command turns the
// language's server off.
type LSP struct {
	Command    []string `toml:"command"`
	Markers    []string `toml:"markers"`     // workspace root marker files, nearest first
	LanguageID string   `toml:"language_id"` // LSP languageId; default from the language
}

// Forge is one entry of the [forge] table, keyed by a host name such as
// "git.example.org". Type is "github" (GitHub Enterprise) or "forgejo"
// (Forgejo and Gitea). Empty means bobo detects the forge from the host.
// TokenEnv names an environment variable that holds the token. TokenCommand
// is run without a shell, and its standard output is the token.
type Forge struct {
	Type         string   `toml:"type"`
	TokenEnv     string   `toml:"token_env"`
	TokenCommand []string `toml:"token_command"`
}

// Command is one entry of the [commands] table, keyed "1" to "9".
type Command struct {
	Name        string `toml:"name"`
	Run         string `toml:"run"`
	Input       string `toml:"input"` // text, selection, or none; empty means text
	Interactive bool   `toml:"interactive"`
}

// General holds settings that also have a flag or environment variable.
type General struct {
	TerminalStatus      *bool   `toml:"terminal_status"`
	Home                *string `toml:"home"`
	Engine              *string `toml:"engine"`
	Images              *string `toml:"images"`
	Colors              *string `toml:"colors"`
	Width               *int    `toml:"width"`
	Center              *bool   `toml:"center"`
	Profile             *string `toml:"profile"`
	ExportDir           *string `toml:"export_dir"`
	EmacsClient         *string `toml:"emacsclient"`
	OrgProtocol         *string `toml:"org_protocol"`
	OrgProtocolTemplate *string `toml:"org_protocol_template"`
	PDFLayout           *bool   `toml:"pdf_layout"`
	Opener              *string `toml:"opener"`
	Subscribe           *string `toml:"subscribe"`
	Inbox               *string `toml:"inbox"`
	// InboxViaEmacs appends to the inbox through emacsclient --eval.
	InboxViaEmacs *bool `toml:"inbox_via_emacs"`
	// WaitLogin is how long bobo watches a sign-in page, a Go duration.
	WaitLogin *string `toml:"wait_login"`
}

// Diff controls how diff views are rendered.
type Diff struct {
	Palette *string `toml:"palette"`
	Prose   *bool   `toml:"prose"`
}

// Secrets holds the password manager preference.
type Secrets struct {
	Provider *string `toml:"provider"`
}

// SSO holds single sign-on settings.
type SSO struct {
	// LocalAccess lists origins, such as "https://*.okta.com", that may
	// reach apps on this computer (Okta FastPass).
	LocalAccess []string `toml:"local_access"`
}

// Cache holds the disk cache settings.
type Cache struct {
	MaxAge  *string `toml:"max_age"`  // a Go duration such as "30m"
	MaxSize *string `toml:"max_size"` // bytes, or a size such as "200MB"
}

// Feeds controls how often the reader refreshes subscriptions.
type Feeds struct {
	Refresh *string `toml:"refresh"`
}

// Search holds the default search template and the search keywords. An
// empty keyword template removes a built-in keyword.
type Search struct {
	Default  *string           `toml:"default"`
	Keywords map[string]string `toml:"keywords"`
}

// Path returns the config file to read and whether it was named explicitly
// (by -config or $BOBO_CONFIG). An explicit file must exist. The path is
// empty when the config file is disabled with "none".
func Path(flagVal string, flagSet bool, getenv func(string) string) (path string, explicit bool, err error) {
	switch {
	case flagSet:
		path, explicit = flagVal, true
	case getenv("BOBO_CONFIG") != "":
		path, explicit = getenv("BOBO_CONFIG"), true
	default:
		base := getenv("XDG_CONFIG_HOME")
		if base == "" || !filepath.IsAbs(base) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", false, nil
			}
			base = filepath.Join(home, ".config")
		}
		return filepath.Join(base, "bobo", "config.toml"), false, nil
	}
	if path == None {
		return "", true, nil
	}
	if path == "" {
		return "", true, errors.New("-config / BOBO_CONFIG: empty path (use none to disable the config file)")
	}
	return path, explicit, nil
}

// Load reads the config file at path. An empty path, or a missing file that
// was not named explicitly, gives an empty File. Unknown keys are returned
// as warnings, not errors.
func Load(path string, explicit bool) (*File, []string, error) {
	var f File
	if path == "" {
		return &f, nil, nil
	}
	md, err := toml.DecodeFile(path, &f)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && !explicit {
			return &File{}, nil, nil
		}
		return nil, nil, fmt.Errorf("config %s: %w", path, err)
	}
	var warnings []string
	for _, k := range md.Undecoded() {
		warnings = append(warnings, fmt.Sprintf("config %s: unknown key %s", path, k))
	}
	for _, host := range slices.Sorted(maps.Keys(f.Forge)) {
		switch t := f.Forge[host].Type; t {
		case "", "github", "forgejo":
		default:
			return nil, nil, fmt.Errorf("config %s: [forge.%q] type %q: want github or forgejo", path, host, t)
		}
	}
	slices.Sort(warnings)
	return &f, warnings, nil
}
