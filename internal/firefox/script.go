package firefox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
)

const preloadScript = "() => {" + pagejs.Instrumentation + "}"

func (t *tab) evaluate(ctx context.Context, expr string, activation bool) (json.RawMessage, error) {
	r, err := t.Evaluate(ctx, bidi.Evaluation{
		ScriptOptions: bidi.ScriptOptions{Target: bidi.Target{Context: t.id}, AwaitPromise: true, UserActivation: activation},
		Expression:    expr,
	})
	if err != nil {
		return nil, err
	}
	return r.Result.Value, nil
}

func (t *tab) value(ctx context.Context, expr string, out any) error {
	raw, err := t.evaluate(ctx, expr, false)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (t *tab) json(ctx context.Context, expr string, out any) error {
	var raw string
	if err := t.value(ctx, expr, &raw); err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}

func (t *tab) CurrentURL(ctx context.Context) (string, error) {
	var address string
	err := t.target().value(ctx, "location.href", &address)
	return address, err
}

func (t *tab) FormFields(ctx context.Context) ([]engine.Field, error) {
	var fields []engine.Field
	err := t.target().json(ctx, pagejs.ListFields, &fields)
	return fields, err
}

func (t *tab) FillField(ctx context.Context, origin string, f engine.Field, text string) error {
	if origin == "" || origin != f.Origin || f.Doc == "" {
		return engine.ErrFillAborted
	}
	args := make([]string, 0, 4)
	for _, v := range []string{origin, f.Doc, f.Selector, text} {
		b, _ := json.Marshal(v)
		args = append(args, string(b))
	}
	return t.control(ctx, pagejs.Fill+"("+strings.Join(args, ",")+")", false)
}

func (t *tab) Submit(ctx context.Context, origin string, f engine.Field) error {
	if origin == "" || origin != f.Origin || f.Doc == "" {
		return engine.ErrFillAborted
	}
	args, _ := json.Marshal([]string{origin, f.Doc, f.Selector})
	return t.control(ctx, pagejs.Submit+string(args)+")", true)
}

func (t *tab) Activate(ctx context.Context, f engine.Field, option *string) error {
	args, _ := json.Marshal([]any{f.Origin, f.Doc, f.Selector, option})
	return t.control(ctx, pagejs.Activate+string(args)+")", true)
}

func (t *tab) control(ctx context.Context, expr string, action bool) error {
	t.op.Lock()
	defer t.op.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	t.host.mu.Lock()
	a := t.active()
	t.private.Store(true)
	if action {
		t.acted = true
		a.action = a.generation
		a.actionURL = a.url
	}
	t.host.mu.Unlock()
	raw, err := a.evaluate(ctx, expr, action)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Never return a script exception or a protocol error containing input.
	if err != nil {
		return errors.New("control action failed in Firefox")
	}
	switch string(raw) {
	case `"ok"`:
		return nil
	case `"focus"`:
		return errors.New("could not focus the field")
	}
	return engine.ErrFillAborted
}

func (t *tab) settle(ctx context.Context, window time.Duration) bool {
	if window <= 0 {
		return false
	}
	run, cancel := context.WithTimeout(ctx, window)
	defer cancel()
	for run.Err() == nil {
		var state pagejs.State
		err := t.json(run, "JSON.stringify("+pagejs.SettleState+")", &state)
		t.host.mu.Lock()
		loading := t.loading
		t.host.mu.Unlock()
		if err == nil && state.Stable(window, loading) {
			return true
		}
		if !delay(run, 50*time.Millisecond) {
			break
		}
	}
	return false
}

func delay(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (t *tab) scroll(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()
	var state struct{ Length, Y, Height, View int }
	read := func() error { return t.json(ctx, "JSON.stringify("+pagejs.ScrollState+")", &state) }
	if read() != nil || state.Length >= 1200 {
		return
	}
	var lazy bool
	if t.value(ctx, pagejs.LazyEvidence, &lazy) != nil {
		return
	}
	defer t.evaluate(ctx, pagejs.ResetScroll, false)
	if !lazy {
		height := state.Height
		if _, err := t.evaluate(ctx, pagejs.FirstScroll, false); err != nil || read() != nil || state.Height <= height {
			return
		}
	}
	for i := 0; i < 8 && state.Y+state.View < state.Height; i++ {
		if _, err := t.evaluate(ctx, pagejs.Scroll, false); err != nil || read() != nil {
			return
		}
		if state.Y+state.View >= state.Height || !delay(ctx, 80*time.Millisecond) {
			return
		}
	}
}
