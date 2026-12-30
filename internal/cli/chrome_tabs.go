package cli

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/ui"
)

// chromeTabOptions are the settings of the run without what belongs to its
// engine: the profile, the user agent, sign-ins and the binary. -chrome names
// the binary of the chosen engine; the bobo engine keeps it for sign-ins, so
// there it is a browser, though it can be Firefox.
func chromeTabOptions(o engine.Options) engine.Options {
	o.ProfileDir, o.UserAgent, o.ExecPath = "", "", o.LoginBrowser
	o.Auth, o.AuthBlocked = nil, nil
	if strings.Contains(strings.ToLower(filepath.Base(o.ExecPath)), "firefox") {
		o.ExecPath = ""
	}
	return o
}

// chromeTabs owns one disposable Chrome process for interactive handoffs.
// Each tab gets a fresh browser context, so no source-engine state is copied.
type chromeTabs struct {
	mu     sync.Mutex
	opts   engine.Options
	host   *browser.Host
	count  int
	closed bool
}

func (o *chromeTabs) Open(id uint64, timeout, settle time.Duration) (ui.Loader, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return nil, errors.New("Chrome is shut down")
	}
	if o.host == nil {
		if o.opts.ExecPath == "" {
			o.opts.ExecPath = browser.FindChrome()
		}
		if o.opts.ExecPath == "" {
			return nil, errors.New("no Chrome or Chromium found; use -chrome or install one")
		}
		if _, err := exec.LookPath(o.opts.ExecPath); err != nil {
			return nil, err
		}
		host, err := browser.NewHost(o.opts)
		if err != nil {
			return nil, err
		}
		o.host = host
	}
	opts := o.opts
	opts.TabID = id
	session, err := o.host.NewSession(opts)
	if err != nil {
		if o.count == 0 {
			o.host.Close()
			o.host = nil
		}
		return nil, err
	}
	o.count++
	return ui.SessionLoader{S: &managedChromeSession{Browser: session.(*browser.Browser), owner: o}, Timeout: timeout, Settle: settle}, nil
}

func (o *chromeTabs) Close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	if o.host != nil {
		o.host.Close()
		o.host = nil
	}
}

type managedChromeSession struct {
	*browser.Browser
	owner *chromeTabs
	once  sync.Once
}

func (s *managedChromeSession) Close() {
	s.once.Do(func() {
		s.Browser.Close()
		s.owner.mu.Lock()
		defer s.owner.mu.Unlock()
		s.owner.count--
		if s.owner.count == 0 && s.owner.host != nil {
			s.owner.host.Close()
			s.owner.host = nil
		}
	})
}
