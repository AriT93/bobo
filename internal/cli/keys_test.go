package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, `
[keys]
leader = ";"

[keys.normal]
"z" = "none"
"gc" = "none"
"<leader>oc" = "org.protocol"
"ctrl+n" = "tab.next"

[keys.visual]
"c" = "visual.copy"
`)
	out, stderr, err := runCapture(t, "-config", path, "-keys")
	if err != nil || stderr != "" {
		t.Fatalf("-keys: %v, stderr %q", err, stderr)
	}
	for _, want := range []string{`Leader ";"`, "[normal]", "[visual]", "; o c", "org.protocol", "send to org-protocol", "ctrl+n", "tab.next", "next tab"} {
		if !strings.Contains(out, want) {
			t.Errorf("-keys missing %q", want)
		}
	}

	read := func(args ...string) (string, map[string][]keyEntry) {
		t.Helper()
		out, stderr, err := runCapture(t, append(args, "-keys", "-json")...)
		if err != nil || stderr != "" {
			t.Fatalf("-keys -json: %v, stderr %q", err, stderr)
		}
		var result struct {
			Leader string
			Modes  map[string][]keyEntry
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		return result.Leader, result.Modes
	}
	check := func(modes map[string][]keyEntry, mode, keys, want string) {
		t.Helper()
		i := slices.IndexFunc(modes[mode], func(e keyEntry) bool { return strings.Join(e.Keys, " ") == keys })
		var got string
		if i >= 0 {
			got = modes[mode][i].Command
		}
		if got != want {
			t.Errorf("[%s] %s = %q, want %q", mode, keys, got, want)
		}
	}
	leader, modes := read("-config", path)
	if leader != ";" {
		t.Errorf("leader = %q", leader)
	}
	check(modes, "normal", "z", "")
	check(modes, "normal", "g c", "")
	check(modes, "normal", "; o c", "org.protocol")
	check(modes, "normal", "ctrl+n", "tab.next")
	check(modes, "diff", "ctrl+n", "tab.next")
	check(modes, "visual", "c", "visual.copy")
	check(modes, "normal", "; ;", "palette.open")
	check(modes, "normal", ", ,", "")
	leader, modes = read("-config", "none")
	if leader != "," {
		t.Errorf("default leader = %q", leader)
	}
	check(modes, "normal", "z", "tab.next")
	check(modes, "normal", "g c", "org.protocol")
	check(modes, "normal", ", ,", "palette.open")
}

func TestKeysConfigValidation(t *testing.T) {
	resetUI(t)
	for _, tc := range []struct{ name, body, want string }{
		{"mode", "[keys.typo]\n", `unknown mode "typo"`},
		{"command", "[keys.visual]\nx = 'org.capture-selection'\n", `unknown command "org.capture-selection"`},
		{"alias prefix", "[keys.normal]\nvo = 'nav.open'\n", `"v" is a prefix of "v o"`},
		{"prefix", "[keys.normal]\ngx = 'nav.open'\n", `"g" is a prefix of "g x"`},
		{"user prefix", "[keys.normal]\nx = 'nav.open'\nxx = 'nav.top'\n", `"x" is a prefix of "x x"`},
		{"duplicate", "[keys.normal]\ngc = 'none'\n'g c' = 'none'\n", "duplicate binding"},
		{"syntax", "[keys.normal]\n'ctl+x' = 'none'\n", "invalid key syntax"},
		{"leader", "[keys]\nleader = 'j'\n", "conflicts with single-key binding"},
		{"leader type", "[keys]\nleader = 1\n", "keys.leader must be a string"},
		{"binding type", "[keys.visual]\nc = 1\n", "must be a command ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.body)
			_, _, err := runCapture(t, "-config", path, "-print-config")
			if exitCode(err) != 2 || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("config error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestKeysFlagUsage(t *testing.T) {
	for _, args := range [][]string{{"-keys", "home:"}, {"-keys", "-dump"}, {"-version", "-keys"}} {
		_, _, err := runCapture(t, args...)
		if exitCode(err) != 2 {
			t.Errorf("%v: got %v, want usage error", args, err)
		}
	}
}
