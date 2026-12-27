package layout

import (
	"errors"

	"github.com/AriT93/bobo/engine/css/selector"
)

// work counts the steps of one layout, to stop a hostile page.
type work struct {
	n, max int
	check  func() error
}

type abort struct{ err error }

func (w *work) step(n int) {
	before := w.n
	w.n += n + 1
	if w.n > w.max {
		panic(abort{ErrTooMuchWork})
	}
	if w.check != nil && before>>8 != w.n>>8 {
		if err := w.check(); err != nil {
			panic(abort{err})
		}
	}
}

func (v *View) newLayouter() *layouter {
	return &layouter{v: v, work: work{max: v.opts.MaxWork, check: v.opts.Check}}
}

// guard runs f and turns an aborted layout into its error. Matching selectors
// for styles counts as work too.
func (v *View) guard(w *work, f func()) (err error) {
	v.engine.SetCheck(func() { w.step(selector.CheckEvery / 8) })
	defer func() {
		v.engine.SetCheck(nil)
		if r := recover(); r != nil {
			a, ok := r.(abort)
			if !ok {
				panic(r)
			}
			v.tree, v.placed, v.hits, err = nil, false, nil, a.err
			if errors.Is(err, ErrTooMuchWork) {
				// The same document would fail again.
				v.failed = err
			} else {
				v.dirty = true // the style engine may have stopped halfway
			}
		}
	}()
	f()
	return nil
}

// boxes brings the box tree up to date, without sizing it.
func (v *View) boxes() error {
	v.sync()
	if v.failed != nil || v.tree != nil {
		return v.failed
	}
	l := v.newLayouter()
	return v.guard(&l.work, func() { v.tree = v.build(&l.work) })
}

// Update lays the document out, if anything changed since the last time.
// Geometry queries call it.
func (v *View) Update() error {
	if err := v.boxes(); err != nil {
		return err
	}
	if v.placed {
		return nil
	}
	l := v.newLayouter()
	return v.guard(&l.work, func() {
		if root := v.tree.root; root != nil {
			if !v.tree.laid {
				l.layoutRoot(root)
				v.tree.laid = true
			}
			l.place(root)
		}
		v.placed = true
	})
}
