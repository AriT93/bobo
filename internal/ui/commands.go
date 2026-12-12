package ui

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/procenv"
	"git.turetzky.org/ari/bobo/internal/render"
)

// Command inputs: what a command gets on stdin and in {file}.
const (
	InputText      = "text"      // the plain text of the view
	InputSelection = "selection" // the visual selection
	InputNone      = "none"      // nothing on stdin
)

// Command is a user command bound to ! and a digit.
type Command struct {
	Name        string
	Run         string // shell command line, run with sh -c
	Input       string // InputText, InputSelection, or InputNone
	Interactive bool   // hand the terminal to the command
}

// ValidateCommand checks one [commands] entry. key must be "1" to "9".
func ValidateCommand(key string, c Command) error {
	if len(key) != 1 || key[0] < '1' || key[0] > '9' {
		return errors.New("key must be 1 to 9")
	}
	if strings.TrimSpace(c.Run) == "" {
		return errors.New("run is empty")
	}
	switch c.Input {
	case "", InputText, InputSelection, InputNone:
	default:
		return errors.New("input accepts text, selection, or none")
	}
	return nil
}

// cmdWaitDelay bounds the wait for a cancelled command's output pipes.
const cmdWaitDelay = 2 * time.Second

// runningCmd is the non-interactive command in flight.
type runningCmd struct {
	seq    int
	name   string
	cancel context.CancelFunc
}

// cmdDoneMsg reports the end of a command.
type cmdDoneMsg struct {
	tabID     uint64
	seq       int
	name      string
	last      string // last non-empty output line, sanitized
	code      int    // exit status; -1 when the command did not run or was killed
	err       error  // start or wait failure other than a nonzero exit
	cancelled bool
}

// openedMsg reports an x (opener) run.
type openedMsg struct {
	tabID uint64
	url   string
	err   error
}

// shellQuote quotes s for sh as one word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// expandPlaceholders replaces {url}, {title}, and {file} with shell-quoted
// values in one pass, so a value that contains a placeholder is not
// expanded again.
func expandPlaceholders(script, url, title, file string) string {
	return strings.NewReplacer(
		"{url}", shellQuote(url),
		"{title}", shellQuote(title),
		"{file}", shellQuote(file),
	).Replace(script)
}

// tailBuffer keeps the last few KiB written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 4096

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailMax {
		t.buf = slices.Clone(t.buf[len(t.buf)-tailMax:])
	}
	return len(p), nil
}

// lastLine returns the last non-empty line, without control characters.
func (t *tailBuffer) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimRight(string(t.buf), " \t\r\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(render.Sanitize(s))
}

// shellCmd builds sh -c script with BOBO_URL and BOBO_TITLE set.
func shellCmd(ctx context.Context, script, url, title string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Env = append(procenv.WithoutNotionToken(os.Environ()), "BOBO_URL="+url, "BOBO_TITLE="+title)
	return cmd
}

// runShell runs cmd with stdin (nil for none) and returns the last output
// line and the exit status. It kills the whole process group on cancel.
func runShell(ctx context.Context, cmd *exec.Cmd, stdin *string) (last string, code int, err error) {
	if stdin != nil {
		cmd.Stdin = strings.NewReader(*stdin)
	}
	var out tailBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	setProcessGroup(cmd)
	cmd.WaitDelay = cmdWaitDelay
	err = cmd.Run()
	last = out.lastLine()
	if ctx.Err() != nil {
		return last, -1, ctx.Err()
	}
	code, err = exitStatus(err)
	return last, code, err
}

// exitStatus splits a Run or Wait error into an exit code and any error
// that is not a plain nonzero exit.
func exitStatus(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() >= 0 {
		return ee.ExitCode(), nil
	}
	return -1, err
}

// pageText is the plain text of the current view, without the
// renderer's link markers unless -yank-markers is set.
func (m *Model) pageText() string {
	if m.cur == nil || m.cur.res == nil {
		return ""
	}
	if m.cfg.YankMarkers || len(m.cur.res.Plain) == 0 {
		return strings.Join(m.cur.res.Plain, "\n")
	}
	saved := m.visual
	m.visual = visualSelection{active: true, selecting: true, linewise: true, cursor: textPoint{line: len(m.cur.res.Plain) - 1}}
	text := m.selectionText()
	m.visual = saved
	return text
}

// startPipe opens the | prompt.
func (m *Model) startPipe() tea.Cmd {
	if m.cur == nil || m.cur.res == nil {
		m.setStatus("no page to pipe", true)
		return nil
	}
	prompt := "| "
	if m.hasSelection() {
		prompt = "| (selection) "
	}
	return m.startInput(inputPipe, prompt, "")
}

// runPipe runs the typed command with the selection, or the view text,
// on stdin.
func (m *Model) runPipe(script string) tea.Cmd {
	if script == "" {
		return nil
	}
	text := m.pageText()
	if m.hasSelection() {
		text = m.selectionText()
		m.visual = visualSelection{}
		m.refresh()
	}
	return m.runCommand(Command{Name: script, Run: script, Input: InputText}, text)
}

// runSlot runs the command bound to ! and digit d.
func (m *Model) runSlot(d int) tea.Cmd {
	c, ok := m.cfg.Commands[d]
	if !ok {
		m.setStatus(fmt.Sprintf("no command %d in [commands]", d), true)
		return nil
	}
	if c.Name == "" {
		c.Name = fmt.Sprintf("!%d", d)
	}
	var text string
	switch c.Input {
	case InputSelection:
		if !m.hasSelection() {
			m.setStatus(c.Name+": select text with v v first", true)
			return nil
		}
		text = m.selectionText()
	default:
		if m.cur == nil || m.cur.res == nil {
			m.setStatus("no page for "+c.Name, true)
			return nil
		}
		text = m.pageText()
	}
	if m.visual.active {
		m.visual = visualSelection{}
		m.refresh()
	}
	return m.runCommand(c, text)
}

// runCommand starts c. text goes to stdin (unless the input is none or the
// command is interactive) and into {file}.
func (m *Model) runCommand(c Command, text string) tea.Cmd {
	if !c.Interactive && m.cmdRun != nil {
		m.setStatus(m.cmdRun.name+" is still running; ctrl+c cancels it", true)
		return nil
	}
	url, title := "", ""
	if m.cur != nil {
		url = m.cur.url
		if m.cur.res != nil {
			title = m.cur.res.Title
		}
	}
	file := ""
	if strings.Contains(c.Run, "{file}") {
		f, err := os.CreateTemp("", "bobo-*.txt") // mode 0600
		if err == nil {
			_, err = f.WriteString(text)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			file = f.Name()
		}
		if err != nil {
			if file != "" {
				os.Remove(file)
			}
			m.setStatus(c.Name+": "+err.Error(), true)
			return nil
		}
	}
	cleanup := func() {
		if file != "" {
			os.Remove(file)
		}
	}
	script := expandPlaceholders(c.Run, url, title, file)
	m.cmdSeq++
	seq, name := m.cmdSeq, c.Name
	tabID := m.currentTabID()

	if c.Interactive {
		cmd := shellCmd(context.Background(), script, url, title)
		return tea.ExecProcess(cmd, func(err error) tea.Msg {
			cleanup()
			code, err := exitStatus(err)
			return cmdDoneMsg{tabID: tabID, seq: seq, name: name, code: code, err: err}
		})
	}

	var stdin *string
	if c.Input != InputNone {
		stdin = &text
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cmdRun = &runningCmd{seq: seq, name: name, cancel: cancel}
	m.setStatus("running "+name+" … (ctrl+c cancels)", false)
	return func() tea.Msg {
		defer cancel()
		defer cleanup()
		last, code, err := runShell(ctx, shellCmd(ctx, script, url, title), stdin)
		if errors.Is(err, context.Canceled) {
			return cmdDoneMsg{tabID: tabID, seq: seq, name: name, cancelled: true}
		}
		return cmdDoneMsg{tabID: tabID, seq: seq, name: name, last: last, code: code, err: err}
	}
}

// cancelCommand stops the running command. It reports whether one ran.
func (m *Model) cancelCommand() bool {
	if m.cmdRun == nil {
		return false
	}
	m.cmdRun.cancel()
	m.setStatus("cancelling "+m.cmdRun.name+" …", false)
	return true
}

func (m *Model) commandDone(msg cmdDoneMsg) {
	if m.cmdRun != nil && m.cmdRun.seq == msg.seq {
		m.cmdRun = nil
	}
	switch {
	case msg.cancelled:
		m.setStatus(msg.name+": cancelled", false)
	case msg.err != nil:
		m.setStatus(msg.name+": "+msg.err.Error(), true)
	default:
		s := fmt.Sprintf("%s: exit %d", msg.name, msg.code)
		if msg.last != "" {
			s += " · " + msg.last
		}
		m.setStatus(s, msg.code != 0)
	}
}

// openTarget runs the opener on the selected link or the page URL.
func (m *Model) openTarget() tea.Cmd {
	opener := strings.Fields(firstSet(m.cfg.Opener, os.Getenv("BOBO_OPENER")))
	if len(opener) == 0 {
		m.setStatus("set BOBO_OPENER or general.opener (e.g. xdg-open or open), then press x", true)
		return nil
	}
	u := m.yankTarget()
	if u == "" {
		m.setStatus("no page or link to open", true)
		return nil
	}
	if m.cur != nil && isWebURL(m.cur.url) && isHandoffURL(u) && m.handoffTarget == "" {
		m.handoffTarget = u
		m.handoffOpener = true
		return m.startInput(inputConfirm, "open local or app target "+cleanText(u, 100)+"? y/n ", "")
	}
	return m.runOpener(u)
}

func (m *Model) runOpener(u string) tea.Cmd {
	opener := strings.Fields(firstSet(m.cfg.Opener, os.Getenv("BOBO_OPENER")))
	if len(opener) == 0 {
		m.setStatus("set BOBO_OPENER or general.opener (e.g. xdg-open or open), then press x", true)
		return nil
	}
	if !validHandoffOperand(u) {
		m.setStatus("invalid opener target", true)
		return nil
	}
	argv := append(slices.Clone(opener), u)
	tabID := m.currentTabID()
	start := m.cfg.StartOpener
	if start == nil {
		start = StartDetached
	}
	return func() tea.Msg { return openedMsg{tabID: tabID, url: u, err: start(argv)} }
}

func validHandoffOperand(raw string) bool {
	if strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\x00\r\n\t ") {
		return false
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.Scheme == "" || !validScheme(u.Scheme) {
		return false
	}
	if strings.EqualFold(u.Scheme, "javascript") || strings.EqualFold(u.Scheme, "data") {
		return false
	}
	if u.Scheme == "file" {
		return u.Path != "" && u.Opaque == ""
	}
	if u.Opaque != "" {
		return true
	}
	return u.Host != "" && u.User == nil
}

func validScheme(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	return true
}

// StartDetached starts argv without a shell, with no terminal I/O, and
// does not wait for it. A GUI browser can keep running after bobo exits.
func StartDetached(argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	newProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// commandHelp lists the configured commands for the ? overlay.
func (m *Model) commandHelp() string {
	if len(m.cfg.Commands) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nCommands (! then the digit)\n\n")
	for d := 1; d <= 9; d++ {
		c, ok := m.cfg.Commands[d]
		if !ok {
			continue
		}
		in := c.Input
		if in == "" {
			in = InputText
		}
		if c.Interactive {
			in += ", interactive"
		}
		name := c.Name
		if name == "" {
			name = c.Run
		}
		fmt.Fprintf(&b, "  !%d  %s (%s)\n", d, render.Sanitize(name), in)
	}
	return strings.TrimRight(b.String(), "\n")
}
