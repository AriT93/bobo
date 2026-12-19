package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/safefile"
)

const DefaultObsidianInbox = "Inbox.md"

type dailyNoteSettings struct {
	Folder   string `json:"folder"`
	Format   string `json:"format"`
	Template string `json:"template"`
}

// ObsidianQuote renders a selection and source as a Markdown entry.
func ObsidianQuote(text, source, title string, now time.Time) string {
	title = oneLine(title)
	if title == "" {
		title = source
	}
	title = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "`", "\\`", "*", `\*`, "_", `\_`, "<", `\<`, ">", `\>`, "&", `\&`).Replace(title)
	source = strings.NewReplacer("(", "%28", ")", "%29", " ", "%20", "<", "%3C", ">", "%3E", `\`, "%5C").Replace(source)
	return "> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n\n— [" + title + "](" + source + ") · " + now.Format("2006-01-02 15:04") + "\n"
}

// AppendObsidianInbox appends entry and returns the note path relative to the vault.
func AppendObsidianInbox(vault, inbox, entry string) (string, error) {
	if inbox == "" {
		inbox = DefaultObsidianInbox
	}
	return appendObsidian(vault, inbox, "", entry)
}

// AppendObsidianDaily resolves today's note and appends entry to it.
func AppendObsidianDaily(vault, entry string, now time.Time) (string, error) {
	var settings dailyNoteSettings
	config := filepath.Join(".obsidian", "daily-notes.json")
	if data, err := os.ReadFile(filepath.Join(vault, config)); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return "", fmt.Errorf("%s: %w", filepath.ToSlash(config), err)
		}
	}
	if settings.Format == "" {
		settings.Format = "YYYY-MM-DD"
	}
	note, err := momentDate(settings.Format, now)
	if err != nil {
		return "", fmt.Errorf("%s: %w", filepath.ToSlash(config), err)
	}
	if note == "" {
		return "", fmt.Errorf("%s produces an empty daily note name", filepath.ToSlash(config))
	}
	note, err = vaultNotePath(note + ".md")
	if err != nil {
		return "", err
	}
	folder := filepath.Clean(filepath.FromSlash(settings.Folder))
	if !filepath.IsLocal(folder) {
		return "", fmt.Errorf("daily note folder %q must stay inside the Obsidian vault", settings.Folder)
	}
	return appendObsidian(vault, filepath.Join(folder, note), settings.Template, entry)
}

func vaultNotePath(name string) (string, error) {
	note := filepath.Clean(filepath.FromSlash(name))
	if note == "." || !filepath.IsLocal(note) {
		return "", fmt.Errorf("note path %q must stay inside the Obsidian vault", name)
	}
	return note, nil
}

func appendObsidian(vault, name, template, entry string) (string, error) {
	note, err := vaultNotePath(name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(vault, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(vault)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path := filepath.Join(vault, note)
	rel := filepath.ToSlash(note)

	prefix, err := obsidianAppendPrefix(root, note)
	if errors.Is(err, os.ErrNotExist) {
		if err := root.MkdirAll(filepath.Dir(note), 0700); err != nil {
			return "", err
		}
		var initial string
		if template != "" {
			template, err := vaultNotePath(template + ".md")
			if err != nil {
				return "", err
			}
			data, err := root.ReadFile(template)
			if err != nil {
				return "", fmt.Errorf("read daily note template: %w", err)
			}
			initial = string(data)
		}
		err = createAppendFile(path, initial+obsidianEntryPrefix(initial)+entry)
		if err == nil {
			return rel, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		// Another writer created the note. Append without repeating the template.
		prefix, err = obsidianAppendPrefix(root, note)
	}
	if err != nil {
		return "", err
	}
	return rel, safefile.Append(path, []byte(prefix+entry))
}

// obsidianAppendPrefix reads only the end of an existing note to preserve its
// contents and separate the next entry by a blank line.
func obsidianAppendPrefix(root *os.Root, note string) (string, error) {
	info, err := root.Stat(note)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("note %q is not a regular file", note)
	}
	f, err := root.Open(note)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var tail [3]byte
	n := min(info.Size(), int64(len(tail)))
	if _, err := f.ReadAt(tail[:n], info.Size()-n); err != nil {
		return "", err
	}
	return obsidianEntryPrefix(string(tail[:n])), nil
}

func obsidianEntryPrefix(tail string) string {
	switch {
	case strings.HasSuffix(tail, "\n\n"), strings.HasSuffix(tail, "\n\r\n"):
		return ""
	case tail == "":
		return ""
	case strings.HasSuffix(tail, "\n"):
		return "\n"
	default:
		return "\n\n"
	}
}
