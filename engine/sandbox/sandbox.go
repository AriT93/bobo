// Package sandbox starts a process that can only compute and use the pipes it
// was given. The parent calls Start, the child calls Enter before it touches
// anything hostile. README.md in engine/broker tells what each platform stops.
package sandbox

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Config describes the process to start.
type Config struct {
	Path          string // of the program
	Args          []string
	Stdin, Stdout *os.File
	Stderr        io.Writer
	// Memory is a bound that the kernel enforces, where it can. It should be
	// well above the limit that the caller watches with Process.Memory.
	Memory int64
	// Off leaves the process without isolation, for development.
	Off bool
	// Read names files and directories that the program needs to start.
	Read []string
}

// Status is what a child tells about its isolation.
type Status struct {
	// Active means that opening files and using the network were tried and
	// failed.
	Active  bool     `json:"active"`
	Layers  []string `json:"layers,omitempty"`
	Missing []string `json:"missing,omitempty"`
}

func (s Status) String() string {
	b := "off"
	if s.Active {
		b = "active"
	}
	if len(s.Layers) > 0 {
		b += ": " + strings.Join(s.Layers, ", ")
	}
	if len(s.Missing) > 0 {
		b += "; missing: " + strings.Join(s.Missing, ", ")
	}
	return b
}

func (s *Status) add(layer string, err error) {
	if err == nil {
		s.Layers = append(s.Layers, layer)
	} else {
		s.Missing = append(s.Missing, fmt.Sprintf("%s (%v)", layer, err))
	}
}

// ErrInactive means that Enter could not isolate the process.
var ErrInactive = errors.New("no working sandbox")

// Process is a running child.
type Process struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
	extra
}

// background is a variable so that a test can begin on the main thread.
var background = func(f func()) { go offMain(f) }

// Start runs a program. It gets the given pipes, no other file, and only the
// time zone from the environment.
func Start(c Config) (*Process, error) {
	p := &Process{done: make(chan struct{})}
	started := make(chan error)
	background(func() {
		defer close(p.done)
		err := p.start(c)
		started <- err
		if err == nil {
			// On Linux the thread that started the child has to live as long as
			// it, so this goroutine waits.
			p.err = p.cmd.Wait()
			p.release()
		}
	})
	if err := <-started; err != nil {
		return nil, fmt.Errorf("start %s: %w", c.Path, err)
	}
	return p, nil
}

func command(c Config, path string, args ...string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Env = []string{}
	if zone, ok := os.LookupEnv("TZ"); ok {
		cmd.Env = append(cmd.Env, "TZ="+zone) // for Date
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	cmd.WaitDelay = time.Second
	return cmd
}

// Pid is the process id, for messages and tests.
func (p *Process) Pid() int { return p.cmd.Process.Pid }

// Kill ends the process at once.
func (p *Process) Kill() { p.cmd.Process.Kill() }

// Done is closed when the process has ended.
func (p *Process) Done() <-chan struct{} { return p.done }

// Wait waits for the end of the process and returns the error of exec.Cmd.
func (p *Process) Wait() error {
	<-p.done
	return p.err
}

// Memory is the memory that the process uses now, as the system counts it.
func (p *Process) Memory() (int64, error) { return memory(p) }

// Enter isolates the calling process. memory is Config.Memory. Without a
// working sandbox it fails with ErrInactive, unless off is set.
func Enter(memory int64, off bool) (Status, error) {
	var s Status
	closeInherited()
	limitResources(&s, memory)
	if !off {
		enter(&s)
	}
	if open := leaks(); len(open) == 0 {
		s.Active = true
	} else if !off {
		slices.Sort(open)
		return s, fmt.Errorf("%w: %s still possible; %s", ErrInactive, strings.Join(open, " and "), s)
	}
	return s, nil
}
