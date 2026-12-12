package config

import (
	"fmt"
	"maps"
	"slices"
)

// Keys holds an optional leader and key overrides indexed by mode.
type Keys struct {
	Leader *string
	Modes  map[string]map[string]string
}

func (k *Keys) UnmarshalTOML(value any) error {
	table, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("keys must be a table")
	}
	k.Modes = make(map[string]map[string]string)
	for _, mode := range slices.Sorted(maps.Keys(table)) {
		if mode == "leader" {
			leader, ok := table[mode].(string)
			if !ok {
				return fmt.Errorf("keys.leader must be a string")
			}
			k.Leader = &leader
			continue
		}
		bindings, ok := table[mode].(map[string]any)
		if !ok {
			return fmt.Errorf("keys.%s must be a mode table", mode)
		}
		k.Modes[mode] = make(map[string]string)
		for _, key := range slices.Sorted(maps.Keys(bindings)) {
			command, ok := bindings[key].(string)
			if !ok {
				return fmt.Errorf("keys.%s.%q must be a command ID or \"none\"", mode, key)
			}
			k.Modes[mode][key] = command
		}
	}
	return nil
}
