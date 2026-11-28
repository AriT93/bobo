package ui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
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
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(firstLine(stderr.String())); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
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
