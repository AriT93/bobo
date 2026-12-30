package firefox

import (
	"context"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
)

func (t *tab) WaitNavigation(ctx context.Context, timeout time.Duration) (engine.Change, error) {
	run, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	change, err := t.WaitChange(run, time.Now().Add(100*365*24*time.Hour))
	if err != nil && ctx.Err() == nil && run.Err() != nil {
		return 0, &engine.NavWaitError{Timeout: timeout}
	}
	return change, err
}

func (t *tab) WaitChange(ctx context.Context, textAfter time.Time) (engine.Change, error) {
	t.host.mu.Lock()
	a := t.active()
	generation := a.generation
	address := a.url
	t.host.mu.Unlock()
	var base string
	_ = a.waitProbe(ctx, &base)
	for {
		t.host.mu.Lock()
		switched := a != t.active() || a.closed
		navigated := generation != a.generation
		loading := a.loading
		route := a.url
		changed, active := a.changed, t.changed
		t.host.mu.Unlock()
		if switched {
			return engine.TabChanged, nil
		}
		if navigated && !loading {
			return engine.Navigated, nil
		}
		if !loading && route != address {
			return engine.ClientNavigated, nil
		}
		if !loading {
			var current string
			if err := a.waitProbe(ctx, &current); err == nil {
				if base == "" {
					base = current
				}
				before := strings.SplitN(base, "\n", 3)
				after := strings.SplitN(current, "\n", 3)
				if len(before) == 3 && len(after) == 3 {
					if before[1] != after[1] {
						return engine.Navigated, nil
					}
					if before[0] != after[0] {
						return engine.ClientNavigated, nil
					}
					if before[2] != after[2] && !time.Now().Before(textAfter) {
						return engine.TextChanged, nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-t.ctx.Done():
			return 0, context.Canceled
		case <-changed:
		case <-active:
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (t *tab) waitProbe(ctx context.Context, result *string) error {
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return t.value(probe, pagejs.RouteAndText, result)
}
