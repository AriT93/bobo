package js

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// loopPage has setTimeout and friends on a manual clock.
func loopPage(t *testing.T, opt LoopOptions) (*page, *Loop, *ManualClock) {
	t.Helper()
	p := newPage(t, Options{})
	clock := NewManualClock(time.Unix(1000, 0))
	opt.Clock = clock
	l := NewLoop(p.Runtime, opt)
	set := func(repeat bool) func(*Call) (Value, error) {
		return func(c *Call) (Value, error) {
			ref, err := c.Realm.Runtime().NewRef(nil, c.Arg(0))
			if err != nil {
				return Value{}, err
			}
			ms, _ := c.Arg(1).Float()
			rl := c.Realm
			id, err := l.SetTimer(time.Duration(ms)*time.Millisecond, repeat, func() error {
				f, _ := ref.Value()
				_, err := rl.Call(f, Undefined)
				return err
			})
			return Int(int32(id)), err
		}
	}
	do(t, p.Runtime, func() error {
		p.global("setTimeout", set(false))
		p.global("setInterval", set(true))
		return p.global("clearTimeout", func(c *Call) (Value, error) {
			id, _ := c.Arg(0).Float()
			l.ClearTimer(TimerID(id))
			return Value{}, nil
		})
	})
	return p, l, clock
}

func drain(t *testing.T, l *Loop) {
	t.Helper()
	for {
		if ran, err := l.Step(context.Background()); err != nil {
			t.Fatal(err)
		} else if !ran {
			return
		}
	}
}

func TestLoopOrder(t *testing.T) {
	p, l, clock := loopPage(t, LoopOptions{Prefer: []Source{SourceUser}})
	eval := func(src string) func() error {
		return func() error { _, err := p.rl.Eval("task", src); return err }
	}
	l.Post(SourceDOM, eval("print('a'); Promise.resolve().then(() => print('a micro')); setTimeout(() => print('t0'), 0); setTimeout(() => print('t5'), 5); setTimeout(() => print('t3'), 3)"))
	l.Post(SourceNetwork, eval("print('b')"))
	l.Post(SourceUser, eval("print('user')"))
	l.Post(SourceDOM, eval("throw new Error('uncaught')"))
	drain(t, l)
	p.wantOut("user", "a", "a micro", "b", "t0")
	if len(p.err) != 1 || p.err[0].Error() != "Error: uncaught" {
		t.Error("errors", p.err)
	}
	clock.Advance(10 * time.Millisecond)
	drain(t, l)
	p.wantOut("t3", "t5")

	l.Post(SourceDOM, eval("var id = setTimeout(() => print('no'), 1); setTimeout(() => clearTimeout(id), 0); var n = 0, iv = setInterval(() => { print('iv'); if (++n == 2) clearTimeout(iv) }, 7)"))
	for range 10 {
		drain(t, l)
		clock.Advance(7 * time.Millisecond)
	}
	p.wantOut("iv", "iv")
	if len(l.byID) != 0 || len(l.timers) != 0 {
		t.Error("timers left", len(l.byID), len(l.timers))
	}
}

func TestTimerClamp(t *testing.T) {
	p, l, clock := loopPage(t, LoopOptions{})
	start := clock.Now()
	var at []time.Duration
	do(t, p.Runtime, func() error {
		return p.global("tick", func(*Call) (Value, error) {
			at = append(at, clock.Now().Sub(start)/time.Millisecond)
			return Value{}, nil
		})
	})
	l.Post(SourceDOM, func() error {
		_, err := p.rl.Eval("", "function f() { tick(); setTimeout(f, 0) } setTimeout(f, 0)")
		return err
	})
	for range 20 {
		for range 20 { // zero delays run at once
			if _, err := l.Step(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		clock.Advance(time.Millisecond)
	}
	if got := fmt.Sprint(at[:9]); got != "[0s 0s 0s 0s 0s 0s 4ns 8ns 12ns]" {
		t.Error("ticks", got)
	}
}

func TestLoopRender(t *testing.T) {
	var frames []time.Time
	var l *Loop
	_, l, clock := loopPage(t, LoopOptions{Render: func(now time.Time) error {
		frames = append(frames, now)
		if len(frames) < 3 {
			l.RequestRender()
		}
		return nil
	}})
	l.RequestRender()
	l.RequestRender()
	for range 100 {
		drain(t, l)
		clock.Advance(time.Millisecond)
	}
	if len(frames) != 3 || frames[1].Sub(frames[0]) != 16*time.Millisecond {
		t.Error("frames", frames)
	}
}

func TestLoopRunaway(t *testing.T) {
	p, l, _ := loopPage(t, LoopOptions{TaskLimit: 30 * time.Millisecond})
	l.Post(SourceDOM, func() error { _, err := p.rl.Eval("", "for(;;);"); return err })
	l.Post(SourceDOM, func() error { _, err := p.rl.Eval("", "print('next')"); return err })
	drain(t, l)
	p.wantOut("next")
	if len(p.err) == 0 || !errors.Is(p.err[0], ErrInterrupted) {
		t.Error("errors", p.err)
	}
}

func TestLoopConcurrent(t *testing.T) {
	p := newPage(t, Options{})
	l := NewLoop(p.Runtime, LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- l.Run(ctx) }()

	var wg sync.WaitGroup
	n := 0
	for range 8 {
		end := l.Begin()
		wg.Go(func() {
			for range 100 {
				l.Post(SourceNetwork, func() error {
					n++
					_, err := p.rl.Eval("", "Promise.resolve().then(() => {})")
					return err
				})
			}
			end()
		})
	}
	l.Post(SourceUser, func() error {
		_, err := l.SetTimer(20*time.Millisecond, false, func() error { n += 1000; return nil })
		return err
	})
	if err := l.WaitSettled(ctx, 5*time.Millisecond, time.Second); err != nil {
		t.Fatal(err)
	}
	do(t, p.Runtime, func() error {
		if n != 1800 {
			t.Error("tasks", n)
		}
		return nil
	})
	wg.Wait()
	running := make(chan bool)
	l.Post(SourceDOM, func() error { close(running); _, err := p.rl.Eval("", "for(;;);"); return err })
	<-running
	l.Interrupt()
	l.WaitSettled(ctx, 0, 0)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if len(p.err) != 1 && !strings.Contains(fmt.Sprint(p.err), "interrupted") {
		t.Error("errors", p.err)
	}
}
