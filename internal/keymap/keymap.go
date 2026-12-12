// Package keymap provides mode-specific key sequence bindings and a trie matcher.
package keymap

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type Command struct{ ID, Desc, Group string }
type Binding struct {
	Mode     string
	Keys     []string
	Command  string
	Argument int // optional value passed to the command
}
type ResultKind uint8

const (
	NoMatch ResultKind = iota
	Pending
	Run
)

type Result struct {
	Kind     ResultKind
	Command  string
	Argument int
	Prefix   []string
	More     bool // true when the matched sequence also prefixes longer bindings
}
type node struct {
	children map[string]*node
	command  string
	argument int
}
type Map struct {
	modes     map[string]*node
	commands  map[string]Command
	leader    string
	overrides map[string]map[string]bool
}

func New(commands []Command, modes []string, bindings []Binding, leader string) (*Map, error) {
	if leader == "" {
		leader = DefaultLeader
	}
	m := &Map{modes: map[string]*node{}, commands: map[string]Command{}, leader: leader}
	for _, mode := range modes {
		if mode == "" {
			return nil, fmt.Errorf("empty mode")
		}
		if _, exists := m.modes[mode]; exists {
			return nil, fmt.Errorf("duplicate mode %q", mode)
		}
		m.modes[mode] = &node{children: map[string]*node{}}
	}
	for _, c := range commands {
		if c.ID == "" || !strings.Contains(c.ID, ".") {
			return nil, fmt.Errorf("invalid command ID %q", c.ID)
		}
		if _, ok := m.commands[c.ID]; ok {
			return nil, fmt.Errorf("duplicate command %q", c.ID)
		}
		m.commands[c.ID] = c
	}
	for _, b := range bindings {
		root, ok := m.modes[b.Mode]
		if !ok {
			return nil, fmt.Errorf("unknown mode %q", b.Mode)
		}
		if _, ok := m.commands[b.Command]; !ok {
			return nil, fmt.Errorf("unknown command %q", b.Command)
		}
		if len(b.Keys) == 0 {
			return nil, fmt.Errorf("empty binding")
		}
		keys := append([]string(nil), b.Keys...)
		for i, k := range keys {
			if k == "<leader>" {
				keys[i] = leader
			}
			if keys[i] == "" {
				return nil, fmt.Errorf("empty key in binding")
			}
		}
		n := root
		for _, k := range keys {
			if n.children[k] == nil {
				n.children[k] = &node{children: map[string]*node{}}
			}
			n = n.children[k]
		}
		if n.command != "" {
			return nil, fmt.Errorf("duplicate binding %q", strings.Join(keys, " "))
		}
		n.command, n.argument = b.Command, b.Argument
	}
	return m, nil
}

// Leader returns the keystroke substituted for <leader>.
func (m *Map) Leader() string { return m.leader }

// Overridden reports whether the user explicitly bound or unbound this sequence.
func (m *Map) Overridden(mode string, keys ...string) bool {
	return m.overrides[mode][strings.Join(keys, " ")]
}

func (m *Map) Feed(mode string, pending []string, key string) Result {
	n := m.modes[mode]
	if n == nil {
		return Result{}
	}
	for _, k := range pending {
		n = n.children[k]
		if n == nil {
			return Result{}
		}
	}
	n = n.children[key]
	if n == nil {
		return Result{}
	}
	seq := append(append([]string(nil), pending...), key)
	if n.command != "" {
		return Result{Kind: Run, Command: n.command, Argument: n.argument, Prefix: seq, More: len(n.children) > 0}
	}
	return Result{Kind: Pending, Prefix: seq}
}
func (m *Map) Hints(mode string, pending []string) []Hint {
	n := m.modes[mode]
	for _, k := range pending {
		if n == nil {
			return nil
		}
		n = n.children[k]
	}
	if n == nil {
		return nil
	}
	out := make([]Hint, 0, len(n.children))
	for key, child := range n.children {
		if !m.Overridden(mode, append(slices.Clone(pending), key)...) && m.suppressShiftAlias(mode, key) {
			continue
		}
		ids := make(map[string]bool)
		collectCommandIDs(child, ids)
		commands := make([]string, 0, len(ids))
		for id := range ids {
			commands = append(commands, id)
		}
		sort.Strings(commands)
		desc := ""
		if len(commands) > 0 {
			desc = m.commands[commands[0]].Desc
		}
		out = append(out, Hint{Key: key, Desc: desc, Commands: commands})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// DisplayBindings omits shift+letter spellings when the uppercase key is
// also bound in the same mode. The underlying Bindings remain unchanged.
func (m *Map) DisplayBindings(mode string) []Binding {
	bindings := m.Bindings(mode)
	var out []Binding
	for _, b := range bindings {
		hide := false
		for _, key := range b.Keys {
			if !m.Overridden(mode, b.Keys...) && m.suppressShiftAlias(mode, key) {
				hide = true
				break
			}
		}
		if !hide {
			out = append(out, b)
		}
	}
	return out
}

func (m *Map) suppressShiftAlias(mode, key string) bool {
	if !strings.HasPrefix(key, "shift+") {
		return false
	}
	letter := strings.TrimPrefix(key, "shift+")
	if len(letter) != 1 || letter[0] < 'a' || letter[0] > 'z' {
		return false
	}
	upper := strings.ToUpper(letter)
	result := m.Feed(mode, nil, upper)
	if result.Kind != Run {
		return false
	}
	if m.Overridden(mode, upper) {
		alias := m.Feed(mode, nil, key)
		return alias.Command == result.Command && alias.Argument == result.Argument
	}
	return true
}

type Hint struct {
	Key, Desc string
	Commands  []string
}

func collectCommandIDs(n *node, found map[string]bool) {
	if n.command != "" {
		found[n.command] = true
	}
	for _, child := range n.children {
		collectCommandIDs(child, found)
	}
}

func (m *Map) Commands() []Command {
	out := make([]Command, 0, len(m.commands))
	for _, c := range m.commands {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Modes returns the registered mode names in stable order.
func (m *Map) Modes() []string {
	out := make([]string, 0, len(m.modes))
	for mode := range m.modes {
		out = append(out, mode)
	}
	sort.Strings(out)
	return out
}

// Bindings returns every fully expanded binding for mode in key-sequence order.
func (m *Map) Bindings(mode string) []Binding {
	root := m.modes[mode]
	if root == nil {
		return nil
	}
	var out []Binding
	var walk func(*node, []string)
	walk = func(n *node, prefix []string) {
		if n.command != "" {
			out = append(out, Binding{Mode: mode, Keys: append([]string(nil), prefix...), Command: n.command, Argument: n.argument})
		}
		keys := make([]string, 0, len(n.children))
		for key := range n.children {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walk(n.children[key], append(append([]string(nil), prefix...), key))
		}
	}
	walk(root, nil)
	sort.Slice(out, func(i, j int) bool { return strings.Join(out[i].Keys, " ") < strings.Join(out[j].Keys, " ") })
	return out
}

// AllBindings returns all bindings in stable mode and key-sequence order.
func (m *Map) AllBindings() []Binding {
	var out []Binding
	for _, mode := range m.Modes() {
		out = append(out, m.Bindings(mode)...)
	}
	return out
}
