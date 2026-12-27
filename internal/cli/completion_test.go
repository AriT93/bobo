package cli

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// TestCarapaceSpec checks that the spec lists every -help flag, marks
// value flags with "=", and completes fixed values.
func TestCarapaceSpec(t *testing.T) {
	spec, _, err := runCapture(t, "-completion", "carapace")
	if err != nil {
		t.Fatal(err)
	}
	_, usage, err := runCapture(t, "-help")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)^  -([\w-]+)( \w+)?`).FindAllStringSubmatch(usage, -1) {
		key := "  -" + m[1]
		if m[2] != "" {
			key += "="
		}
		if !strings.Contains(spec, "\n"+key+": ") {
			t.Errorf("spec lacks %q", key)
		}
	}
	for _, want := range []string{
		"name: bobo\n",
		`    format: ["plain", "md", "html", "org"]`,
		`    engine: ["` + strings.Join(engines.Names(), `", "`) + `"]`,
		`    secrets-provider: ["1password", "keepassxc", "keepassxc-cli", "bitwarden", "pass", "gopass", "auto"]`,
		`    config: ["$files"]`,
		`  positionalany: ["$files"]`,
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("spec lacks %q:\n%s", want, spec)
		}
	}
	for name := range flagCompletions {
		if !strings.Contains(spec, "\n  -"+name+"=: ") {
			t.Errorf("flagCompletions names %q, which is not a value flag", name)
		}
	}
}

func TestCompletionUnknownShell(t *testing.T) {
	_, _, err := runCapture(t, "-completion", "fish")
	var cli cliError
	if !errors.As(err, &cli) || cli.code != 2 || !strings.Contains(err.Error(), "carapace") {
		t.Errorf("err = %v", err)
	}
}
