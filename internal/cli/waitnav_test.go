package cli

import (
	"context"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/siterules"
)

// movedSession is a page that has gone on since it was captured.
type movedSession struct {
	engine.Session
	engine.Waiter
	url    string
	waited bool
}

func (s *movedSession) CurrentURL(context.Context) (string, error) { return s.url, nil }
func (s *movedSession) WaitNavigation(context.Context, time.Duration) (engine.Change, error) {
	s.waited = true
	return engine.Navigated, nil
}
func (s *movedSession) Snapshot(context.Context, time.Duration, time.Duration) (*engine.Page, error) {
	return &engine.Page{URL: s.url, HTML: "<p>done"}, nil
}
func (s *movedSession) Capture(ctx context.Context, settle time.Duration) (*engine.Page, error) {
	return s.Snapshot(ctx, 0, settle)
}

func TestWaitnavAfterEarlyNavigation(t *testing.T) {
	for url, waits := range map[string]bool{"https://a.example/done": false, "https://a.example/push#x": true} {
		s := &movedSession{url: url}
		p, err := runActions(t.Context(), s, &engine.Page{URL: "https://a.example/push", HTML: "<p>push"},
			[]doAction{{verb: "waitnav", dur: time.Second}}, 80, time.Second, 0, time.Second, siterules.Rule{}, &dumpAuth{})
		if err != nil || p.URL != url || s.waited != waits {
			t.Errorf("%s: %+v, %v, waited %v", url, p, err, s.waited)
		}
	}
}
