package cli

import "github.com/AriT93/bobo/internal/engine"

// lazyBrowser opens the dump's browser on first use, so a dump of local
// Markdown or Org files never starts the engine. An open error is kept and
// returned on every later use.
type lazyBrowser struct {
	open func() (engine.Session, error)
	b    engine.Session
	err  error
	done bool
}

func (l *lazyBrowser) get() (engine.Session, error) {
	if !l.done {
		l.done = true
		if l.b, l.err = l.open(); l.err != nil {
			l.b = nil // it may hold a typed nil
		}
	}
	return l.b, l.err
}

func (l *lazyBrowser) Close() {
	if l.b != nil {
		l.b.Close()
	}
}
