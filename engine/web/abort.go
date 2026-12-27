package web

import (
	"slices"
	"time"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type abortSignal struct {
	target
	aborted    bool
	reason     idl.Any
	algorithms []func()
	sources    []*abortSignal // of a signal made by any()
	dependents []*abortSignal
	timer      bool // a timeout is running
}

func (*abortSignal) IDLName() string { return "AbortSignal" }

// TraceJS keeps the signals that this one depends on, and those that depend on
// it and would be noticed.
func (s *abortSignal) TraceJS(t idl.Trace) {
	s.target.TraceJS(t)
	t.Keep(s.reason)
	for _, v := range s.sources {
		t.Keep(v)
	}
	for _, v := range s.dependents {
		if v.own.Has("abort") || len(v.algorithms) > 0 {
			t.Keep(v)
		}
	}
}

func (s *abortSignal) Aborted() bool   { return s.aborted }
func (s *abortSignal) Reason() idl.Any { return s.reason }

func (s *abortSignal) ThrowIfAborted() error {
	if !s.aborted {
		return nil
	}
	return thrown{s.w, s.reason}
}

// thrown is a script value as an error.
type thrown struct {
	w *Window
	v idl.Any
}

func (thrown) Error() string { return "a value was thrown" }
func (t thrown) ThrowJS(rl *js.Realm) (js.Value, error) {
	return bind.ToAny(binding.Classes)(&bind.Ctx{Realm: rl}, t.v)
}

func (s *abortSignal) add(f func()) { s.algorithms = append(s.algorithms, f) }

// abort signals once. A nil optional gives an AbortError.
func (s *abortSignal) abort(reason idl.Optional[idl.Any]) {
	if s.aborted {
		return
	}
	v := reason.Value
	if _, undefined := v.(idl.Undefined); !reason.Set || undefined {
		v = idl.NewDOMException("AbortError", "signal is aborted without reason")
	}
	s.setReason(v)
	list := []*abortSignal{s}
	for _, d := range s.dependents {
		if !d.aborted {
			d.setReason(v)
			list = append(list, d)
		}
	}
	s.dependents = nil
	for _, v := range list {
		for _, f := range v.algorithms {
			f()
		}
		v.algorithms, v.sources = nil, nil
		v.w.fire(&v.own, "abort", false, false)
	}
}

// setReason takes the reason over from the object it was given to.
func (s *abortSignal) setReason(v idl.Any) {
	s.aborted, s.reason = true, v
	if _, err := binding.Classes.Wrap(s.w.rl, s); err == nil {
		if own, err := bind.Own(s.w.rt, s, v); err == nil {
			s.reason = own
		}
	}
}

func newSignal(w *Window) *abortSignal {
	s := &abortSignal{reason: idl.Undefined{}}
	s.init(w, s)
	return s
}

type abortSignals struct{ w *Window }

func (a abortSignals) Abort(reason idl.Optional[idl.Any]) (api.AbortSignal, error) {
	s := newSignal(a.w)
	s.abort(reason)
	return s, nil
}

func (a abortSignals) Timeout(ms uint64) (api.AbortSignal, error) {
	s := newSignal(a.w)
	if _, err := binding.Classes.Wrap(a.w.rl, s); err != nil {
		return nil, err
	}
	if err := a.w.rt.Pin(s); err != nil {
		return nil, err
	}
	_, err := a.w.loop.SetTimer(time.Duration(min(ms, 1<<40))*time.Millisecond, false, func() error {
		s.abort(idl.Some[idl.Any](idl.NewDOMException("TimeoutError", "signal timed out")))
		a.w.rt.Unpin(s)
		return nil
	})
	return s, err
}

func (a abortSignals) Any(signals []api.AbortSignal) (api.AbortSignal, error) {
	s := newSignal(a.w)
	for _, v := range signals {
		v := v.(*abortSignal)
		if v.aborted {
			s.setReason(v.reason)
			return s, nil
		}
		from := []*abortSignal{v}
		if len(v.sources) > 0 {
			from = v.sources
		}
		for _, v := range from {
			if !slices.Contains(s.sources, v) {
				s.sources = append(s.sources, v)
			}
		}
	}
	for _, v := range s.sources {
		v.dependents = append(v.dependents, s)
	}
	return s, nil
}

type abortController struct{ signal *abortSignal }

func (*abortController) IDLName() string           { return "AbortController" }
func (c *abortController) TraceJS(t idl.Trace)     { t.Keep(c.signal) }
func (c *abortController) Signal() api.AbortSignal { return c.signal }
func (c *abortController) Abort(reason idl.Optional[idl.Any]) error {
	c.signal.abort(reason)
	return nil
}

type abortControllers struct{ w *Window }

func (a abortControllers) New() (api.AbortController, error) {
	return &abortController{newSignal(a.w)}, nil
}
