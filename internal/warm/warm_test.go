//go:build unix

package warm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
	ready := make(chan struct{})
	onReady := cfg.Ready
	cfg.Ready = func(path string) {
		if onReady != nil {
			onReady(path)
		}
		close(ready)
	}
	go func() { d.err = Serve(ctx, cfg); close(d.done) }()
	t.Cleanup(func() { cancel(); <-d.done })
	select {
	case <-ready:
		return d
	case <-d.done:
		t.Fatalf("daemon exited before ready: %v", d.err)
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not become ready")
	}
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
	for range 10 {
		_, err = Do(Request{URLs: []string{strings.Repeat("x", MaxRequest)}})
		if !errors.Is(err, ErrNoDaemon) {
			break // else a busy machine took too long to connect
		}
	}
	if err == nil || errors.Is(err, ErrNoDaemon) {
		t.Fatalf("client sent oversize request: %v", err)
	}
}

func TestUnknownFieldAndVersionRejected(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	for _, body := range []string{`{"urls":["a"],"v":1,"extra":1}`, `{"urls":["a"],"v":99}`, `{"urls":["a"],"v":3,"site":{"rules":[]}}`, `{"release_profile":true,"v":7}`, `not json`} {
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

// The daemon accepts every protocol version up to the current one. The client sends the
// lowest version that fits the request: 1 by default, 2 with an archive
// mode, 4 with site rules or -format html, and 5 with any cache field.
func TestProtocolVersions(t *testing.T) {
	dir := shortDir(t)
	seen := make(chan int, 16)
	start(t, Config{Dir: dir, Handler: func(_ context.Context, r Request) Response {
		seen <- r.ProtocolVer
		return Response{}
	}})
	for v := 1; v <= ProtocolVersion; v++ {
		c, err := net.Dial("unix", SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(Request{URLs: []string{"a"}, ProtocolVer: v})
		c.Write(b)
		var resp Response
		if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 0 {
			t.Fatalf("v%d: %v %+v", v, err, resp)
		}
		c.Close()
		<-seen
	}
	a := []string{"a"}
	pages := "2-2"
	reqs := []Request{
		{URLs: a},
		{URLs: a, Archive: "off"},
		{URLs: a, Archive: "auto"},
		{URLs: a, HTML: true},
		{URLs: a, Site: &SiteOptions{}},
		{URLs: a, Offline: true},
		{URLs: a, CacheDir: "/c", CacheMaxBytes: 1},
		{URLs: a, HTML: true, MaxAge: time.Minute},
		{URLs: a, Pages: &pages},
		{URLs: a, PDFLayout: true, Offline: true},
		{URLs: a, Controls: true},
		{URLs: a, Do: "click 1", Pages: &pages},
		{ReleaseProfile: true},
		{URLs: a, Do: "waitnav", WaitLogin: time.Minute},
		{URLs: a, LocalAccess: []string{"https://*.okta.com"}},
		{URLs: a, AuthUser: &pages},
		{URLs: a, Do: "waitnav", WaitLogin: time.Minute, AuthOrigins: []string{"https://b.example"}},
		{URLs: a, Engine: "chrome"},
	}
	want := []int{1, 1, 2, 4, 4, 5, 5, 5, 6, 6, 7, 7, 8, 9, 9, 10, 10, 1}
	for i, req := range reqs {
		if _, err := Do(req); err != nil {
			t.Fatal(err)
		}
		if got := <-seen; got != want[i] {
			t.Errorf("request %d: version %d, want %d", i, got, want[i])
		}
	}
	if ProtocolVersion != 11 {
		t.Fatalf("ProtocolVersion = %d", ProtocolVersion)
	}
}

// A daemon refuses credentials below protocol 10, so a newer client never
// has an older daemon apply looser Basic auth rules.
func TestAuthFieldsNeedVersion10(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	c, err := net.Dial("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	user := "u"
	b, _ := json.Marshal(Request{URLs: []string{"a"}, AuthUser: &user, ProtocolVer: 9})
	c.Write(append(b, '\n'))
	var resp Response
	if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 2 || !strings.HasPrefix(resp.Error, "protocol version 9") {
		t.Fatalf("v9 with credentials: %v %+v", err, resp)
	}
}

// A daemon refuses cache fields below protocol 5.
func TestCacheFieldsNeedVersion5(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	c, err := net.Dial("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte(`{"urls":["a"],"v":4,"offline":true}`))
	var resp Response
	if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 2 {
		t.Fatalf("%v %+v", err, resp)
	}
}

// A daemon refuses sign-in fields below protocol 8, so an old client's
// request cannot carry them unchecked.
func TestSignInFieldsNeedVersion8(t *testing.T) {
	dir := shortDir(t)
	start(t, Config{Dir: dir})
	for _, body := range []string{
		`{"urls":["a"],"v":7,"do":"waitnav","wait_login":60000000000}`,
		`{"urls":["a"],"v":7,"local_access":["https://*.okta.com"]}`,
	} {
		c, err := net.Dial("unix", SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte(body))
		var resp Response
		if err := json.NewDecoder(c).Decode(&resp); err != nil || resp.ExitCode != 2 {
			t.Errorf("%s: %v %+v", body, err, resp)
		}
		c.Close()
	}
}

// Cache fields follow main's fields, in main's order, in the JSON encoding.
func TestRequestFieldOrder(t *testing.T) {
	b, _ := json.Marshal(Request{URLs: []string{"a"}, Archive: "auto", Markdown: true, HTML: true, MaxChars: 1, Offset: 1,
		Site: &SiteOptions{}, MaxAge: 1, Offline: true, CacheDir: "/c", CacheMaxBytes: 1, ProtocolVer: 5})
	s := string(b)
	order := []string{`"archive"`, `"markdown"`, `"html"`, `"max_chars"`, `"offset"`, `"allow_heavy"`, `"v"`, `"site"`, `"max_age"`, `"offline"`, `"cache_dir"`, `"cache_max_bytes"`}
	last := -1
	for _, k := range order {
		i := strings.Index(s, k)
		if i <= last {
			t.Fatalf("%s out of order in %s", k, s)
		}
		last = i
	}
}

func TestReadyOnlyWhenServing(t *testing.T) {
	dir := shortDir(t)
	ready := make(chan string, 1)
	start(t, Config{Dir: dir, Ready: func(path string) { ready <- path }})
	select {
	case p := <-ready:
		if p != SocketPath(dir) {
			t.Errorf("Ready got %q, want %q", p, SocketPath(dir))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ready was not called")
	}
	called := false
	err := Serve(context.Background(), Config{Dir: dir, Handler: echo, Ready: func(string) { called = true }})
	if err == nil || called {
		t.Fatalf("second daemon: err %v, Ready called %v", err, called)
	}
}

func TestServeSocketPathTooLong(t *testing.T) {
	limit := len(syscall.RawSockaddrUnix{}.Path) - 1
	dir := filepath.Join(shortDir(t), strings.Repeat("é", limit/2))
	err := Serve(context.Background(), Config{
		Dir:     dir,
		Handler: echo,
		Ready:   func(string) { t.Error("daemon announced a socket with an overlong path") },
	})
	if err == nil || !strings.Contains(err.Error(), "socket path too long") ||
		!strings.Contains(err.Error(), fmt.Sprintf("%d bytes, limit %d", len(SocketPath(dir)), limit)) {
		t.Fatalf("expected socket path length error, got %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("invalid socket directory was touched, stat error: %v", err)
	}
}

// A daemon serves only its own engine. Clients see a mismatch as no daemon
// and use a private browser. Requests that name no engine want chrome.
func TestEngineMismatchFallsBack(t *testing.T) {
	for _, tc := range []struct {
		daemon, client string
		served         bool
	}{
		{"", "", true},
		{"chrome", "", true},
		{"", "chrome", true},
		{"other", "other", true},
		{"other", "", false},
		{"other", "chrome", false},
		{"chrome", "other", false},
	} {
		t.Run(tc.daemon+"/"+tc.client, func(t *testing.T) {
			dir := shortDir(t)
			calls := 0
			start(t, Config{Dir: dir, Engine: tc.daemon, Handler: func(context.Context, Request) Response {
				calls++
				return Response{}
			}})
			_, err := Do(Request{URLs: []string{"a"}, Engine: tc.client})
			if tc.served && (err != nil || calls != 1) {
				t.Fatalf("not served: %v, %d calls", err, calls)
			}
			if !tc.served && (!errors.Is(err, ErrNoDaemon) || calls != 0) {
				t.Fatalf("mismatch reached the handler: %v, %d calls", err, calls)
			}
			// A profile release does not depend on the engine.
			if _, err := Do(Request{ReleaseProfile: true}); err != nil {
				t.Fatalf("release: %v", err)
			}
		})
	}
}
