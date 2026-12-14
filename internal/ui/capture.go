package ui

import (
	"context"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// captureTimeout bounds one emacsclient run. emacsclient -n returns at once
// when the server answers, so this only stops a hung client.
const captureTimeout = 30 * time.Second

// Runner runs argv, with argv[0] as the program and the rest as arguments.
// No shell is involved. Tests replace it with a fake.
type Runner func(ctx context.Context, argv []string) error

// ExecRunner runs argv directly. A nonzero exit returns the exit status and
// the first line of stderr.
func ExecRunner(ctx context.Context, argv []string) error {
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(firstLine(stderr.String())); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func OrgProtocolURL(protocol, template, pageURL, title, body string, selection bool) string {
	enc := func(s string) string {
		const hex = "0123456789ABCDEF"
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c)) {
				b.WriteByte(c)
			} else {
				b.WriteByte('%')
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&15])
			}
		}
		return b.String()
	}
	key := "url"
	scheme := "capture"
	if protocol == "roam-ref" {
		key = "ref"
		scheme = "roam-ref"
	}
	out := "org-protocol://" + scheme + "?template=" + enc(template) + "&" + key + "=" + enc(pageURL) + "&title=" + enc(title)
	if selection {
		out += "&body=" + enc(body)
	}
	return out
}

func OrgProtocolCapture(run Runner, client []string, protocolURL string) error {
	if len(client) == 0 {
		return fmt.Errorf("BOBO_EMACSCLIENT is not set")
	}
	if run == nil {
		run = ExecRunner
	}
	argv := append(append([]string{}, client...), "-n", protocolURL)
	ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
	defer cancel()
	if err := run(ctx, argv); err != nil {
		return fmt.Errorf("emacsclient: %w", err)
	}
	return nil
}

func isWebCaptureURL(raw string) string {
	raw = strings.TrimPrefix(raw, "view-source:")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return raw
}

func (m *Model) orgProtocolCapture(body string, selection bool) tea.Cmd {
	if m.cur == nil || m.cur.res == nil {
		m.setStatus("org-protocol capture needs a web page", true)
		return nil
	}
	pageURL := isWebCaptureURL(m.cur.url)
	if pageURL == "" {
		m.setStatus("org-protocol capture needs a web page", true)
		return nil
	}
	client := ClientArgv(firstSet(m.cfg.EmacsClient, os.Getenv("BOBO_EMACSCLIENT")))
	if len(client) == 0 {
		m.setStatus("set BOBO_EMACSCLIENT to your emacsclient command, e.g. emacsclient", true)
		return nil
	}
	protocol := m.cfg.OrgProtocol
	if protocol == "" {
		protocol = "roam-ref"
	}
	template := m.cfg.OrgProtocolTemplate
	if template == "" {
		template = "r"
	}
	arg := OrgProtocolURL(protocol, template, pageURL, m.cur.res.Title, body, selection)
	run := m.cfg.RunClient
	tabID := m.currentTabID()
	return func() tea.Msg { return orgProtocolMsg{tabID, OrgProtocolCapture(run, client, arg), protocol} }
}

// ClientArgv splits a BOBO_EMACSCLIENT value on whitespace into argv. It
// returns nil when the value is empty, so the key can explain how to set it.
func ClientArgv(v string) []string {
	return strings.Fields(v)
}

// Capture asks the Emacs server behind client to open path with
// "client -n path". The path is one argv item. A nil run uses ExecRunner.
func Capture(run Runner, client []string, path string) error {
	if len(client) == 0 {
		return fmt.Errorf("BOBO_EMACSCLIENT is not set")
	}
	if run == nil {
		run = ExecRunner
	}
	argv := make([]string, 0, len(client)+2)
	argv = append(argv, client...)
	argv = append(argv, "-n", path)
	ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
	defer cancel()
	if err := run(ctx, argv); err != nil {
		return fmt.Errorf("emacsclient: %w", err)
	}
	return nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
