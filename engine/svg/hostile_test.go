package svg

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

// quick fails if f takes long. The files here are small; what they ask for
// grows by a power with each level.
func quick(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("takes too long")
	}
}

func add(parent *dom.Node, children ...*dom.Node) *dom.Node {
	for _, c := range children {
		if err := parent.AppendChild(c); err != nil {
			panic(err)
		}
	}
	return parent
}

type attrs = map[string]string

func TestHostileUsesInClippedGroup(t *testing.T) {
	defs := elem("defs", nil)
	for i := range 30 {
		g := elem("g", attrs{"id": fmt.Sprint("g", i)})
		for range 10 {
			add(g, elem("use", attrs{"href": fmt.Sprint("#g", i+1)}))
		}
		add(defs, g)
	}
	add(defs, elem("clipPath", attrs{"id": "c"}))
	root := add(elem("svg", nil), defs, add(elem("g", attrs{"clip-path": "url(#c)"}), elem("use", attrs{"href": "#g0"})))
	quick(t, func() {
		if _, err := Shapes(root, Viewport{100, 100}, Limits{}); !errors.Is(err, ErrLimit) {
			t.Errorf("got %v", err)
		}
	})
}

// Each clipped group measures what is in it, also the groups in it.
func TestHostileNestedClippedGroups(t *testing.T) {
	root := elem("svg", nil)
	add(root, add(elem("clipPath", attrs{"id": "c"}), elem("rect", attrs{"width": "9", "height": "9"})))
	wide := elem("g", attrs{"id": "wide"})
	for range 20000 {
		add(wide, elem("g", nil))
	}
	parent := root
	for range 40 {
		g := elem("g", attrs{"clip-path": "url(#c)"})
		add(parent, g)
		parent = g
	}
	add(parent, wide)
	quick(t, func() { _, _ = Shapes(root, Viewport{100, 100}, Limits{}) })
}

func TestHostileClipOfClip(t *testing.T) {
	root := elem("svg", nil)
	for i := range 25 {
		c := elem("clipPath", attrs{"id": fmt.Sprint("c", i), "clip-path": fmt.Sprintf("url(#c%d)", i+1)})
		for j := range 10 {
			add(c, elem("rect", attrs{"x": fmt.Sprint(j), "width": "9", "height": "9"}))
		}
		add(root, c)
	}
	// The one clips a shape, the other a child of a clip path.
	add(root, elem("rect", attrs{"width": "50", "height": "50", "clip-path": "url(#c0)"}),
		add(elem("clipPath", attrs{"id": "outer"}), elem("rect", attrs{"width": "20", "height": "20", "clip-path": "url(#c0)"})),
		elem("rect", attrs{"width": "50", "height": "50", "clip-path": "url(#outer)"}))
	quick(t, func() {
		shapes, err := Shapes(root, Viewport{100, 100}, Limits{})
		if err != nil {
			t.Error(err)
			return
		}
		s, err := paint.NewSurface(100, 100, paint.Limits{})
		if err != nil {
			t.Error(err)
			return
		}
		if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil && !errors.Is(err, paint.ErrLimit) {
			t.Error(err)
		}
	})
}
