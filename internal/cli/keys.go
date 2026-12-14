package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"git.turetzky.org/bobo/bobo/internal/keymap"
)

type keyEntry struct {
	Keys    []string `json:"keys"`
	Command string   `json:"command"`
	Title   string   `json:"title"`
}

func printKeys(w io.Writer, km *keymap.Map, jsonOut bool) error {
	titles := make(map[string]string)
	for _, command := range km.Commands() {
		titles[command.ID] = command.Desc
	}
	modes := km.Modes()
	entries := make(map[string][]keyEntry, len(modes))
	for _, mode := range modes {
		bindings := km.Bindings(mode)
		entries[mode] = make([]keyEntry, 0, len(bindings))
		for _, binding := range bindings {
			entries[mode] = append(entries[mode], keyEntry{
				Keys: binding.Keys, Command: binding.Command, Title: titles[binding.Command],
			})
		}
	}
	if jsonOut {
		return json.NewEncoder(w).Encode(struct {
			Leader string                `json:"leader"`
			Modes  map[string][]keyEntry `json:"modes"`
		}{km.Leader(), entries})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Leader %s\n", strconv.Quote(km.Leader()))
	table := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	for _, mode := range modes {
		fmt.Fprintf(table, "\n[%s]\n", mode)
		for _, entry := range entries[mode] {
			keys := strings.Join(entry.Keys, " ")
			if keys == " " {
				keys = strconv.Quote(keys)
			}
			fmt.Fprintf(table, "%s\t%s\t%s\n", keys, entry.Command, entry.Title)
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := io.WriteString(w, b.String())
	return err
}
