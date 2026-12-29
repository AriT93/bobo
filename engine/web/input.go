package web

import (
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"golang.org/x/net/html/atom"
)

// PointerAction is a host supplied pointer operation.
type PointerAction uint8

const (
	PointerMove PointerAction = iota
	PointerDown
	PointerUp
)

// PointerInput describes one operation from the browser's input device. It is
// deliberately a Go API: page scripts cannot call it or create trusted input.
type PointerInput struct {
	Action                             PointerAction
	X, Y                               float64
	Button                             int16
	CtrlKey, ShiftKey, AltKey, MetaKey bool
}

// Pointer applies one pointer operation. Like SetFiles, callers must invoke it
// on the page loop. Coordinates are CSS pixels relative to the viewport.
func (p *Page) Pointer(i PointerInput) error { return p.w.pointer(i) }

func pointerBit(button int16) uint16 {
	switch button {
	case 0:
		return 1
	case 1:
		return 4
	case 2:
		return 2
	case 3:
		return 8
	case 4:
		return 16
	}
	return 0
}

func commonInputAncestor(a, b *dom.Node) *dom.Node {
	depth := func(n *dom.Node) (d int) {
		for ; n != nil; n = inputParent(n) {
			d++
		}
		return d
	}
	da, db := depth(a), depth(b)
	for da > db {
		a, da = inputParent(a), da-1
	}
	for db > da {
		b, db = inputParent(b), db-1
	}
	for a != b && a != nil && b != nil {
		a, b = inputParent(a), inputParent(b)
	}
	if a == b {
		return a
	}
	return nil
}

func inputParent(n *dom.Node) *dom.Node {
	if n != nil && n.Parent != nil && n.Parent.Type == dom.ShadowRootNode {
		return n.Parent.Host
	}
	if n != nil {
		return n.Parent
	}
	return nil
}

func disabledInputTarget(target *dom.Node) bool {
	for n := target; n != nil; n = inputParent(n) {
		if n.Is(atom.Button) || n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) {
			if disabled(n) {
				return true
			}
		}
		if n.Is(atom.Fieldset) && disabled(n) {
			firstLegend := child(n, atom.Legend)
			if firstLegend == nil || !containsInputNode(firstLegend, target) {
				return true
			}
		}
	}
	return false
}

func containsInputNode(root, n *dom.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == root {
			return true
		}
	}
	return false
}

func (w *Window) pointer(i PointerInput) error {
	if i.Action > PointerUp || i.Button < 0 || i.Button > 4 {
		return dom.InvalidStateError
	}
	under, err := w.view().ElementsFromPoint(i.X, i.Y, false)
	if err != nil {
		return err
	}
	var target *dom.Node
	if len(under) != 0 {
		target = under[0]
	}
	if target != nil && target.Is(atom.Iframe) {
		// Frame input is scoped to the child Page; never treat its embedding
		// element as the target of input intended for frame contents.
		return nil
	}
	mods := api.EventModifierInit{CtrlKey: i.CtrlKey, ShiftKey: i.ShiftKey, AltKey: i.AltKey, MetaKey: i.MetaKey}
	clickCount := w.pointerClickCount
	if i.Action == PointerDown && (time.Since(w.pointerClickAt) > 500*time.Millisecond || absFloat(i.X-w.pointerClickX) > 4 || absFloat(i.Y-w.pointerClickY) > 4) {
		clickCount = 0
	}
	dispatch := func(typ string, at, related *dom.Node, pointer bool, cancelable bool, detail int32, button int16, buttons uint16, pressure float64) bool {
		if at == nil || at.Document() != w.doc.n || w.gone {
			return true
		}
		mi := api.MouseEventInit{EventModifierInit: mods, ClientX: int32(i.X), ClientY: int32(i.Y), Button: button, Buttons: buttons}
		bubbles := typ != "pointerenter" && typ != "pointerleave" && typ != "mouseenter" && typ != "mouseleave"
		mi.UIEventInit = api.UIEventInit{EventInit: api.EventInit{Bubbles: bubbles, Cancelable: cancelable, Composed: true}, View: w}
		var e interface {
			api.Event
			eventer
		}
		if pointer {
			pe := &pointerEvent{mouseEvent: mouseEvent{uiEvent: uiEvent{event: event{w: w}}}, pi: api.PointerEventInit{MouseEventInit: mi, PointerId: 1, Width: 1, Height: 1, Pressure: float32(pressure), PointerType: "mouse", IsPrimary: true}}
			pe.initMouse(typ, mi)
			pe.detail = detail
			pe.Event.Trusted, pe.Event.Host, pe.Related = true, pe, related
			e = pe
		} else {
			me := &mouseEvent{uiEvent: uiEvent{event: event{w: w}}}
			me.initMouse(typ, mi)
			me.detail = detail
			me.Event.Trusted, me.Event.Host, me.Related = true, me, related
			e = me
		}
		ok, _ := w.dispatch(&e.ev().Event, at, at)
		return ok
	}
	pressure := func(buttons uint16) float64 {
		if buttons == 0 {
			return 0
		}
		return .5
	}
	moveCrossing := func(next *dom.Node) {
		old := w.pointerTarget
		if old == next {
			return
		}
		if old != nil {
			dispatch("pointerout", old, next, true, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
			dispatch("mouseout", old, next, false, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		}
		if next != nil {
			dispatch("pointerover", next, old, true, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
			dispatch("mouseover", next, old, false, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		}
		common := commonInputAncestor(old, next)
		for n := old; n != nil && n != common; n = inputParent(n) {
			dispatch("pointerleave", n, next, true, false, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
			dispatch("mouseleave", n, next, false, false, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		}
		var entering []*dom.Node
		for n := next; n != nil && n != common; n = inputParent(n) {
			entering = append(entering, n)
		}
		for i := len(entering) - 1; i >= 0; i-- {
			n := entering[i]
			dispatch("pointerenter", n, old, true, false, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
			dispatch("mouseenter", n, old, false, false, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		}
		w.pointerTarget = next
	}
	w.pointerX, w.pointerY = i.X, i.Y
	switch i.Action {
	case PointerMove:
		moveCrossing(target)
		dispatch("pointermove", target, nil, true, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		if !w.pointerCanceled {
			dispatch("mousemove", target, nil, false, true, 0, -1, w.pointerButtons, pressure(w.pointerButtons))
		}
	case PointerDown:
		if target == nil {
			return nil
		}
		clickCount++
		w.pointerDown, w.pointerButton = target, i.Button
		w.pointerButtons |= pointerBit(i.Button)
		w.pointerClickCount = clickCount
		w.pointerClickAt, w.pointerClickX, w.pointerClickY = time.Now(), i.X, i.Y
		accepted := dispatch("pointerdown", target, nil, true, true, 0, i.Button, w.pointerButtons, pressure(w.pointerButtons))
		w.pointerCanceled = !accepted
		if accepted {
			if dispatch("mousedown", target, nil, false, true, int32(clickCount), i.Button, w.pointerButtons, pressure(w.pointerButtons)) {
				w.focusClickTarget(target)
			}
		}
	case PointerUp:
		w.pointerButtons &^= pointerBit(i.Button)
		dispatch("pointerup", target, nil, true, true, 0, i.Button, w.pointerButtons, pressure(w.pointerButtons))
		if !w.pointerCanceled {
			dispatch("mouseup", target, nil, false, true, int32(clickCount), i.Button, w.pointerButtons, pressure(w.pointerButtons))
		}
		if w.pointerDown != nil && w.pointerButton == i.Button && w.pointerDown.Connected() && target != nil && target.Connected() {
			clickTarget := commonInputAncestor(w.pointerDown, target)
			if clickTarget != nil && i.Button == 0 && !disabledInputTarget(clickTarget) {
				dispatch("click", clickTarget, nil, true, true, int32(clickCount), 0, w.pointerButtons, 0)
				if clickCount == 2 {
					dispatch("dblclick", clickTarget, nil, false, true, 2, 0, w.pointerButtons, 0)
				}
			} else if clickTarget != nil && i.Button != 0 && !disabledInputTarget(clickTarget) {
				dispatch("auxclick", clickTarget, nil, true, true, int32(clickCount), i.Button, w.pointerButtons, 0)
				if i.Button == 2 {
					dispatch("contextmenu", clickTarget, nil, false, true, int32(clickCount), i.Button, w.pointerButtons, 0)
				}
			}
		}
		if w.pointerButton == i.Button {
			w.pointerDown, w.pointerCanceled = nil, false
		}
	}
	return nil
}

func absFloat(n float64) float64 {
	if n < 0 {
		return -n
	}
	return n
}

func (w *Window) focusClickTarget(target *dom.Node) {
	for n := target; n != nil; n = inputParent(n) {
		if o, ok := w.obj(n).(based); ok && o.base().focusable() {
			w.focus(n)
			return
		}
	}
	w.focus(nil)
}
