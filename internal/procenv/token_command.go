package procenv

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const TokenCommandTimeout = 20 * time.Second

// CommandOutput runs an argv directly, with no credential in the environment.
func CommandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = WithoutNotionToken(cmd.Environ())
	return cmd.Output()
}

// TokenCommand captures stdout and reports failures without command arguments or output.
func TokenCommand(ctx context.Context, argv []string, timeout time.Duration, run func(context.Context, string, ...string) ([]byte, error)) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := run(cmdCtx, argv[0], argv[1:]...)
	if err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	if cmdCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		return "", fmt.Errorf("token command timed out after %s: unlock 1Password or check token_command", timeout)
	}
	return "", errors.New("token_command failed")
}
