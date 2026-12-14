package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/export"
)

// inboxMsg reports an a (append to inbox) run.
type inboxMsg struct {
	tabID uint64
	path  string
	chars int
	err   error
}

// inboxPath is $BOBO_INBOX, else the configured inbox, else inbox.org in
// the export directory. Config.Inbox already holds env or config when main
// resolved it.
func (m *Model) inboxPath() string {
	if p := firstSet(m.cfg.Inbox, os.Getenv("BOBO_INBOX")); p != "" {
		return p
	}
	return filepath.Join(firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR")), "inbox.org")
}

// appendInbox appends the visual selection to the inbox file. With
// InboxViaEmacs and an emacsclient command, Emacs does the write.
func (m *Model) appendInbox() tea.Cmd {
	entry := export.InboxEntry(m.selectionText(), m.cur.url, m.cur.res.Title, time.Now())
	path := m.inboxPath()
	chars := utf8.RuneCountInString(entry)
	var client []string
	if m.cfg.InboxViaEmacs {
		client = ClientArgv(firstSet(m.cfg.EmacsClient, os.Getenv("BOBO_EMACSCLIENT")))
	}
	run := m.cfg.RunClient
	tabID := m.currentTabID()
	return func() tea.Msg {
		if len(client) == 0 {
			return inboxMsg{tabID, path, chars, export.AppendInbox(path, entry)}
		}
		return inboxMsg{tabID, path, chars, appendViaEmacs(run, client, path, entry)}
	}
}

// appendViaEmacs creates the file if needed, then appends with
// "client --eval EXPR" so a buffer visiting the inbox stays in sync.
func appendViaEmacs(run Runner, client []string, path, entry string) error {
	if run == nil {
		run = ExecRunner
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := export.EnsureInbox(abs); err != nil {
		return err
	}
	argv := append(append([]string(nil), client...), "--eval", export.InboxElisp(abs, entry))
	ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
	defer cancel()
	if err := run(ctx, argv); err != nil {
		return fmt.Errorf("emacsclient: %w", err)
	}
	return nil
}

func (m *Model) inboxStatus(msg inboxMsg) {
	if msg.err != nil {
		m.setStatus("inbox append failed: "+msg.err.Error(), true)
		return
	}
	m.setStatus(fmt.Sprintf("appended %d chars to %s", msg.chars, filepath.Base(msg.path)), false)
}
