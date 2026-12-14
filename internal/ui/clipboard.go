package ui

import (
	"context"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"os"
	"os/exec"
	"strings"
	"time"
)

// tmuxClipboardTimeout bounds the tmux query made on the first copy.
const tmuxClipboardTimeout = time.Second

// clipCheck caches the outer-terminal clipboard check for the session. It
// runs at most once, on the first copy made inside tmux.
type clipCheck struct {
	query func() (string, error)
	done  bool
	value string // tmux set-clipboard value, trimmed
	err   error  // query failure, e.g. tmux is not installed
}

// queryTmuxClipboard returns tmux's global set-clipboard option.
func queryTmuxClipboard() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxClipboardTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", "show", "-gv", "set-clipboard")
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// copyStatus returns the status text for a copy of u and whether it is an
// error. Outside tmux the text is just the copied URL. Inside tmux it adds a
// warning when tmux does not pass OSC 52 to the outer terminal.
func (m *Model) copyStatus(u string) (string, bool) {
	done := "copied " + u
	if os.Getenv("TMUX") == "" {
		return done, false
	}
	if m.clip == nil {
		m.clip = &clipCheck{query: m.cfg.tmuxQuery()}
	}
	if !m.clip.done {
		v, err := m.clip.query()
		m.clip.value, m.clip.err = strings.TrimSpace(v), err
		m.clip.done = true
	}
	const fix = "set -g set-clipboard on in tmux.conf"
	switch {
	case m.clip.err != nil:
		return "if copy does not reach your clipboard, " + fix + "; " + done, false
	case m.clip.value != "on":
		return "copy may not reach the terminal (tmux set-clipboard is " +
			m.clip.value + "): " + fix + "; " + done, true
	}
	return done, false
}

// tmuxQuery returns the configured tmux query, or the real one.
func (c Config) tmuxQuery() func() (string, error) {
	if c.TmuxClipboard != nil {
		return c.TmuxClipboard
	}
	return queryTmuxClipboard
}
