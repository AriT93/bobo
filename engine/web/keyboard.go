package web

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// KeyInput is one host supplied keyboard transition. Key and Code use the
// DOM KeyboardEvent values; Down selects keydown or keyup.
type KeyInput struct {
	Key, Code                          string
	Down                               bool
	CtrlKey, ShiftKey, AltKey, MetaKey bool
}

// Key dispatches one trusted key transition. Call it on the document loop.
func (p *Page) Key(i KeyInput) error { return p.w.key(i) }

func (w *Window) key(i KeyInput) error {
	if w.gone {
		return nil
	}
	target := w.doc.focused
	if target == nil {
		target = w.doc.n
	}
	name := i.Key
	if name == "" {
		name = "Unidentified"
	}
	if w.keysDown == nil {
		w.keysDown = make(map[string]bool)
	}
	repeat := i.Down && w.keysDown[name]
	if i.Down {
		w.keysDown[name] = true
	} else {
		delete(w.keysDown, name)
	}
	mods := api.EventModifierInit{CtrlKey: i.CtrlKey, ShiftKey: i.ShiftKey, AltKey: i.AltKey, MetaKey: i.MetaKey}
	dispatchKeyboard := func(typ string, cancelable bool, repeat bool) bool {
		e := &keyboardEvent{uiEvent: uiEvent{event: event{w: w}}, modifiers: modifiers{m: mods}}
		e.initUI(typ, api.UIEventInit{EventInit: api.EventInit{Bubbles: true, Cancelable: cancelable, Composed: true}, View: w})
		e.i = api.KeyboardEventInit{EventModifierInit: mods, Key: name, Code: i.Code, Repeat: repeat,
			KeyCode: legacyKeyCode(name), CharCode: legacyCharCode(name)}
		e.Event.Trusted, e.Event.Host = true, e
		ok, _ := w.dispatch(&e.Event, target, target)
		return ok
	}
	if i.Down {
		accepted := dispatchKeyboard("keydown", true, repeat)
		if accepted {
			if text, ok := printableKey(name); ok {
				if dispatchKeyboard("keypress", true, repeat) && !i.CtrlKey && !i.AltKey && !i.MetaKey {
					w.editText(target, text, "insertText")
				}
			} else {
				w.keyDefault(target, i)
			}
		}
	} else {
		dispatchKeyboard("keyup", false, false)
		if name == " " && target != nil && (target.Is(atom.Button) || target.Is(atom.Summary) || target.Is(atom.Input) && (inputType(target) == "checkbox" || inputType(target) == "radio")) {
			w.trustedClick(target)
		}
	}
	return nil
}

func printableKey(key string) (string, bool) {
	if key == " " {
		return " ", true
	}
	if key == "Enter" || key == "Tab" || key == "Backspace" || key == "Delete" || key == "Escape" {
		return "", false
	}
	if key == "" || !utf8.ValidString(key) || utf8.RuneCountInString(key) != 1 {
		return "", false
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return key, true
}

func legacyKeyCode(key string) uint32 {
	if len(key) == 1 && key[0] < utf8.RuneSelf {
		return uint32(strings.ToUpper(key)[0])
	}
	return map[string]uint32{"Backspace": 8, "Tab": 9, "Enter": 13, "Shift": 16, "Control": 17, "Alt": 18, "Escape": 27, " ": 32, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Delete": 46}[key]
}

func legacyCharCode(key string) uint32 {
	if len(key) == 1 && key[0] < utf8.RuneSelf {
		return uint32(key[0])
	}
	return 0
}

func (w *Window) inputEvent(n *dom.Node, typ, inputType string, data *string, cancelable bool) bool {
	e := &inputEvent{uiEvent: uiEvent{event: event{w: w}}, i: api.InputEventInit{InputType: inputType, Data: data}}
	e.initUI(typ, api.UIEventInit{EventInit: api.EventInit{Bubbles: true, Cancelable: cancelable, Composed: true}, View: w})
	e.Event.Trusted, e.Event.Host = true, e
	ok, _ := w.dispatch(&e.Event, n, n)
	return ok
}

func (w *Window) editText(n *dom.Node, data string, inputType string) {
	if n == nil || n.Document() != w.doc.n || disabled(n) {
		return
	}
	if !n.Is(atom.Textarea) && !(n.Is(atom.Input) && w.obj(n).(*node).selectable()) {
		return
	}
	v := w.obj(n).(*node)
	start, end, _ := v.selection()
	old := v.Value()
	from, to := start, end
	if inputType == "deleteContentBackward" && from == to && from > 0 {
		from--
	}
	if inputType == "deleteContentForward" && from == to && int(to) < dom.Units(old) {
		to++
	}
	var d *string
	if data != "" {
		d = &data
	}
	if !w.inputEvent(n, "beforeinput", inputType, d, true) {
		return
	}
	if inputType == "insertText" && v.MaxLength() >= 0 && int32(dom.Units(old)-int(to-from)+dom.Units(data)) > v.MaxLength() {
		return
	}
	if from == to && data == "" {
		return
	}
	var replacement idl.Optional[uint32]
	var finish idl.Optional[uint32]
	replacement = idl.Optional[uint32]{Set: true, Value: from}
	finish = idl.Optional[uint32]{Set: true, Value: to}
	if err := v.SetRangeText(data, replacement, finish, api.SelectionModeEnd); err != nil {
		return
	}
	if v.Value() != old {
		w.inputEvent(n, "input", inputType, d, false)
	}
}

func (w *Window) commitChange(n *dom.Node) {
	if n == nil || !(n.Is(atom.Input) || n.Is(atom.Textarea)) {
		return
	}
	v := w.obj(n).(*node)
	s := v.state()
	if s.lastChange != v.Value() {
		s.lastChange = v.Value()
		w.fire(n, "change", true, false)
	}
}

func (w *Window) keyDefault(n *dom.Node, i KeyInput) {
	if n == nil {
		return
	}
	switch i.Key {
	case "Tab":
		w.focusNext(n, i.ShiftKey)
	case "Backspace":
		w.editText(n, "", "deleteContentBackward")
	case "Delete":
		w.editText(n, "", "deleteContentForward")
	case "ArrowLeft":
		if n.Is(atom.Input) && inputType(n) == "radio" {
			w.moveRadio(n, false)
		}
		if n.Is(atom.Select) {
			w.moveSelect(n, false)
		}
		if v, ok := w.obj(n).(*node); ok && v.selectable() {
			a, b, _ := v.selection()
			if a != b {
				_ = v.SetSelectionRange(a, a, idl.Some("none"))
			} else if a > 0 {
				_ = v.SetSelectionRange(a-1, a-1, idl.Some("none"))
			}
		}
	case "ArrowRight":
		if n.Is(atom.Input) && inputType(n) == "radio" {
			w.moveRadio(n, true)
		}
		if n.Is(atom.Select) {
			w.moveSelect(n, true)
		}
		if v, ok := w.obj(n).(*node); ok && v.selectable() {
			a, b, _ := v.selection()
			if a != b {
				_ = v.SetSelectionRange(b, b, idl.Some("none"))
			} else if b < uint32(dom.Units(v.Value())) {
				_ = v.SetSelectionRange(b+1, b+1, idl.Some("none"))
			}
		}
	case "Enter":
		if n.Is(atom.Textarea) {
			w.editText(n, "\n", "insertLineBreak")
			return
		}
		if n.Is(atom.Button) || n.Is(atom.A) {
			w.trustedClick(n)
			return
		}
		w.commitChange(n)
		if f := formOwner(n); f != nil {
			w.implicitSubmit(f)
		}
	case "ArrowDown", "ArrowUp":
		forward := i.Key == "ArrowDown" || i.Key == "ArrowRight"
		if n.Is(atom.Input) && inputType(n) == "radio" {
			w.moveRadio(n, forward)
		}
		if n.Is(atom.Select) {
			w.moveSelect(n, forward)
		}
	case " ":
		if n.Is(atom.Textarea) {
			w.editText(n, " ", "insertText")
		}
	}
}

func (w *Window) focusNext(current *dom.Node, backwards bool) {
	var list []*dom.Node
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if b, ok := w.obj(c).(based); ok && b.base().focusable() {
				list = append(list, c)
			}
			walk(c)
		}
	}
	walk(w.doc.n)
	if len(list) == 0 {
		w.focus(nil)
		return
	}
	idx := -1
	for i, n := range list {
		if n == current {
			idx = i
			break
		}
	}
	if backwards {
		if idx <= 0 {
			w.focus(nil)
		} else {
			w.focus(list[idx-1])
		}
	} else if idx < 0 || idx+1 >= len(list) {
		w.focus(nil)
	} else {
		w.focus(list[idx+1])
	}
}

func (w *Window) implicitSubmit(f *dom.Node) {
	fm := w.obj(f).(*form)
	for _, n := range fm.controls() {
		if isSubmit(n) && !disabled(n) {
			w.trustedClick(n)
			return
		}
	}
	_ = fm.submit(nil)
}

func (w *Window) trustedClick(n *dom.Node) {
	if n == nil || disabled(n) {
		return
	}
	e := &pointerEvent{mouseEvent: mouseEvent{uiEvent: uiEvent{event: event{w: w}}}}
	mi := api.MouseEventInit{}
	mi.UIEventInit = api.UIEventInit{EventInit: api.EventInit{Bubbles: true, Cancelable: true, Composed: true}, View: w}
	e.initMouse("click", mi)
	e.pi.PointerId = -1
	e.Event.Trusted, e.Event.Host = true, e
	w.dispatch(&e.Event, n, n)
}

func (w *Window) moveRadio(n *dom.Node, forward bool) {
	var group []*dom.Node
	root := n.Root()
	name, owner := getAttr(n, "name"), formOwner(n)
	if name == "" {
		return
	}
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for v := parent.FirstChild; v != nil; v = v.NextSibling {
			if v.Is(atom.Input) && inputType(v) == "radio" && getAttr(v, "name") == name && formOwner(v) == owner {
				group = append(group, v)
			}
			walk(v)
		}
	}
	walk(root)
	for i, v := range group {
		if v == n {
			j := i + 1
			if !forward {
				j = i - 1
			}
			if j < 0 {
				j = len(group) - 1
			}
			if j >= len(group) {
				j = 0
			}
			_ = w.obj(group[j]).(*node).SetChecked(true)
			w.fire(group[j], "input", true, false)
			w.fire(group[j], "change", true, false)
			return
		}
	}
}

func (w *Window) moveSelect(n *dom.Node, forward bool) {
	options := selectOptions(n)
	if len(options) == 0 {
		return
	}
	current := int(w.obj(n).(*selectElement).SelectedIndex())
	step := 1
	if !forward {
		step = -1
	}
	if current < 0 && !forward {
		current = len(options)
	}
	for i := current + step; i >= 0 && i < len(options); i += step {
		if !disabled(options[i]) {
			w.obj(n).(*selectElement).choose(func(j int, _ *dom.Node) bool { return j == i })
			w.fire(n, "input", true, false)
			w.fire(n, "change", true, false)
			return
		}
	}
}
