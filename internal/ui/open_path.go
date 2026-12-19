package ui

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func pathQuery(s string) bool {
	return s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "/") ||
		strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
}

func localFileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func (m *Model) updatePath(value string) {
	if value == "~" {
		value = "~/"
	}
	last := strings.LastIndexByte(value, '/') + 1
	prefix, segment := value[:last], value[last:]
	c := &m.compl
	if c.pathPrefix != prefix {
		c.pathPrefix = prefix
		dir := expandHome(prefix)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(m.cfg.WorkingDir, dir)
		}
		entries, _ := os.ReadDir(dir)
		c.pathEntries = nil
		for _, e := range entries {
			full := filepath.Join(dir, e.Name())
			isDir := e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(full)
				if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
					continue
				}
				isDir = info.IsDir()
			} else if !isDir && !e.Type().IsRegular() {
				continue
			}
			c.pathEntries = append(c.pathEntries, openCandidate{name: e.Name(), URL: localFileURL(full), dir: isDir})
		}
	}
	c.rank(context.Background(), c.pathEntries, segment)
}

func commonPrefix(a, b string) string {
	remaining := b
	for i, r := range a {
		if next, ok := strings.CutPrefix(remaining, string(r)); ok {
			remaining = next
		} else {
			return a[:i]
		}
	}
	return a
}

func (m *Model) completePath() {
	c := &m.compl
	if len(c.matches) == 0 {
		return
	}
	if row, selected := c.chosenRow(); selected && !c.pathCycling {
		m.fillPath(row)
		return
	}
	if len(c.matches) == 1 {
		m.fillPath(c.matches[0])
		return
	}
	segment := strings.TrimPrefix(m.input.Value(), c.pathPrefix)
	if m.input.Value() == "~" {
		segment = ""
	}
	if len(c.pathCommon) > len(segment) && strings.HasPrefix(strings.ToLower(c.pathCommon), strings.ToLower(segment)) {
		m.setPath(c.pathPrefix + c.pathCommon)
		return
	}
	c.pathCycling = true
	c.move(1, m.openLimit())
}

func (m *Model) fillPath(row openCandidate) {
	value := m.compl.pathPrefix + row.name
	if row.dir {
		value += "/"
	}
	m.setPath(value)
}

func (m *Model) setPath(value string) {
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.updateOpen()
}
