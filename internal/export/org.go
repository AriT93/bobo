// Package export writes captured pages as Org or Markdown documents.
package export

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

const defaultFiletags = ":web:"

// Options sets the vault header of an Org export. The zero value gives a
// random ID, the default tags and no SETUPFILE line.
type Options struct {
	Filetags  string        // raw tags, e.g. "web,research"; empty means ":web:"
	Setupfile string        // #+SETUPFILE path; empty omits the line
	Archived  string        // replay URL; empty omits #+archived
	NewID     func() string // ID source; nil means a random UUID v4
}

// OptionsFromEnv reads BOBO_ORG_FILETAGS and BOBO_ORG_SETUPFILE. Callers
// pass os.Getenv, so the TUI and -dump paths read them the same way.
func OptionsFromEnv(getenv func(string) string) Options {
	return Options{
		Filetags:  getenv("BOBO_ORG_FILETAGS"),
		Setupfile: getenv("BOBO_ORG_SETUPFILE"),
	}
}

// Org renders the vault-ready document: a :PROPERTIES: drawer, then the
// metadata keywords, then the body. ROAM_REFS is set only for http(s) sources.
func Org(res *reader.Result, source string, now time.Time, opts Options) string {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	newID := opts.NewID
	if newID == nil {
		newID = newUUID
	}
	src := line(source)

	var b strings.Builder
	b.WriteString(":PROPERTIES:\n")
	fmt.Fprintf(&b, ":ID: %s\n", newID())
	if webSource(source) {
		fmt.Fprintf(&b, ":ROAM_REFS: %s\n", src)
	}
	b.WriteString(":END:\n")
	fmt.Fprintf(&b, "#+title: %s\n", line(res.Title))
	fmt.Fprintf(&b, "#+source: %s\n", src)
	if opts.Archived != "" {
		fmt.Fprintf(&b, "#+archived: %s\n", line(opts.Archived))
	}
	fmt.Fprintf(&b, "#+date: %s\n", now.Format("[2006-01-02 Mon]"))
	meta := res.Metadata()
	if meta.PublishedTime != "" {
		fmt.Fprintf(&b, "#+date_published: %s\n", meta.PublishedTime)
	}
	if meta.SiteName != "" {
		fmt.Fprintf(&b, "#+site: %s\n", line(meta.SiteName))
	}
	fmt.Fprintf(&b, "#+filetags: %s\n", filetags(opts.Filetags))
	if sf := setupfile(opts.Setupfile); sf != "" {
		fmt.Fprintf(&b, "#+SETUPFILE: %s\n", sf)
	}
	fmt.Fprintf(&b, "\n%s\n", strings.Join(res.Plain, "\n"))
	return b.String()
}

// filetags turns "web,research", ":web:research:" or "web research" into
// ":web:research:". Input with no tag names falls back to the default.
func filetags(raw string) string {
	tags := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ':' || unicode.IsSpace(r)
	})
	if len(tags) == 0 {
		return defaultFiletags
	}
	return ":" + strings.Join(tags, ":") + ":"
}

// setupfile keeps the path as typed, but it must stay on one line.
func setupfile(raw string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(raw))
}

// webSource reports whether the source is an http or https URL.
func webSource(source string) bool {
	u, err := url.Parse(source)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// newUUID returns a random RFC 4122 version 4 UUID in lowercase.
func newUUID() string {
	var b [16]byte
	rand.Read(b[:]) // crypto/rand does not return errors since Go 1.24
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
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
