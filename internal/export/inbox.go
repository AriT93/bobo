package export

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/safefile"
)

// InboxHeader starts a new inbox file.
const InboxHeader = "#+title: bobo inbox\n"

// orgEscapeRe matches the lines Org protects with a comma inside a block:
// optional indentation, any commas already added, then "*" or "#+".
var orgEscapeRe = regexp.MustCompile(`(?m)^([ \t]*)(,*(?:\*|#\+))`)

// EscapeOrgBlock comma-escapes lines that Org would otherwise read as a
// heading or a block keyword, as org-escape-code-in-string does.
func EscapeOrgBlock(s string) string {
	return orgEscapeRe.ReplaceAllString(s, "$1,$2")
}

// OrgQuote wraps text in a quote block followed by a link to the source.
// Visual-mode Y and the inbox use it, so both give the same quote.
func OrgQuote(text, url, title string) string {
	return "#+begin_quote\n" + EscapeOrgBlock(text) + "\n#+end_quote\n[[" + url + "][" + title + "]]"
}

// InboxEntry renders one inbox entry: a heading named after the page, a
// property drawer with the source and capture time, then the quote. It
// starts with a blank line and ends with a newline.
func InboxEntry(text, url, title string, now time.Time) string {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	heading := line(title)
	if heading == "" {
		heading = line(url)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n* %s\n:PROPERTIES:\n", heading)
	if webSource(url) {
		fmt.Fprintf(&b, ":ROAM_REFS: %s\n", line(url))
	}
	fmt.Fprintf(&b, ":CAPTURED: %s\n:END:\n", now.Format("[2006-01-02 Mon 15:04]"))
	b.WriteString(OrgQuote(text, url, title))
	b.WriteString("\n")
	return b.String()
}

// EnsureInbox creates the inbox file with InboxHeader, mode 0600, when it
// does not exist. Missing parent directories are created with mode 0700.
func EnsureInbox(path string) error {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := createAppendFile(path, InboxHeader)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}

// createAppendFile publishes a complete private file without replacing an
// existing destination. Missing parent directories are private too.
func createAppendFile(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".bobo-inbox-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

// AppendInbox adds entry to the inbox at path in one O_APPEND write, so
// concurrent appends do not interleave. It creates the file first if needed.
func AppendInbox(path, entry string) error {
	if err := EnsureInbox(path); err != nil {
		return err
	}
	return safefile.Append(path, []byte(entry))
}

// InboxElisp returns an expression for emacsclient --eval that appends
// entry to path through Emacs, so a buffer visiting the file stays in sync.
func InboxElisp(path, entry string) string {
	return fmt.Sprintf(`(with-current-buffer (find-file-noselect %s) (save-excursion (goto-char (point-max)) (insert %s)) (save-buffer) nil)`,
		elispString(path), elispString(entry))
}

// elispString quotes s as an Emacs Lisp string literal.
func elispString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
