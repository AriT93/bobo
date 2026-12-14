package cli

import "git.turetzky.org/bobo/bobo/internal/browser"

// lazyBrowser opens the dump's browser on first use, so a dump of local
// Markdown or Org files never starts Chromium. An open error is kept and
// returned on every later use.
type lazyBrowser struct {
	open func() (*browser.Browser, error)
	b    *browser.Browser
	err  error
	done bool
}

func (l *lazyBrowser) get() (*browser.Browser, error) {
	if !l.done {
		l.done = true
		l.b, l.err = l.open()
	}
	return l.b, l.err
}

func (l *lazyBrowser) Close() {
	if l.b != nil {
		l.b.Close()
	}
}
