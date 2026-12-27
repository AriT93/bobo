//go:build unix

package engineproc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/broker"
	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/ipc"
	"golang.org/x/sys/unix"
)

// The test binary is also the engine, a content process that ignores a closed
// pipe, and a bobo to kill.
func TestMain(m *testing.M) {
	// Anything but a flag names a child, which must never run the tests.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		exe, _ := os.Executable()
		c := broker.Config{Version: "1", Program: exe, Args: []string{"content"}, AllowNoSandbox: slices.Contains(os.Args, "-allow-no-sandbox")}
		c.Limits.Task, c.Limits.Overdue = time.Second, time.Second
		switch os.Args[1] {
		case "content":
			os.Exit(content.Main("1", os.Args[2:]))
		case "stubborn":
			conn := ipc.New(os.Stdin, os.Stdout, ipc.Options{})
			conn.Handshake(ipc.Hello{Version: "1", Detail: []byte(`{"active":true,"sandbox":"a lie"}`)})
			time.Sleep(time.Hour)
		case "stubborn-broker":
			b, _ := broker.New(broker.Config{Version: "1", Program: exe, Args: []string{"stubborn"}, AllowNoSandbox: true})
			conn := ipc.New(os.Stdin, os.Stdout, ipc.Options{})
			conn.Handshake(ipc.Hello{Version: "1"})
			b.Open(context.Background(), "about:blank")
			conn.Serve()
			b.Close()
		case "broker":
			if err := broker.Serve(c, os.Stdin, os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		case "bobo":
			e, err := Start(context.Background(), Options{Version: "1", Path: exe, AllowNoSandbox: c.AllowNoSandbox})
			if err == nil {
				_, err = e.Open(context.Background(), "about:blank", nil)
			}
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			fmt.Println(e.cmd.Process.Pid)
			time.Sleep(time.Hour)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func start(t *testing.T, o Options) *Engine {
	t.Helper()
	o.Version = "1"
	o.Path, _ = os.Executable()
	e, err := Start(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// startAny allows pages without isolation if this system has no sandbox.
func startAny(t *testing.T) (*Engine, bool) {
	t.Helper()
	e := start(t, Options{})
	p, err := e.Open(context.Background(), "about:blank", nil)
	var x *ipc.Error
	if errors.As(err, &x) && x.Code == ipc.CodeSandbox && os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1" {
		t.Log("without a sandbox: ", err)
		return start(t, Options{AllowNoSandbox: true}), true
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(context.Background()); err != nil {
		t.Error(err)
	}
	return e, false
}

func TestPages(t *testing.T) {
	ctx := context.Background()
	e, _ := startAny(t)
	lines := make(chan ipc.ConsoleMessage, 10)
	p, err := e.Open(ctx, "about:blank", func(m ipc.ConsoleMessage) { lines <- m })
	if err != nil {
		t.Fatal(err)
	}
	if p.Origin != "null" || p.URL != "about:blank" || p.Sandbox == "" {
		t.Errorf("%+v", p.PageOpened)
	}
	if v, err := p.Eval(ctx, "x", "navigator.userAgent"); err != nil || v.Text != "Mozilla/5.0 (compatible; bobo)" {
		t.Error(v, err)
	}
	if v, err := p.Eval(ctx, "x", `console.warn("hi"); [1, 2]`); err != nil || v != (ipc.Value{Type: "object", Text: "[1,2]"}) {
		t.Error(v, err)
	}
	if m := <-lines; m != (ipc.ConsoleMessage{Level: "warn", Text: "hi"}) {
		t.Error(m)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := p.Eval(short, "x", `new Promise(() => {})`); err == nil {
		t.Error("no deadline")
	}
	other, err := e.Open(ctx, "about:blank", nil)
	if err != nil {
		t.Fatal(err)
	}
	var x *ipc.Error
	if _, err := other.Eval(ctx, "x", `Array.prototype.indexOf.call({length: 2 ** 53 - 1}, 1)`); !errors.As(err, &x) || x.Code != ipc.CodeScript {
		t.Error(err)
	}
	<-other.Done()
	if !errors.As(other.Err(), &x) || x.Code != ipc.CodeScript {
		t.Error(other.Err())
	}
	if v, err := p.Eval(ctx, "x", `7`); err != nil || v.Text != "7" {
		t.Error(v, err)
	}
	if _, err := e.Open(ctx, "file:///etc/passwd", nil); !errors.As(err, &x) || x.Code != ipc.CodeBadURL {
		t.Error(err)
	}
	e.cmd.Process.Kill()
	<-p.Done()
	if p.Err() != ErrStopped {
		t.Error(p.Err())
	}
	if _, err := p.Eval(ctx, "x", `7`); err != ErrStopped {
		t.Error(err)
	}
}

func TestStart(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := Start(context.Background(), Options{Version: "1"}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	exe, _ := os.Executable()
	var v *ipc.VersionError
	if _, err := Start(context.Background(), Options{Version: "2", Path: exe}); !errors.As(err, &v) {
		t.Error(err)
	}
	if _, err := Start(context.Background(), Options{Version: "1", Path: "/bin/echo"}); err == nil {
		t.Error("echo is not an engine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := Start(ctx, Options{Version: "1", Path: "/bin/sleep", Args: []string{"60"}}); err == nil {
		t.Error("sleep is not an engine")
	}
}

func TestEnvironment(t *testing.T) {
	got := environment([]string{"HOME=/x", "BOBO_NOTION_TOKEN=secret", "https_proxy=http://p", "NO_PROXY=a", "PATH=/bin", "SSL_CERT_FILE=/c"})
	if want := []string{"https_proxy=http://p", "NO_PROXY=a", "SSL_CERT_FILE=/c"}; !slices.Equal(got, want) {
		t.Error(got)
	}
}

// members lists the running processes of a group. Zombies do not count, since
// the first process of a container may never collect them.
func members(t *testing.T, group int) (pids []int) {
	t.Helper()
	add := func(pid, pgid int, state string) {
		if pgid == group && !strings.HasPrefix(state, "Z") {
			pids = append(pids, pid)
		}
	}
	if runtime.GOOS == "linux" {
		files, _ := filepath.Glob("/proc/[0-9]*/stat")
		for _, f := range files {
			b, _ := os.ReadFile(f)
			var state string
			var pid, ppid, pgid int
			fmt.Sscan(string(b), &pid)
			fmt.Sscan(string(b[strings.LastIndex(string(b), ")")+1:]), &state, &ppid, &pgid)
			add(pid, pgid, state)
		}
		return pids
	}
	out, err := exec.Command("ps", "-A", "-o", "pid=,pgid=,stat=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		var pid, pgid int
		var state string
		fmt.Sscan(line, &pid, &pgid, &state)
		add(pid, pgid, state)
	}
	return pids
}

func waitGone(t *testing.T, group int) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		left := members(t, group)
		if len(left) == 0 {
			return
		}
		if time.Since(start) > 30*time.Second {
			unix.Kill(-group, unix.SIGKILL)
			t.Fatalf("orphans: %v", left)
		}
	}
}

// TestStubborn kills the engine while a content process ignores that.
func TestStubborn(t *testing.T) {
	e := start(t, Options{Args: []string{"stubborn-broker"}})
	group := e.cmd.Process.Pid
	for start := time.Now(); len(members(t, group)) < 2; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("no content process")
		}
	}
	time.Sleep(100 * time.Millisecond)
	e.cmd.Process.Kill()
	<-e.Done()
	waitGone(t, group)
}

// TestKilledBobo kills bobo. The engine and its pages must follow.
func TestKilledBobo(t *testing.T) {
	_, bare := startAny(t)
	exe, _ := os.Executable()
	args := []string{"bobo"}
	if bare {
		args = append(args, "-allow-no-sandbox")
	}
	cmd := exec.Command(exe, args...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	var pid int
	if _, err := fmt.Sscan(line, &pid); err != nil {
		t.Fatal(line)
	}
	cmd.Process.Kill()
	cmd.Wait()
	waitGone(t, pid) // the engine and its content processes are one group
}

// TestImports keeps the engine out of bobo.
func TestImports(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	for _, pkg := range []string{"github.com/AriT93/bobo/internal/engineproc", "github.com/AriT93/bobo/cmd/bobo"} {
		out, err := exec.Command(gobin, "list", "-deps", pkg).Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, dep := range strings.Fields(string(out)) {
			for _, bad := range []string{"github.com/AriT93/bobo/engine/web", "github.com/AriT93/bobo/engine/dom", "github.com/AriT93/bobo/engine/layout", "github.com/AriT93/bobo/engine/js", "github.com/AriT93/bobo/engine/wasm", "github.com/AriT93/bobo/engine/content",
				"github.com/AriT93/bobo/engine/broker", "github.com/AriT93/bobo/engine/sandbox", "modernc.org/libquickjs", "github.com/tetratelabs/wazero"} {
				if dep == bad {
					t.Errorf("%s imports %s", pkg, dep)
				}
			}
		}
	}
}
