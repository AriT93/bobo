//go:build unix

package warm

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// shortDir returns a socket directory path short enough for sun_path.
func shortDir(t *testing.T) string {
	t.Helper()
	rt, err := os.MkdirTemp("/tmp", "wm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(rt) })
	t.Setenv("XDG_RUNTIME_DIR", rt)
	d, _ := Dir()
	return d
}

func echo(_ context.Context, r Request) Response {
	return Response{Stdout: []byte(strings.Join(r.URLs, ",")), ExitCode: 0}
}

type daemon struct {
	cancel context.CancelFunc
	done   chan struct{} // closed when Serve returns
	err    error
}

func start(t *testing.T, cfg Config) *daemon {
	t.Helper()
	if cfg.Handler == nil {
		cfg.Handler = echo
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &daemon{cancel: cancel, done: make(chan struct{})}
	go func() { d.err = Serve(ctx, cfg); close(d.done) }()
	t.Cleanup(func() { cancel(); <-d.done })
	for i := 0; i < 200; i++ {
		select {
		case <-d.done:
			return d
		default:
		}
		if c, err := net.Dial("unix", SocketPath(cfg.Dir)); err == nil {
			c.Close()
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("daemon did not come up")
	return d
}

func TestRoundTrip(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	resp, err := Do(Request{URLs: []string{"a", "b"}})
	if err != nil || string(resp.Stdout) != "a,b" {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestNoDaemon(t *testing.T) {
	shortDir(t)
	if _, err := Do(Request{URLs: []string{"a"}}); !errors.Is(err, ErrNoDaemon) {
		t.Fatalf("got %v", err)
	}
}

func TestSocketAndDirModes(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	di, err := os.Stat(dir)
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v %v", di, err)
	}
	si, err := os.Stat(SocketPath(dir))
	if err != nil || si.Mode().Perm() != 0o600 || si.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket mode %v %v", si, err)
	}
}

func TestServeRefusesLooseDir(t *testing.T) {
	dir := shortDir(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o755)
	err := Serve(context.Background(), Config{Dir: dir, Handler: echo})
	if err == nil || !strings.Contains(err.Error(), "not private") {
		t.Fatalf("got %v", err)
	}
}

func TestClientRefusesLooseDirAndSocket(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	os.Chmod(SocketPath(dir), 0o666)
	if _, err := Do(Request{URLs: []string{"a"}}); !errors.Is(err, ErrNoDaemon) {
		t.Fatalf("loose socket: %v", err)
	}
	os.Chmod(SocketPath(dir), 0o600)
	os.Chmod(dir, 0o755)
	if _, err := Do(Request{URLs: []string{"a"}}); !errors.Is(err, ErrNoDaemon) {
		t.Fatalf("loose dir: %v", err)
	}
	os.Chmod(dir, 0o700)
}

// The server must hang up on a peer whose UID is not the allowed one,
// without running the handler. The check reads the real peer credentials
// from the kernel (SO_PEERCRED / LOCAL_PEERCRED).
func TestPeerUIDMismatchRefused(t *testing.T) {
	dir := shortDir(t)
	other := uint32(os.Geteuid()) + 1
	called := make(chan struct{}, 1)
	start(t, Config{Dir: dir, AllowUID: &other, Handler: func(ctx context.Context, r Request) Response {
		called <- struct{}{}
		return Response{}
	}})
	_, err := Do(Request{URLs: []string{"a"}})
	if err == nil {
		t.Fatal("request from a different UID was served")
	}
	select {
	case <-called:
		t.Fatal("handler ran for a different UID")
	default:
	}
}

func TestPeerUIDMatches(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	c, err := net.Dial("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	uid, err := peerUID(c.(*net.UnixConn))
	if err != nil {
		t.Skipf("no peer credentials on this OS: %v", err)
	}
	if uid != uint32(os.Geteuid()) {
		t.Fatalf("peer uid %d, want %d", uid, os.Geteuid())
	}
}

func TestOversizeRequestRejected(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	c, err := net.Dial("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	big, _ := json.Marshal(Request{URLs: []string{strings.Repeat("x", MaxRequest)}, ProtocolVer: ProtocolVersion})
	go c.Write(big)
	var resp Response
	if err := json.NewDecoder(c).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.ExitCode != 2 || !strings.Contains(resp.Error, "bad request") {
		t.Fatalf("got %+v", resp)
	}
	// And the client refuses to send one.
	if _, err := Do(Request{URLs: []string{strings.Repeat("x", MaxRequest)}}); err == nil || errors.Is(err, ErrNoDaemon) {
		t.Fatalf("client sent oversize request: %v", err)
	}
}

func TestUnknownFieldAndVersionRejected(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	for _, body := range []string{`{"urls":["a"],"v":1,"extra":1}`, `{"urls":["a"],"v":99}`, `not json`} {
		c, err := net.Dial("unix", SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte(body))
		var resp Response
		if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 2 {
			t.Fatalf("%s: %v %+v", body, err, resp)
		}
		c.Close()
	}
}

func TestIdleExit(t *testing.T) {
	dir := shortDir(t)
	d := start(t, Config{Dir: dir, Idle: 150 * time.Millisecond})
	select {
	case <-d.done:
		if d.err != nil {
			t.Fatal(d.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon still running after idle timeout")
	}
	if _, err := os.Stat(SocketPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("socket left behind: %v", err)
	}
}

func TestIdleTimerRestartsAfterRequestAndWaitsForBusy(t *testing.T) {
	dir := shortDir(t)
	release := make(chan struct{})
	d := start(t, Config{Dir: dir, Idle: 200 * time.Millisecond, Handler: func(ctx context.Context, r Request) Response {
		<-release
		return Response{Stdout: []byte("done")}
	}})
	res := make(chan *Response, 1)
	go func() { r, _ := Do(Request{URLs: []string{"a"}}); res <- r }()
	time.Sleep(600 * time.Millisecond) // well past the idle time, request in flight
	select {
	case <-d.done:
		t.Fatal("daemon exited with a request in flight")
	default:
	}
	close(release)
	if r := <-res; r == nil || string(r.Stdout) != "done" {
		t.Fatalf("got %+v", r)
	}
	select {
	case <-d.done:
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not exit after going idle")
	}
}

func TestStaleSocketReplaced(t *testing.T) {
	dir := shortDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Leave a socket file behind with nobody listening.
	l, err := net.Listen("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	if _, err := os.Stat(SocketPath(dir)); err != nil {
		t.Fatal("setup: no stale socket")
	}
	start(t, Config{Dir: dir})
	resp, err := Do(Request{URLs: []string{"fresh"}})
	if err != nil || string(resp.Stdout) != "fresh" {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestSecondDaemonRefused(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	err := Serve(context.Background(), Config{Dir: dir, Handler: echo})
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("got %v", err)
	}
	// The first daemon still answers.
	if _, err := Do(Request{URLs: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
}

// The daemon accepts every protocol version up to 4. The client sends
// version 1 for a request without archive or cache fields, else 4.
func TestProtocolVersions(t *testing.T) {
	dir := shortDir(t)
	seen := make(chan int, 16)
	start(t, Config{Dir: dir, Handler: func(_ context.Context, r Request) Response {
		seen <- r.ProtocolVer
		return Response{}
	}})
	for v := 1; v <= 4; v++ {
		c, err := net.Dial("unix", SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(Request{URLs: []string{"a"}, MaxAge: time.Minute, CacheDir: "/c", CacheMaxBytes: 1, ProtocolVer: v})
		c.Write(b)
		var resp Response
		if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 0 {
			t.Fatalf("v%d: %v %+v", v, err, resp)
		}
		c.Close()
		<-seen
	}
	var got []int
	for _, req := range []Request{{URLs: []string{"a"}}, {URLs: []string{"a"}, Archive: "off"}, {URLs: []string{"a"}, Offline: true}, {URLs: []string{"a"}, CacheDir: "/c", CacheMaxBytes: 1}} {
		if _, err := Do(req); err != nil {
			t.Fatal(err)
		}
		got = append(got, <-seen)
	}
	if want := []int{1, 1, 4, 4}; len(got) != len(want) || got[0] != 1 || got[1] != 1 || got[2] != 4 || got[3] != 4 {
		t.Fatalf("versions sent = %v, want %v", got, want)
	}
	if ProtocolVersion != 4 {
		t.Fatalf("ProtocolVersion = %d", ProtocolVersion)
	}
}

// Cache fields follow main's fields in the JSON encoding.
func TestRequestFieldOrder(t *testing.T) {
	b, _ := json.Marshal(Request{URLs: []string{"a"}, Archive: "auto", Markdown: true, MaxChars: 1, Offset: 1,
		MaxAge: 1, Offline: true, CacheDir: "/c", CacheMaxBytes: 1, ProtocolVer: 4})
	s := string(b)
	order := []string{`"archive"`, `"markdown"`, `"max_chars"`, `"offset"`, `"allow_heavy"`, `"max_age"`, `"offline"`, `"cache_dir"`, `"cache_max_bytes"`, `"v"`}
	last := -1
	for _, k := range order {
		i := strings.Index(s, k)
		if i <= last {
			t.Fatalf("%s out of order in %s", k, s)
		}
		last = i
	}
}
