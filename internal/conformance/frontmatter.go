package conformance

import (
	"errors"
	"slices"
	"strings"
)

// meta is the part of a test262 file's front matter that the runner uses.
type meta struct {
	includes []string
	flags    []string
	features []string
	negative bool
	phase    string
	errType  string
}

func (m meta) flag(name string) bool { return slices.Contains(m.flags, name) }

// parseMeta reads the YAML between /*--- and ---*/. It understands only the
// forms test262 uses for the keys above, which avoids a YAML dependency.
func parseMeta(source string) (meta, error) {
	var m meta
	_, rest, ok := strings.Cut(source, "/*---")
	if !ok {
		return m, errors.New("no front matter")
	}
	yaml, _, ok := strings.Cut(rest, "---*/")
	if !ok {
		return m, errors.New("unterminated front matter")
	}
	yaml = strings.ReplaceAll(strings.ReplaceAll(yaml, "\r\n", "\n"), "\r", "\n")

	lists := map[string]*[]string{"includes": &m.includes, "flags": &m.flags, "features": &m.features}
	lines := strings.Split(yaml, "\n")
	key := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		name, value, hasColon := strings.Cut(trimmed, ":")
		value = strings.TrimSpace(value)
		if !indented && hasColon {
			key = name
			if key == "negative" {
				m.negative = true
			}
			list := lists[key]
			if list == nil || value == "" {
				continue
			}
			for !strings.Contains(value, "]") && i+1 < len(lines) {
				i++
				value += " " + strings.TrimSpace(lines[i])
			}
			for _, v := range strings.Split(strings.Trim(value, "[] \t"), ",") {
				if v = strings.TrimSpace(v); v != "" {
					*list = append(*list, v)
				}
			}
			continue
		}
		if list := lists[key]; list != nil {
			if item, ok := strings.CutPrefix(trimmed, "- "); ok {
				*list = append(*list, strings.TrimSpace(item))
			}
		}
		if key == "negative" {
			switch name {
			case "phase":
				m.phase = value
			case "type":
				m.errType = value
			}
		}
	}
	if m.negative && (m.phase == "" || m.errType == "") {
		return m, errors.New("negative test without phase and type")
	}
	return m, nil
}
