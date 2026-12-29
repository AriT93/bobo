package js

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Source names a task queue. Tasks of one source run in order.
type Source string

// Common sources. A host may use others.
const (
	SourceDOM     Source = "dom"
	SourceUser    Source = "user"
	SourceNetwork Source = "network"
	SourceTimer   Source = "timer"
)

// Clock is the source of time of a loop. ManualClock is one for tests.
type Clock interface {
	Now() time.Time
	// After returns a channel that gets a value after d, and a function that
	// gives it up.
	After(d time.Duration) (<-chan time.Time, func())
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }
func (systemClock) After(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// ManualClock is a clock that moves only when told to.
type ManualClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters map[chan time.Time]time.Time
}

// NewManualClock returns a clock that starts at now.
func NewManualClock(now time.Time) *ManualClock {
	return &ManualClock{now: now, waiters: map[chan time.Time]time.Time{}}
}

// Now implements Clock.
func (c *ManualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// After implements Clock.
func (c *ManualClock) After(d time.Duration) (<-chan time.Time, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch, func() {}
	}
	c.waiters[ch] = c.now.Add(d)
	return ch, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.waiters, ch)
	}
}

// Advance moves the clock forward.
func (c *ManualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for ch, at := range c.waiters {
		if !at.After(c.now) {
			ch <- c.now
			delete(c.waiters, ch)
		}
	}
}

// LoopOptions configure an event loop. The zero value works.
type LoopOptions struct {
	// Parent also waits for work started by this loop.
	Parent *Loop
	// ChildHorizon bounds how long a running child task delays settlement.
	ChildHorizon time.Duration
	Clock        Clock
	// TaskLimit bounds the running time of a task, in real time. A script
	// that takes longer is interrupted. Zero means no limit.
	TaskLimit time.Duration
	// Render is called at a rendering opportunity after RequestRender: at most
	// once per Frame, between tasks. Animation callbacks and layout go here.
	Render func(now time.Time) error
	Frame  time.Duration // default 16 ms
	// Prefer lists sources to serve before the oldest task of the others.
	Prefer []Source
	// MaxTimers bounds the number of active timers. The default is 100,000.
	MaxTimers int
}

// Loop is an event loop. Run it on one goroutine. Post, Begin, RequestRender,
// Interrupt and WaitSettled may be called from any goroutine, inside or
// outside tasks. The timer methods must be called from tasks.
type Loop struct {
	rt  *Runtime
	opt LoopOptions

	mu        sync.Mutex
	queues    map[Source][]task
	queued    int
	seq       uint64
	preferred int // preferred tasks run in a row
	running   context.CancelFunc
	pending   int
	children  map[*Loop]activity
	stopping  bool
	render    bool
	lastFrame time.Time
	changed   chan struct{} // closed and replaced when the state changes

	timers   timerHeap
	byID     map[TimerID]*timer
	nextID   TimerID
	nesting  int // of the timer task that runs
	idleFrom time.Time
}

type task struct {
	seq uint64
	run func() error
}

// NewLoop makes an event loop for a runtime.
func NewLoop(rt *Runtime, opt LoopOptions) *Loop {
	if opt.Clock == nil {
		opt.Clock = systemClock{}
	}
	if opt.ChildHorizon <= 0 {
		opt.ChildHorizon = 200 * time.Millisecond
	}
	if opt.Frame <= 0 {
		opt.Frame = 16 * time.Millisecond
	}
	if opt.MaxTimers <= 0 {
		opt.MaxTimers = 100_000
	}
	l := &Loop{rt: rt, opt: opt, queues: map[Source][]task{}, changed: make(chan struct{}),
		byID: map[TimerID]*timer{}, idleFrom: opt.Clock.Now()}
	if opt.Parent != nil {
		parent := opt.Parent
		parent.mu.Lock()
		if parent.children == nil {
			parent.children = map[*Loop]activity{}
		}
		parent.children[l] = activity{}
		parent.mu.Unlock()
	}
	return l
}

// StopAfterTask discards later tasks when the current checkpoint ends.
func (l *Loop) StopAfterTask() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopping = true
}

// Detach forgets a finished loop and its timers.
func (l *Loop) Detach() {
	if p := l.opt.Parent; p != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.children, l)
		p.notify()
	}
}

type activity struct {
	due     time.Time
	running time.Time
}

// Only a short task holds up settlement. Requests and messages have their
// own pending counts. Keep a snapshot so a parent never takes a child's lock.
func (l *Loop) updateParent() {
	p := l.opt.Parent
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.children[l]; !ok {
		return
	}
	a := activity{}
	if l.running != nil || l.queued > 0 {
		a.running = l.opt.Clock.Now()
	}
	for _, t := range l.timers {
		if !t.repeat && (a.due.IsZero() || t.due.Before(a.due)) {
			a.due = t.due
		}
	}
	p.children[l] = a
	p.notify()
}

// Now is the time of the loop's clock.
func (l *Loop) Now() time.Time { return l.opt.Clock.Now() }

// notify wakes everything that waits for a change. It needs the mutex.
func (l *Loop) notify() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// Post queues a task. It runs in Runtime.Do, followed by a microtask
// checkpoint. An error goes to OnError.
func (l *Loop) Post(s Source, run func() error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.post(s, run)
	l.updateParent()
	l.notify()
}

func (l *Loop) post(s Source, run func() error) {
	l.seq++
	l.queues[s] = append(l.queues[s], task{l.seq, run})
	l.queued++
}

// Begin tells that work outside the loop, such as a request, has started that
// will post a task. The loop does not settle until the returned function is
// called. Call it after posting.
func (l *Loop) Begin() (end func()) {
	if l.opt.Parent != nil {
		return l.opt.Parent.Begin()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending++
	l.notify()
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.pending--
		l.idleFrom = l.opt.Clock.Now()
		l.notify()
	})
}

// RequestRender asks for a call of Render at the next opportunity.
func (l *Loop) RequestRender() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.render && l.opt.Render != nil {
		l.render = true
		l.notify()
	}
}

// Interrupt stops the script of the current task, if one runs.
func (l *Loop) Interrupt() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running != nil {
		l.running()
	}
}

// next takes the task to run.
func (l *Loop) next() (func() error, bool) {
	now := l.opt.Clock.Now()
	for len(l.timers) > 0 && !l.timers[0].due.After(now) {
		t := heap.Pop(&l.timers).(*timer)
		l.post(SourceTimer, func() error { return l.fire(t) })
	}
	if l.render && now.Sub(l.lastFrame) >= l.opt.Frame {
		l.render, l.lastFrame = false, now
		return func() error { return l.opt.Render(now) }, true
	}
	var from Source
	found := false
	for s, q := range l.queues {
		if len(q) > 0 && (!found || q[0].seq < l.queues[from][0].seq) {
			from, found = s, true
		}
	}
	if !found {
		return nil, false
	}
	// Preferred sources go first, but do not starve the others.
	oldest := from
	if l.preferred < 8 {
		for _, s := range l.opt.Prefer {
			if len(l.queues[s]) > 0 {
				from = s
				break
			}
		}
	}
	if from == oldest {
		l.preferred = 0
	} else {
		l.preferred++
	}
	q := l.queues[from]
	run := q[0].run
	q[0] = task{}
	if len(q) == 1 {
		delete(l.queues, from)
	} else {
		l.queues[from] = q[1:]
	}
	l.queued--
	return run, true
}

// Step runs one task, or gives a rendering opportunity, if anything is due. It
// fails if ctx has ended or if the runtime cannot be used.
func (l *Loop) Step(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	l.mu.Lock()
	if l.stopping {
		l.mu.Unlock()
		return false, ErrClosed
	}
	run, ok := l.next()
	if !ok {
		l.mu.Unlock()
		return false, nil
	}
	var cancel context.CancelFunc
	if l.opt.TaskLimit > 0 {
		ctx, cancel = context.WithTimeout(ctx, l.opt.TaskLimit)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	l.running = cancel
	l.updateParent()
	l.mu.Unlock()
	defer func() {
		cancel()
		l.mu.Lock()
		defer l.mu.Unlock()
		l.running, l.nesting = nil, 0
		l.updateParent()
		l.idleFrom = l.opt.Clock.Now()
		l.notify()
	}()
	err := l.rt.Do(ctx, func() error {
		if err := run(); err != nil {
			l.rt.report(nil, err)
		}
		if err := l.rt.Checkpoint(); err != nil {
			l.rt.report(nil, err)
		}
		return nil
	})
	if l.opt.Parent != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) && err == nil {
		l.Post(SourceDOM, func() error { return fmt.Errorf("worker task exceeded %g seconds", l.opt.TaskLimit.Seconds()) })
	}
	if errors.Is(err, ErrBusy) || errors.Is(err, ErrClosed) || errors.Is(err, ErrBroken) {
		return true, err
	}
	if err != nil { // a wrong use of this package; the handler may need Do
		l.rt.Do(ctx, func() error { l.rt.report(nil, err); return nil })
	}
	return true, nil
}

// Run runs tasks until ctx ends or the runtime fails.
func (l *Loop) Run(ctx context.Context) error {
	for {
		if ran, err := l.Step(ctx); err != nil {
			return err
		} else if ran {
			continue
		}
		l.mu.Lock()
		changed := l.changed
		wait := l.untilNext()
		l.mu.Unlock()
		if err := l.sleep(ctx, changed, wait); err != nil {
			return err
		}
	}
}

// untilNext is the time until a timer or a frame is due, or -1.
func (l *Loop) untilNext() time.Duration {
	now, wait := l.opt.Clock.Now(), time.Duration(-1)
	if l.queued > 0 {
		return 0
	}
	if len(l.timers) > 0 {
		wait = max(l.timers[0].due.Sub(now), 0)
	}
	if l.render {
		if d := max(l.lastFrame.Add(l.opt.Frame).Sub(now), 0); wait < 0 || d < wait {
			wait = d
		}
	}
	return wait
}

// sleep waits for a change, for a time unless it is negative, or for ctx.
func (l *Loop) sleep(ctx context.Context, changed <-chan struct{}, wait time.Duration) error {
	var after <-chan time.Time
	if wait >= 0 {
		var stop func()
		after, stop = l.opt.Clock.After(wait)
		defer stop()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-changed:
	case <-after:
	}
	return nil
}

// WaitSettled returns once the loop has been idle for quiet: no task queued or
// running, nothing begun, no frame requested and no timer due within the
// horizon. Repeating timers do not count.
func (l *Loop) WaitSettled(ctx context.Context, quiet, horizon time.Duration) error {
	for {
		l.mu.Lock()
		changed := l.changed
		idle, busy := l.idle(horizon)
		wait := quiet - idle
		hasChildren := len(l.children) > 0
		l.mu.Unlock()
		if !busy && wait <= 0 {
			return nil
		}
		if busy {
			wait = -1
			if hasChildren {
				wait = 200 * time.Millisecond
			}
		}
		if err := l.sleep(ctx, changed, wait); err != nil {
			return err
		}
	}
}

func (l *Loop) idle(horizon time.Duration) (idle time.Duration, busy bool) {
	now := l.opt.Clock.Now()
	busy = l.queued > 0 || l.running != nil || l.pending > 0 || l.render
	for _, t := range l.timers {
		busy = busy || !t.repeat && t.due.Sub(now) <= horizon
	}
	for _, a := range l.children {
		busy = busy || !a.due.IsZero() && a.due.Sub(now) <= horizon || !a.running.IsZero() && now.Sub(a.running) < l.opt.ChildHorizon
	}
	return now.Sub(l.idleFrom), busy
}

// Idle tells how long there has been nothing to do, as WaitSettled sees it.
func (l *Loop) Idle(horizon time.Duration) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if idle, busy := l.idle(horizon); !busy {
		return idle
	}
	return 0
}

// Waiting tells whether work outside the loop is under way.
func (l *Loop) Waiting() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pending > 0
}

// TimerID identifies a timer. IDs are positive.
type TimerID int32

type timer struct {
	id      TimerID
	due     time.Time
	seq     uint64
	delay   time.Duration
	repeat  bool
	nesting int
	run     func() error
	index   int // in the heap, or -1
}

type timerHeap []*timer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if h[i].due.Equal(h[j].due) {
		return h[i].seq < h[j].seq
	}
	return h[i].due.Before(h[j].due)
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *timerHeap) Push(x any) {
	t := x.(*timer)
	t.index = len(*h)
	*h = append(*h, t)
}
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	t.index = -1
	return t
}

// SetTimer schedules run after a delay, once or repeatedly, as setTimeout and
// setInterval do. Timers set by timers more than five levels deep wait at
// least 4 ms.
func (l *Loop) SetTimer(delay time.Duration, repeat bool, run func() error) (TimerID, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.byID) >= l.opt.MaxTimers {
		return 0, &Error{RangeError, "too many timers"}
	}
	for l.nextID++; l.nextID <= 0 || l.byID[l.nextID] != nil; l.nextID++ {
		if l.nextID < 0 {
			l.nextID = 0
		}
	}
	t := &timer{id: l.nextID, delay: max(delay, 0), repeat: repeat, run: run, nesting: l.nesting}
	l.byID[t.id] = t
	l.arm(t)
	l.updateParent()
	l.notify()
	return t.id, nil
}

func (l *Loop) arm(t *timer) {
	d := t.delay
	if t.nesting > 5 {
		d = max(d, 4*time.Millisecond)
	}
	t.nesting++
	l.seq++
	t.seq, t.due = l.seq, l.opt.Clock.Now().Add(d)
	heap.Push(&l.timers, t)
}

// ClearTimer cancels a timer. Unknown IDs are ignored.
func (l *Loop) ClearTimer(id TimerID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t := l.byID[id]; t != nil {
		delete(l.byID, id)
		if t.index >= 0 {
			heap.Remove(&l.timers, t.index)
		}
		l.updateParent()
		l.notify()
	}
}

func (l *Loop) fire(t *timer) error {
	l.mu.Lock()
	if l.byID[t.id] != t {
		l.mu.Unlock()
		return nil // cancelled while queued
	}
	if !t.repeat {
		delete(l.byID, t.id)
	}
	l.nesting = t.nesting
	l.mu.Unlock()
	if t.repeat {
		defer func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.byID[t.id] == t {
				l.arm(t)
			}
		}()
	}
	return t.run()
}
