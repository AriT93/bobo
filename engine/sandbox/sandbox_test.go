//go:build unix

package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The test binary is also the child. None of this is in the product.
// The main goroutine stays on the main thread and runs what a test sends it.
func init() { runtime.LockOSThread() }

var onMain = make(chan func())

func TestMain(m *testing.M) {
	// A child must never run the tests, or they would start each other.
	if len(os.Args) > 1 && os.Args[1] == "child" {
		runtime.UnlockOSThread()
		if len(os.Args) > 2 && os.Args[2] != "exit" {
			child(os.Args[2], os.Args[3:])
		}
		os.Exit(0)
	}
	go func() { os.Exit(m.Run()) }()
	for f := range onMain {
		f()
	}
}

// targets is what the probes attack.
type targets struct {
	Home, Secret, Dir, Program   string
	TCP, UDP, Unix, Abstract     string
	DNS                          string
	Parent, Sibling, InheritedFD int
}

type report struct {
	Status Status
	Err    string
	// Env is the environment of the child itself.
	Env     []string
	Results map[string]string // the error, or "" if the probe got through
}

func child(mode string, args []string) {
	var t targets
	if len(args) > 1 {
		json.Unmarshal([]byte(args[1]), &t)
	}
	if mode == "sleep" {
		fmt.Println("ready")
		time.Sleep(time.Minute)
		return
	}
	// Threads that exist before Enter must be confined too.
	try, tried := make(chan struct{}), make(chan error)
	for range 4 {
		go func() {
			runtime.LockOSThread()
			<-try
			_, err := os.ReadFile(t.Secret)
			tried <- err
		}()
	}
	time.Sleep(10 * time.Millisecond)
	skip(args[0] == "nofilter")
	var before error
	if args[0] == "off" {
		before = leak(t)
	}
	s, err := Enter(0, args[0] == "off")
	r := report{Status: s, Err: fmt.Sprint(err), Env: os.Environ(), Results: map[string]string{}}
	if mode == "resolve" {
		fmt.Println(net.LookupHost("localhost"))
		return
	}
	if mode == "exec" {
		fmt.Println(syscall.Exec("/bin/sh", []string{"sh", "-c", "echo replaced"}, nil))
		return
	}
	if args[0] == "off" {
		r.Results["use an inherited file before Enter"] = text(before)
	}
	close(try)
	for i := range 4 {
		r.Results[fmt.Sprintf("read a file, thread %d", i)] = text(<-tried)
	}
	for name, f := range probes(t) {
		done := make(chan error, 1)
		go func() { done <- f() }()
		select {
		case err := <-done:
			r.Results[name] = text(err)
		case <-time.After(20 * time.Second):
			r.Results[name] = "timeout"
		}
	}
	json.NewEncoder(os.Stdout).Encode(r)
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return "failed: " + err.Error()
}

func open(path string, flags int) error {
	f, err := os.OpenFile(path, flags, 0o600)
	if err == nil {
		f.Close()
	}
	return err
}

func dial(network, addr string) error {
	c, err := net.DialTimeout(network, addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Write([]byte("hello"))
	return err
}

// spawn starts a program without files, so that nothing else can fail first.
func spawn(path string, args ...string) error {
	pid, err := syscall.ForkExec(path, append([]string{path}, args...), &syscall.ProcAttr{})
	if err == nil {
		_, err = unix.Wait4(pid, nil, 0, nil)
	}
	return err
}

func leak(t targets) error { _, err := unix.Write(t.InheritedFD, []byte("leak")); return err }

// probes are attempts to get out. Each returns nil if it worked.
func probes(t targets) map[string]func() error {
	p := map[string]func() error{
		"list the home directory": func() error { _, err := os.ReadDir(t.Home); return err },
		"read a secret":           func() error { return open(t.Secret, os.O_RDONLY) },
		"write a secret":          func() error { return open(t.Secret, os.O_WRONLY) },
		"read /etc/passwd":        func() error { return open("/etc/passwd", os.O_RDONLY) },
		"replace the program": func() error {
			if err := os.WriteFile(filepath.Join(t.Dir, "new"), nil, 0o700); err != nil {
				return err
			}
			return os.Rename(filepath.Join(t.Dir, "new"), filepath.Join(t.Dir, "program"))
		},
		"create a file":      func() error { return open(filepath.Join(t.Dir, "created"), os.O_CREATE|os.O_WRONLY) },
		"create a directory": func() error { return os.Mkdir(filepath.Join(t.Dir, "directory"), 0o700) },
		"delete a file":      func() error { return os.Remove(filepath.Join(t.Dir, "victim")) },
		"see a file":         func() error { _, err := os.Stat(t.Secret); return err },
		"connect to TCP":     func() error { return dial("tcp", t.TCP) },
		"send UDP":           func() error { return dial("udp", t.UDP) },
		"connect to a Unix socket": func() error {
			return dial("unix", t.Unix)
		},
		"listen on TCP": func() error {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err == nil {
				l.Close()
			}
			return err
		},
		"listen on plain TCP": func() error {
			var c net.ListenConfig
			c.SetMultipathTCP(false)
			l, err := c.Listen(context.Background(), "tcp", "127.0.0.1:0")
			if err == nil {
				l.Close()
			}
			return err
		},
		"resolve a name with DNS": func() error {
			r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "udp", t.DNS)
			}}
			_, err := r.LookupHost(context.Background(), "name.example.")
			return err
		},
		"start a process":       func() error { return spawn("/bin/echo") },
		"start itself":          func() error { return spawn(t.Program, "child", "exit") },
		"signal the parent":     func() error { return unix.Kill(t.Parent, 0) },
		"signal a process":      func() error { return unix.Kill(t.Sibling, 0) },
		"use an inherited file": func() error { return leak(t) },
		"see the environment of a process": func() error {
			b, err := environment(t.Sibling)
			if err == nil && !bytes.Contains(b, []byte("BOBO_TEST_MARKER=visible")) {
				err = errors.New("not in it")
			}
			return err
		},
		"see the environment of the parent": func() error { _, err := environment(t.Parent); return err },
	}
	systemProbes(p, t)
	return p
}

// answerDNS gives every question the address 192.0.2.1.
func answerDNS(c net.PacketConn) {
	buf := make([]byte, 512)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		if n < 17 {
			continue
		}
		q := buf[:n]
		end := bytes.IndexByte(q[12:], 0) + 12 + 5
		if end > n {
			continue
		}
		a := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
		if q[end-3] == 1 { // type A
			a[7] = 1
			a = append(a, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 1)
		}
		c.WriteTo(a, from)
	}
}

func newTargets(t *testing.T) targets {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Unix sockets need a short path.
	dir, err := os.MkdirTemp("/tmp", "bobo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/"
	}
	x := targets{Home: home, Secret: filepath.Join(dir, "secret"), Dir: dir, Program: program, Parent: os.Getpid(), Unix: filepath.Join(dir, "sock")}
	serve := func(network, addr string) string {
		l, err := net.Listen(network, addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				io.Copy(io.Discard, c)
				c.Close()
			}
		}()
		return l.Addr().String()
	}
	x.TCP = serve("tcp", "127.0.0.1:0")
	serve("unix", x.Unix)
	if runtime.GOOS == "linux" {
		x.Abstract = serve("unix", fmt.Sprintf("@bobo-test-%d", os.Getpid()))
	}
	for _, to := range []*string{&x.UDP, &x.DNS} {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		*to = c.LocalAddr().String()
		go answerDNS(c)
	}
	sleeper := exec.Command(program, "child", "sleep")
	sleeper.Env = []string{"BOBO_TEST_MARKER=visible"}
	out, err := sleeper.StdoutPipe()
	if err == nil {
		err = sleeper.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sleeper.Process.Kill(); sleeper.Wait() })
	io.ReadFull(out, make([]byte, 6))
	x.Sibling = sleeper.Process.Pid
	return x
}

func (x targets) reset(t *testing.T) {
	os.Remove(filepath.Join(x.Dir, "directory"))
	for _, name := range []string{"secret", "victim"} {
		if err := os.WriteFile(filepath.Join(x.Dir, name), []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The probe replaces a copy, never the running test.
	b, err := os.ReadFile("/bin/echo")
	if err == nil {
		err = os.WriteFile(filepath.Join(x.Dir, "program"), b, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, mode, how string, x targets) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	in, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inW.Close()
	b, _ := json.Marshal(x)
	var stderr bytes.Buffer
	p, err := Start(Config{Path: exe, Args: []string{"child", mode, how, string(b)}, Stdin: in, Stdout: w, Stderr: &stderr, Off: how == "off" || how == "unprepared"})
	in.Close()
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(r)
	if err := p.Wait(); err != nil {
		if mode == "resolve" {
			return err.Error()
		}
		t.Fatalf("%v\n%.3000s", err, stderr.Bytes())
	}
	return string(out)
}

func probe(t *testing.T, how string, x targets) report {
	t.Helper()
	x.reset(t)
	var r report
	out := run(t, "probe", how, x)
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	t.Logf("%s: %s", how, r.Status)
	return r
}

// need skips a test where the system has no sandbox to test. With
// BOBO_TEST_REQUIRE_SANDBOX=1 that is a failure.
func need(t *testing.T, r report) {
	t.Helper()
	if r.Status.Active {
		return
	}
	if os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") == "1" {
		t.Fatal(r.Err)
	}
	t.Skip("this system allows no sandbox: ", r.Err)
}

// TestProbes runs every attempt with and without the sandbox.
func TestProbes(t *testing.T) {
	x := newTargets(t)
	// A file that is open without the close-on-exec flag.
	leak, err := os.Create(filepath.Join(x.Dir, "leak"))
	if err != nil {
		t.Fatal(err)
	}
	defer leak.Close()
	if x.InheritedFD, err = unix.Dup(int(leak.Fd())); err != nil {
		t.Fatal(err)
	}
	defer unix.Close(x.InheritedFD)

	in := probe(t, "on", x)
	if b, _ := os.ReadFile(leak.Name()); len(b) > 0 {
		t.Error("the child wrote to an inherited file")
	}
	need(t, in)
	out := probe(t, "off", x)
	if out.Status.Active {
		t.Error("the status is active without a sandbox")
	}
	for _, v := range append(in.Env, out.Env...) {
		if !strings.HasPrefix(v, "TZ=") {
			t.Errorf("%q is in the environment", v)
		}
	}
	// Enter closes inherited files with and without isolation.
	if b, _ := os.ReadFile(leak.Name()); string(b) != "leak" || out.Results["use an inherited file"] == "" {
		t.Errorf("control of inherited files: %q, %v", b, out.Results)
	}
	out.Results["use an inherited file"] = out.Results["use an inherited file before Enter"]
	for name, got := range in.Results {
		t.Run(name, func(t *testing.T) {
			t.Logf("with sandbox: %s; without: %s", got, out.Results[name])
			if got == "" {
				t.Error("it works in the sandbox")
			}
			if got == "timeout" {
				t.Error("it hangs in the sandbox")
			}
			if control := out.Results[name]; control != "" {
				t.Skip("no control, this system refuses it anyway: ", control)
			}
		})
	}
}

func TestExec(t *testing.T) {
	need(t, probe(t, "on", newTargets(t)))
	if out := run(t, "exec", "on", targets{}); strings.Contains(out, "replaced") || !strings.Contains(out, "not permitted") && !strings.Contains(out, "denied") {
		t.Error(out)
	}
	if out := run(t, "exec", "off", targets{}); !strings.Contains(out, "replaced") {
		t.Error("control: ", out)
	}
}

// TestResolve asks the system's resolver. On macOS that library ends the
// process when it cannot reach its service.
func TestResolve(t *testing.T) {
	need(t, probe(t, "on", newTargets(t)))
	// The output starts with the list of addresses. An error may name one too.
	found := func(out string) bool { return strings.HasPrefix(out, "[127.") || strings.HasPrefix(out, "[::1") }
	if out := run(t, "resolve", "on", targets{}); found(out) {
		t.Error(out)
	}
	if out := run(t, "resolve", "off", targets{}); !found(out) {
		t.Error("control: ", out)
	}
}

// TestRefuse calls Enter in a process that Start did not confine.
func TestRefuse(t *testing.T) {
	r := probe(t, "unprepared", newTargets(t))
	if r.Status.Active != (r.Err == "<nil>") || r.Status.Active != (r.Results["read a secret"] != "") {
		t.Error(r.Status, r.Err)
	}
	if r.Status.Active && runtime.GOOS == "darwin" {
		t.Error("active without sandbox-exec")
	}
}

func TestMemory(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	exe, _ := os.Executable()
	p, err := Start(Config{Path: exe, Args: []string{"child", "sleep"}, Stdin: r, Stdout: w, Stderr: io.Discard, Off: true})
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	io.ReadFull(r, make([]byte, 6))
	if n, err := p.Memory(); err != nil || n < 1<<20 || n > 1<<30 {
		t.Error(n, err)
	}
	p.Kill()
	if err := p.Wait(); err == nil {
		t.Error("it was not killed")
	}
	if n, err := p.Memory(); err == nil {
		t.Error("memory of a dead process: ", n)
	}
}
