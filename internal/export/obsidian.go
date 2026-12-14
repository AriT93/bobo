package export

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

// ObsidianOptions configures Web Clipper compatible page notes.
type ObsidianOptions struct{ Tags []string }

// Obsidian renders a Web Clipper shaped Markdown note.
func Obsidian(res *reader.Result, source string, now time.Time, opts ObsidianOptions) string {
	var b strings.Builder
	b.WriteString("---\n")
	field := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, yamlString(oneLine(v)))
		}
	}
	field("title", res.Title)
	field("source", source)
	meta := res.Metadata()
	if meta.PublishedTime != "" {
		if t, err := time.Parse(time.RFC3339Nano, meta.PublishedTime); err == nil {
			fmt.Fprintf(&b, "published: %s\n", t.Format("2006-01-02"))
		}
	}
	fmt.Fprintf(&b, "created: %s\n", now.Format("2006-01-02"))
	field("description", meta.Excerpt)
	tags := opts.Tags
	if len(tags) == 0 {
		tags = []string{"clippings"}
	}
	b.WriteString("tags:\n")
	for _, tag := range tags {
		if tag = oneLine(tag); tag != "" {
			fmt.Fprintf(&b, "  - %s\n", yamlString(tag))
		}
	}
	b.WriteString("---\n\n")
	body := strings.TrimSpace(strings.Join(res.MarkdownLines(), "\n"))
	if body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}
	return b.String()
}

func oneLine(s string) string    { return strings.Join(strings.Fields(s), " ") }
func yamlString(s string) string { return strconv.Quote(s) }

// ObsidianName turns a title into a safe Markdown basename.
func ObsidianName(title, source string) string {
	title = oneLine(title)
	var b strings.Builder
	for _, r := range title {
		if !unicode.IsControl(r) && !strings.ContainsRune(`\\/:*?"<>|#^[]`, r) {
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if len(s) > 100 {
		s = s[:100]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	s = strings.Trim(s, ". ")
	if s == "" {
		s = "Clipping"
	}
	return s + ".md"
}

// SaveObsidian atomically creates a note and adds a numbered suffix on collision.
func SaveObsidian(dir, name, content string) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	name = filepath.Base(name)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	f, err := os.CreateTemp(dir, ".bobo-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.WriteString(content); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Chmod(0644); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s %d%s", stem, n, ext)
		}
		dst := filepath.Join(dir, candidate)
		if err := os.Link(tmp, dst); err == nil {
			return dst, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
}
