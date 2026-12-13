package cli

import (
	"encoding/json"
	"regexp"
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
	check(modes, "normal", "g c", "")
	check(modes, "normal", "c", "view.center")
	check(modes, "normal", ", o c", "org.protocol")
	check(modes, "normal", ", ,", "palette.open")
}

// The effective key map lists every migrated command under its full
// leader sequence, and none under its retired key.
func TestKeysListGroupedLeaderDefaults(t *testing.T) {
	resetUI(t)
	out, stderr, err := runCapture(t, "-config", "none", "-keys", "-json")
	if err != nil || stderr != "" {
		t.Fatalf("-keys -json: %v, stderr %q", err, stderr)
	}
	var result struct{ Modes map[string][]keyEntry }
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	text, _, err := runCapture(t, "-config", "none", "-keys")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, keys, command string }{
		{"normal", ", o c", "org.protocol"}, {"normal", ", o e", "org.export"},
		{"normal", ", o o", "org.export-open"}, {"visual", ", o i", "org.inbox"},
		{"visual", ", o c", "org.protocol"}, {"normal", ", e o", "page.obsidian"},
		{"normal", ", e n", "page.notion"}, {"visual", ", e n", "selection.notion"},
		{"normal", ", g d", "git.changes"}, {"normal", ", g l", "git.history"},
		{"normal", ", a b", "auth.visible-browser"}, {"normal", ", a p", "auth.password-manager"},
		{"normal", ", p a", "archive.open"}, {"normal", ", p s", "page.save-source"},
		{"normal", ", p u", "view.source"}, {"normal", ", p t", "view.live"},
		{"diff", ", o e", "org.export"}, {"pr", ", g d", "git.changes"}, {"feeds", ", p a", "archive.open"},
		{"normal", "g d", "source.definition"}, {"normal", "g h", "nav.home"},
	} {
		found := slices.ContainsFunc(result.Modes[tc.mode], func(e keyEntry) bool {
			return strings.Join(e.Keys, " ") == tc.keys && e.Command == tc.command
		})
		if !found {
			t.Errorf("[%s] %s = %s missing from -keys -json", tc.mode, tc.keys, tc.command)
		}
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(tc.keys) + ` {2,}` + regexp.QuoteMeta(tc.command) + ` `).MatchString(text) {
			t.Errorf("-keys text lacks %q running %s", tc.keys, tc.command)
		}
	}
	for _, old := range []string{"E", "C", "D", "B", "P", "A", "S", "U", "T", "g c", "g O", "g N", "g l"} {
		for mode, entries := range result.Modes {
			for _, e := range entries {
				if strings.Join(e.Keys, " ") == old {
					t.Errorf("[%s] retired key %q still bound to %s", mode, old, e.Command)
				}
			}
		}
	}
	for _, old := range []string{"c", "a", "g N"} {
		for _, e := range result.Modes["visual"] {
			if strings.Join(e.Keys, " ") == old {
				t.Errorf("[visual] retired key %q still bound to %s", old, e.Command)
			}
		}
	}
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
