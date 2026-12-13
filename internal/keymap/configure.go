package keymap

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

const DefaultLeader = ","

// Configure merges user bindings into the registry. Modes with a parent take
// their parent's bindings first, then their own defaults and overrides.
func Configure(commands []Command, modes []string, defaults []Binding, parents map[string]string, leader *string, overrides map[string]map[string]string) (*Map, error) {
	leaderKey := DefaultLeader
	if leader != nil {
		leaderKey = *leader
		if !validKey(leaderKey) {
			return nil, fmt.Errorf("leader: expected a single key, got %q", leaderKey)
		}
		if leaderKey == "ctrl+c" || leaderKey == "esc" {
			return nil, fmt.Errorf("leader: %q is reserved for cancel", leaderKey)
		}
	}

	known := make(map[string]bool)
	for _, c := range commands {
		known[c.ID] = true
	}
	parsed := make(map[string]map[string]Binding)
	for _, mode := range slices.Sorted(maps.Keys(overrides)) {
		if !slices.Contains(modes, mode) {
			return nil, fmt.Errorf("unknown mode %q", mode)
		}
		parsed[mode] = make(map[string]Binding)
		for _, seq := range slices.Sorted(maps.Keys(overrides[mode])) {
			id := overrides[mode][seq]
			if id != "none" && !known[id] {
				return nil, fmt.Errorf("%s.%q: unknown command %q", mode, seq, id)
			}
			keys, err := parseSequence(seq)
			if err != nil {
				return nil, fmt.Errorf("%s.%q: %w", mode, seq, err)
			}
			keys = expandLeader(keys, leaderKey)
			label := strings.Join(keys, " ")
			if _, exists := parsed[mode][label]; exists {
				return nil, fmt.Errorf("%s.%q: duplicate binding for %q", mode, seq, label)
			}
			parsed[mode][label] = Binding{Mode: mode, Keys: keys, Command: id}
		}
	}

	type mergedBinding struct {
		binding Binding
		// This is empty for a binding introduced or changed by the user.
		defaultKeys []string
	}
	touched := make(map[string]map[string]bool)
	var bindings []Binding
	for _, mode := range modes {
		local := make(map[string]mergedBinding)
		touched[mode] = make(map[string]bool)
		merge := func(layer string) error {
			for _, b := range defaults {
				if b.Mode != layer {
					continue
				}
				defaultKeys := expandLeader(b.Keys, DefaultLeader)
				b.Mode = mode
				b.Keys = expandLeader(b.Keys, leaderKey)
				label := strings.Join(b.Keys, " ")
				if previous, ok := local[label]; ok && len(previous.defaultKeys) > 0 &&
					!slices.Equal(previous.defaultKeys, defaultKeys) {
					return fmt.Errorf("%s: leader %q creates a duplicate default binding for %q", mode, leaderKey, label)
				}
				local[label] = mergedBinding{b, defaultKeys}
				delete(touched[mode], label)
			}
			for label, b := range parsed[layer] {
				b.Mode = mode
				touched[mode][label] = true
				if label == "space" {
					delete(local, " ")
					touched[mode][" "] = true
				}
				switch previous := local[label]; {
				case b.Command == "none":
					delete(local, label)
				case previous.binding.Command != b.Command:
					local[label] = mergedBinding{binding: b}
				}
			}
			return nil
		}
		if parent := parents[mode]; parent != "" {
			if err := merge(parent); err != nil {
				return nil, err
			}
		}
		if err := merge(mode); err != nil {
			return nil, err
		}
		for _, label := range slices.Sorted(maps.Keys(local)) {
			entry := local[label]
			b := entry.binding
			if len(b.Keys) == 1 && b.Keys[0] == leaderKey {
				return nil, fmt.Errorf("leader %q conflicts with single-key binding %s.%q (%s)", leaderKey, mode, label, b.Command)
			}
			for i := 1; i < len(b.Keys); i++ {
				prefix := strings.Join(b.Keys[:i], " ")
				short, exists := local[prefix]
				if !exists {
					continue
				}
				// Keep the deliberate prefix overlaps in the built-in registry.
				if len(short.defaultKeys) == i && len(entry.defaultKeys) > i &&
					slices.Equal(short.defaultKeys, entry.defaultKeys[:i]) {
					continue
				}
				return nil, fmt.Errorf("%s: binding %q is a prefix of %q", mode, prefix, label)
			}
			bindings = append(bindings, b)
		}
	}

	m, err := New(commands, modes, bindings, leaderKey)
	if err != nil {
		return nil, err
	}
	m.overrides = touched
	return m, nil
}

func expandLeader(keys []string, leader string) []string {
	keys = slices.Clone(keys)
	for i, key := range keys {
		if key == "<leader>" {
			keys[i] = leader
		}
	}
	return keys
}

func parseSequence(seq string) ([]string, error) {
	var keys []string
	for _, word := range strings.Split(seq, " ") {
		if validKey(word) {
			keys = append(keys, word)
			continue
		}
		if word == "" || strings.ContainsRune(word, '+') {
			return nil, fmt.Errorf("invalid key syntax")
		}
		for word != "" {
			if rest, ok := strings.CutPrefix(word, "<leader>"); ok {
				keys = append(keys, "<leader>")
				word = rest
				continue
			}
			r, size := utf8.DecodeRuneInString(word)
			if !unicode.IsGraphic(r) || unicode.IsSpace(r) || r == '<' || r == '>' {
				return nil, fmt.Errorf("invalid key syntax")
			}
			keys = append(keys, word[:size])
			word = word[size:]
		}
	}
	return keys, nil
}

var namedKeys = func() map[string]rune {
	keys := make(map[string]rune)
	for _, r := range []rune{tea.KeyEnter, tea.KeyTab, tea.KeyBackspace, tea.KeyEscape, tea.KeySpace} {
		keys[(tea.KeyPressMsg{Code: r}).String()] = r
	}
	for r := tea.KeyUp; r <= tea.KeyIsoLevel5Shift; r++ {
		name := (tea.KeyPressMsg{Code: r}).String()
		if name != string(unicode.ReplacementChar) {
			keys[name] = r
		}
	}
	return keys
}()

func validKey(s string) bool {
	rest := s
	var mods tea.KeyMod
	for _, mod := range []struct {
		prefix string
		value  tea.KeyMod
	}{
		{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift},
		{"meta+", tea.ModMeta}, {"hyper+", tea.ModHyper}, {"super+", tea.ModSuper},
	} {
		if key, ok := strings.CutPrefix(rest, mod.prefix); ok {
			mods |= mod.value
			rest = key
		}
	}
	code, named := namedKeys[rest]
	if !named {
		var size int
		code, size = utf8.DecodeRuneInString(rest)
		if size == 0 || size != len(rest) || !unicode.IsGraphic(code) || unicode.IsSpace(code) {
			return false
		}
	}
	return (tea.KeyPressMsg{Code: code, Mod: mods}).String() == s
}
