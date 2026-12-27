//go:build unix

package warm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// Config configures Serve.
type Config struct {
	// Dir is the socket directory, normally from Dir.
	Dir string
	// Idle is how long to wait with no request in flight before Serve
	// returns. Zero or negative means DefaultIdle.
	Idle    time.Duration
	Handler Handler
	// Engine is the engine behind Handler. Requests for another one are
	// refused. Empty means engine.Default.
	Engine string
	// Ready, if set, is called with the socket path once Serve listens.
	// It is not called when another daemon is running.
	Ready func(path string)
	// AllowUID is the only peer UID served. Nil means this process's
	// effective UID. Tests set it to prove other UIDs are refused.
	AllowUID *uint32
	// MaxConcurrent bounds requests in flight; 0 means 4.
	MaxConcurrent int
	// ReadTimeout bounds reading one request; 0 means 10 s.
	ReadTimeout time.Duration
}

// prepareDir creates dir with mode 0700 if needed and checks that it is a
// real directory owned by this user with no group or other access.
func prepareDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return checkDir(dir)
}

// checkDir verifies dir is a private directory of this user.
func checkDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errInsecure(dir, "not a directory")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return errInsecure(dir, "not owned by you")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return errInsecure(dir, fmt.Sprintf("mode %o, want 700", fi.Mode().Perm()))
	}
	return nil
}

// Serve listens on the socket in cfg.Dir and runs requests until ctx ends
// or the idle timeout passes with nothing in flight. It refuses to start
// when another daemon holds the directory, and replaces a stale socket.
func Serve(ctx context.Context, cfg Config) error {
	if cfg.Handler == nil {
		return errors.New("warm: no handler")
	}
	path := SocketPath(cfg.Dir)
	// Filesystem socket addresses reserve one byte for the terminating NUL.
	limit := len(syscall.RawSockaddrUnix{}.Path) - 1
	if len(path) > limit {
		return fmt.Errorf("unix socket path too long (%d bytes, limit %d): %q", len(path), limit, path)
	}
	idle := cfg.Idle
	if idle <= 0 {
		idle = DefaultIdle
	}
	maxc := cfg.MaxConcurrent
	if maxc <= 0 {
		maxc = 4
	}
	readTO := cfg.ReadTimeout
	if readTO <= 0 {
		readTO = 10 * time.Second
	}
	want := uint32(os.Geteuid())
	if cfg.AllowUID != nil {
		want = *cfg.AllowUID
	}
	if err := prepareDir(cfg.Dir); err != nil {
		return err
	}
	// The lock makes the daemon a singleton. The kernel drops it if we die.
	lock, err := os.OpenFile(filepath.Join(cfg.Dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("a bobo daemon is already running")
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return errors.New("a bobo daemon is already running")
	}
	// Nothing answers: a socket file left behind is stale.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	// The directory is 0700, so nobody else could reach the socket in the
	// instant before this chmod.
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return err
	}
	if cfg.Ready != nil {
		cfg.Ready(path)
	}

	var (
		mu                 sync.Mutex
		inflight           int
		wg                 sync.WaitGroup
		timer              = time.NewTimer(idle)
		sem                = make(chan struct{}, maxc)
		reqCtx, cancelReqs = context.WithCancel(ctx)
	)
	defer cancelReqs()
	defer timer.Stop()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-timer.C:
				mu.Lock()
				busy := inflight > 0
				if busy {
					timer.Reset(idle)
				}
				mu.Unlock()
				if !busy {
					ln.Close()
					return
				}
			case <-ctx.Done():
				ln.Close()
				return
			case <-done:
				return
			}
		}
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			break
		}
		uc, ok := conn.(*net.UnixConn)
		if !ok {
			conn.Close()
			continue
		}
		mu.Lock()
		inflight++
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				mu.Lock()
				inflight--
				timer.Reset(idle)
				mu.Unlock()
			}()
			serveConn(reqCtx, uc, want, readTO, sem, cfg.Engine, cfg.Handler)
		}()
	}
	close(done)
	cancelReqs()
	wg.Wait()
	return nil
}

func serveConn(ctx context.Context, c *net.UnixConn, want uint32, readTO time.Duration, sem chan struct{}, engineName string, h Handler) {
	defer c.Close()
	// Refuse other users before reading a byte. If the OS cannot tell, the
	// directory and socket modes are the guard.
	if uid, err := peerUID(c); err == nil && uid != want {
		return
	}
	var resp Response
	req, err := readRequest(c, readTO)
	if err == nil {
		err = req.checkEngine(engineName)
	}
	if err != nil {
		resp = Response{ExitCode: 2, Error: err.Error()}
	} else {
		select {
		case sem <- struct{}{}:
			func() {
				defer func() { <-sem }()
				defer func() {
					if r := recover(); r != nil {
						resp = Response{ExitCode: 3, Error: fmt.Sprintf("daemon panic: %v", r)}
					}
				}()
				resp = h(ctx, req)
			}()
		case <-ctx.Done():
			return
		}
	}
	c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	_ = json.NewEncoder(c).Encode(resp)
}

func readRequest(c net.Conn, timeout time.Duration) (Request, error) {
	var req Request
	c.SetReadDeadline(time.Now().Add(timeout))
	dec := json.NewDecoder(io.LimitReader(c, MaxRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, fmt.Errorf("bad request (limit %d bytes): %v", MaxRequest, err)
	}
	c.SetReadDeadline(time.Time{})
	if req.ProtocolVer < 1 || req.ProtocolVer > ProtocolVersion || (req.Site != nil && req.ProtocolVer < 4) ||
		(req.usesCache() && req.ProtocolVer < 5) || ((req.Controls || req.Do != "") && req.ProtocolVer < 7) ||
		(req.ReleaseProfile && req.ProtocolVer < 8) ||
		(req.usesSignIn() && req.ProtocolVer < 9) || (req.usesAuth() && req.ProtocolVer < 10) ||
		(req.Engine != "" && req.ProtocolVer < 11) {
		return req, fmt.Errorf("protocol version %d, daemon speaks %d", req.ProtocolVer, ProtocolVersion)
	}
	return req, nil
}

// Do sends req to the daemon. It returns ErrNoDaemon when none is usable,
// and the caller then runs the dump itself. Credentials are only sent after
// the daemon's directory, socket and process owner check out as this user.
func Do(req Request) (*Response, error) {
	dir, err := Dir()
	if err != nil {
		return nil, ErrNoDaemon
	}
	if checkDir(dir) != nil {
		return nil, ErrNoDaemon
	}
	path := SocketPath(dir)
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm()&0o077 != 0 {
		return nil, ErrNoDaemon
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return nil, ErrNoDaemon
	}
	conn, err := net.DialTimeout("unix", path, 500*time.Millisecond)
	if err != nil {
		return nil, ErrNoDaemon
	}
	defer conn.Close()
	uc := conn.(*net.UnixConn)
	if uid, err := peerUID(uc); err == nil && uid != uint32(os.Geteuid()) {
		return nil, ErrNoDaemon
	}
	if req.Archive == "off" {
		req.Archive = ""
	}
	if req.Engine == engine.Default {
		req.Engine = "" // keeps the older protocol for an older daemon
	}
	switch {
	case req.ReleaseProfile:
		req.ProtocolVer = 8
		// A release check should not delay an interactive login if the
		// daemon is busy or from an older install.
		conn.SetDeadline(time.Now().Add(time.Second))
	case req.usesSignIn():
		req.ProtocolVer = 9
	case req.Controls || req.Do != "":
		req.ProtocolVer = 7
	case req.PDFLayout || req.Pages != nil || req.PDFToText != nil:
		req.ProtocolVer = 6
	case req.usesCache():
		req.ProtocolVer = 5
	case req.Site != nil || req.HTML:
		req.ProtocolVer = 4
	case req.Archive != "":
		req.ProtocolVer = 2
	default:
		req.ProtocolVer = 1
	}
	if req.usesAuth() {
		// Raise any version above: an older daemon must refuse the request
		// rather than apply its looser credential rules.
		req.ProtocolVer = 10
	}
	if req.Engine != "" {
		req.ProtocolVer = 11
	}
	b, err := json.Marshal(req)
	if err != nil || len(b) > MaxRequest {
		return nil, fmt.Errorf("request too large for the daemon (limit %d bytes)", MaxRequest)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return nil, ErrNoDaemon
	}
	var resp Response
	if err := json.NewDecoder(io.LimitReader(conn, MaxResponse)).Decode(&resp); err != nil {
		// Nothing was written to the caller's stdout yet, so a private
		// browser can safely redo the dump.
		return nil, ErrNoDaemon
	}
	if resp.ExitCode == 2 && (strings.HasPrefix(resp.Error, "protocol version ") ||
		strings.Contains(resp.Error, "json: unknown field ")) {
		// A daemon from an older install cannot produce the current dump.
		return nil, ErrNoDaemon
	}
	return &resp, nil
}
