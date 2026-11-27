// Package export writes captured pages as Org documents.
package export

import (
	"fmt"
	"os"
	"strings"
	"time"

	"git.turetzky.org/ari/bobo/internal/reader"
)

// Org includes the final source URL and export date. Metadata is kept on one line.
func Org(res *reader.Result, source string, now time.Time) string {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	return fmt.Sprintf("#+title: %s\n#+source: %s\n#+date: %s\n\n%s\n", line(res.Title), line(source), now.Format("[2006-01-02 Mon]"), strings.Join(res.Plain, "\n"))
}

// SaveOrg creates a private, uniquely named file; previous exports are never overwritten.
// An empty directory selects the current directory.
func SaveOrg(dir, content string) (string, error) {
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "bobo-*.org")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
