package boboengine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engineproc"
)

// view is a page that operations can work with.
type view struct {
	page   *engineproc.Page
	static *engine.Page
	token  string
	last   string
}

// popups is about the popup of a session. The lock is held for a moment only, so
// that the UI may ask while an operation runs.
type popups struct {
	mu     sync.Mutex
	open   bool
	hidden bool // the user went back to the opener
	turned chan struct{}
}

func (s *Session) HasPopup() bool {
	s.pop.mu.Lock()
	defer s.pop.mu.Unlock()
	return s.pop.open
}

func (s *Session) InPopup() bool {
	s.pop.mu.Lock()
	defer s.pop.mu.Unlock()
	return s.pop.open && !s.pop.hidden
}

func (s *Session) TogglePopup() bool {
	s.pop.mu.Lock()
	defer s.pop.mu.Unlock()
	if !s.pop.open {
		return false
	}
	s.pop.hidden = !s.pop.hidden
	s.pop.turn()
	return !s.pop.hidden
}

func (s *Session) SetTabID(id uint64) { s.eventTab.Store(id) }

// turn wakes WaitChange. It needs the lock.
func (o *popups) turn() {
	if o.turned != nil {
		close(o.turned)
		o.turned = nil
	}
}

func (o *popups) turns() <-chan struct{} {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.turned == nil {
		o.turned = make(chan struct{})
	}
	return o.turned
}

func (o *popups) set(open bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.open, o.hidden = open, false
	o.turn()
}

func (s *Session) emit(kind engine.EventKind, address string) {
	if s.opts.OnEvent != nil {
		s.opts.OnEvent(engine.Event{Kind: kind, URL: address, TabID: s.eventTab.Load(), Session: s})
	}
}

// face puts the page that operations go to in place: the popup unless it is
// hidden. This and the rest need the lock of the session.
func (s *Session) face(popup bool) {
	if s.inPopup != popup {
		now := view{s.page, s.static, s.token, s.last}
		s.page, s.static, s.token, s.last = s.other.page, s.other.static, s.other.token, s.other.last
		s.other, s.inPopup = now, popup
	}
}

func (s *Session) closePopup() {
	if !s.HasPopup() {
		return
	}
	s.face(false)
	if s.other.page != nil {
		s.disown(s.other.page)
		s.other.page.Close(context.Background())
	}
	s.other = view{}
	s.pop.set(false)
}

// openPopup goes on in a popup that the page opened.
func (s *Session) openPopup(ctx context.Context, id uint64) error {
	s.closePopup()
	s.private.Store(true)
	p, err := s.proc.OpenPage(ctx, ipc.PageOpenParams{Popup: id, Tab: s.id}, nil)
	if err != nil {
		return err
	}
	if p.Static {
		p.Close(context.Background())
		return errors.New("a popup with a document that is not a page")
	}
	s.own(p)
	s.other, s.inPopup = view{page: p}, false
	s.pop.set(true)
	s.face(true)
	s.emit(engine.EventPopupOpened, p.URL)
	return nil
}

// pending gives the next navigation of the page. Before that it goes on to a
// popup that has opened, or back from one that has closed.
func (s *Session) pending(ctx context.Context) (n ipc.PageNavigation, err error) {
	for {
		if s.page == nil && !s.inPopup {
			return n, nil
		}
		closed := s.page == nil
		if !closed {
			n, err = s.page.Pending(ctx)
			closed = s.inPopup && (n.Closing || s.page.Err() != nil)
		}
		switch {
		case closed:
			s.closePopup()
			s.emit(engine.EventPopupClosed, "")
			if err := s.afterPopup(ctx); err != nil {
				return n, err
			}
		case err == nil && n.Popup != 0 && !s.inPopup:
			if err := s.openPopup(ctx, n.Popup); err != nil && ctx.Err() != nil {
				return n, err
			}
		default:
			return n, err
		}
	}
}

// afterPopup gives the opener a moment, as it mostly goes on when the popup
// closes.
func (s *Session) afterPopup(ctx context.Context) error {
	if s.page == nil {
		return nil
	}
	select {
	case <-s.page.Changed():
	case <-s.page.Done():
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(600 * time.Millisecond):
	}
	return nil
}

// shown repeats f until no popup came or went meanwhile.
func (s *Session) shown(ctx context.Context, f func(ipc.PageNavigation) (*engine.Page, error)) (*engine.Page, error) {
	for range 10 {
		n, err := s.pending(ctx)
		if err != nil {
			return nil, err
		}
		doc, err := f(n)
		if ctx.Err() != nil {
			return doc, err
		}
		if s.page == nil {
			if !s.inPopup {
				return doc, err
			}
			continue
		}
		m, e := s.page.Pending(ctx)
		if s.inPopup && (m.Closing || s.page.Err() != nil) || e == nil && m.Popup != 0 && !s.inPopup {
			continue
		}
		return doc, err
	}
	return nil, errors.New("popups came and went without end")
}

// own lets the events of a page find the session.
func (s *Session) own(p *engineproc.Page) {
	s.shared.mu.Lock()
	defer s.shared.mu.Unlock()
	s.owners[p] = s
}

func (s *Session) disown(p *engineproc.Page) {
	s.shared.mu.Lock()
	defer s.shared.mu.Unlock()
	delete(s.owners, p)
}

// popup hears that a page opened a popup, or that one closes.
func (sh *shared) popup(p *engineproc.Page, ignored string) {
	sh.mu.Lock()
	s := sh.owners[p]
	sh.mu.Unlock()
	if s == nil {
		return
	}
	go func() {
		if ignored != "" {
			s.emit(engine.EventPopupIgnored, ignored)
			return
		}
		ctx, end := s.operation(context.Background(), 30*time.Second)
		defer end()
		if s.ctx.Err() == nil && (s.page == p || s.other.page == p) {
			hidden := s.page != p
			if hidden {
				s.face(!s.inPopup)
			}
			s.pending(ctx)
			if hidden && s.HasPopup() {
				s.face(s.InPopup())
			}
		}
	}()
}
