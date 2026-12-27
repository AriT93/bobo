package firefox

import (
	"context"
	"strconv"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
)

type fileTab struct{ *tab }

func (t *tab) sessionView() engine.Session {
	if t.host.Version >= 125 {
		return &fileTab{t}
	}
	return t
}

func (t *fileTab) SetFiles(ctx context.Context, origin string, f engine.Field, files []*engine.Upload) error {
	if err := engine.CheckFiles(origin, f, files); err != nil {
		return err
	}
	t.op.Lock()
	defer t.op.Unlock()
	a := t.target()
	paths, err := engine.Paths(files)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t.private.Store(true)
	watch := pagejs.WatchFiles(origin, f.Doc, f.Selector, files)
	r, err := a.Evaluate(ctx, bidi.Evaluation{
		ScriptOptions: bidi.ScriptOptions{Target: bidi.Target{Context: a.id}},
		Expression:    watch.Node,
	})
	finish := func(accepted string) (bool, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		check := watch.Finish + "(" + accepted + ")"
		var ok bool
		verifyErr := a.value(ctx, check, &ok)
		return ok, verifyErr
	}
	if err != nil || r.Result.SharedID == "" {
		finish("null")
		return engine.ErrFillAborted
	}
	err = a.Call(ctx, "input.setFiles", map[string]any{"context": a.id, "element": map[string]string{"sharedId": r.Result.SharedID}, "files": paths}, nil)
	ok, verifyErr := finish(strconv.FormatBool(err == nil))
	if err != nil || verifyErr != nil || !ok {
		return engine.ErrUnreadable
	}
	return nil
}
