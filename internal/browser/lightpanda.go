package browser

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/AriT93/bobo/internal/engine"
)

// Lightpanda gives each session its own process and exposes only the
// methods of Session. It cannot grant local access per origin.
func Lightpanda() engine.Backend {
	return engine.Backend{
		Name:      "lightpanda",
		UserAgent: "Lightpanda/1.0",
		Open: func(opts Options) (engine.Session, error) {
			return openLightpanda(opts)
		},
	}
}

type lightpandaSession struct{ engine.Session }

func openLightpanda(opts Options, extra ...string) (engine.Session, error) {
	// Never send credentials when the challenger origin is unavailable.
	opts.Auth, opts.AuthBlocked = nil, nil
	if opts.UserAgent != "" {
		return nil, errors.New("lightpanda does not support custom user agents")
	}
	if opts.ProfileDir != "" || len(opts.LocalAccess) != 0 {
		return nil, errors.New("lightpanda does not support profiles or local access grants")
	}
	path := opts.ExecPath
	if path == "" {
		path = "lightpanda"
	}
	binary, err := exec.LookPath(path)
	if err != nil {
		return nil, fmt.Errorf("lightpanda not installed or executable not found: %w", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	if err := l.Close(); err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, "serve", "--host", "127.0.0.1", "--port", port,
		"--block-private-networks", "--disable-metrics", "--load-resources", "stylesheet", "--http-max-response-size", "104857600")
	cmd.Args = append(cmd.Args, extra...)
	// Keep credentials and proxy settings out of the child environment.
	cmd.Env = []string{"LIGHTPANDA_DISABLE_TELEMETRY=true"}
	logs, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start lightpanda: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop := func() {
		cancel()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	timer := time.AfterFunc(5*time.Second, func() {
		cancel()
		_ = cmd.Process.Kill()
	})
	defer timer.Stop()
	scanner := bufio.NewScanner(logs)
	ready := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "server running") {
			ready = true
			break
		}
	}
	if !ready {
		stop()
		return nil, errors.New("lightpanda failed to start")
	}
	go func() {
		for scanner.Scan() {
		}
	}()
	alloc, cancelAlloc := remote.NewAllocator(ctx, "ws://127.0.0.1:"+port+"/")
	logger := newLogger(opts)
	tab, cancelTab := chromedp.NewContext(alloc, chromedp.WithLogf(logger.Printf), chromedp.WithErrorf(logger.Printf))
	b := newSession(opts, tab, cancelTab, func() {
		stop()
		cancelAlloc()
	})
	b.lightpanda = true
	// A page can set cookies or submit a form without a user action.
	b.private.Store(true)
	if _, err := chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		b.Close()
		return nil, fmt.Errorf("connect to lightpanda: %w", err)
	}
	if err := b.setup(); err != nil {
		b.Close()
		return nil, err
	}
	if !timer.Stop() {
		b.Close()
		return nil, errors.New("lightpanda startup timed out")
	}
	return lightpandaSession{b}, nil
}
