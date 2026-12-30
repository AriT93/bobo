package browser

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/opclock"
)

func TestSnapshotContextKeepsClockAcrossPopup(t *testing.T) {
	op, cancel := context.WithCancelCause(t.Context())
	defer cancel(context.Canceled)
	clock := opclock.New(150*time.Millisecond, func() { cancel(context.DeadlineExceeded) })
	defer clock.Stop()
	opener := &Browser{tab: t.Context()}
	popup := &Browser{tab: t.Context()}
	first, doneFirst := opener.snapshotContext(op, clock)
	if opener.auth.clock != clock || first.Err() != nil {
		t.Fatal("opener did not use the shared clock")
	}
	clock.Pause()
	doneFirst()
	second, doneSecond := popup.snapshotContext(op, clock)
	defer doneSecond()
	if popup.auth.clock != clock || second.Err() != nil {
		t.Fatal("popup started without the shared clock")
	}
	time.Sleep(200 * time.Millisecond)
	if second.Err() != nil {
		t.Fatal("popup clock did not stay paused for the sign-in prompt")
	}
	clock.Resume()
	select {
	case <-second.Done():
		if !errors.Is(context.Cause(second), context.DeadlineExceeded) {
			t.Fatalf("popup ended with %v", context.Cause(second))
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("popup retry restarted or lost the operation clock")
	}
}
