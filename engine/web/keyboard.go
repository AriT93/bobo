package web

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"github.com/rivo/uniseg"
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
	target := w.keyboardTarget()
	name := i.Key
	if (name == "" || name == "Unidentified") && i.Code != "" && strings.HasPrefix(i.Code, "Key") && len(i.Code) == 4 {
		name = strings.ToLower(i.Code[3:])
	}
	if (name == "" || name == "Unidentified") && i.Code != "" && strings.HasPrefix(i.Code, "Digit") && len(i.Code) == 6 {
		name = i.Code[5:]
	}
	if name == "" {
		name = "Unidentified"
	}
	i.Key = name
	if w.keysDown == nil {
		w.keysDown = make(map[string]bool)
	}
	identity := i.Code
	if identity == "" {
		identity = name
	}
	repeat := i.Down && w.keysDown[identity]
	if i.Down {
		w.keysDown[identity] = true
	} else {
		delete(w.keysDown, identity)
	}
	i.ShiftKey = i.ShiftKey || w.keyShift || name == "Shift"
	i.CtrlKey = i.CtrlKey || w.keyCtrl || name == "Control"
	i.AltKey = i.AltKey || w.keyAlt || name == "Alt"
	i.MetaKey = i.MetaKey || w.keyMeta || name == "Meta"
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
			target = w.keyboardTarget()
			if name == "Enter" {
				if dispatchKeyboard("keypress", true, repeat) {
					w.keyDefault(w.keyboardTarget(), i)
				}
			} else if text, ok := printableKey(name); ok {
				if dispatchKeyboard("keypress", true, repeat) && !i.CtrlKey && !i.AltKey && !i.MetaKey {
					target = w.keyboardTarget()
					w.editText(target, text, "insertText")
				} else if i.CtrlKey || i.MetaKey {
					w.keyDefault(w.keyboardTarget(), i)
				}
			} else {
				target = w.keyboardTarget()
				w.keyDefault(target, i)
			}
		}
	} else {
		accepted := dispatchKeyboard("keyup", true, false)
		if name == "Shift" {
			w.keyShift = false
		}
		if name == "Control" {
			w.keyCtrl = false
		}
		if name == "Alt" {
			w.keyAlt = false
		}
		if name == "Meta" {
			w.keyMeta = false
		}
		target = w.keyboardTarget()
		if accepted && name == " " && target != nil && (target.Is(atom.Button) || target.Is(atom.Summary) || target.Is(atom.Input) && (inputType(target) == "checkbox" || inputType(target) == "radio")) {
			w.trustedClick(target)
		}
	}
	if i.Down {
		if name == "Shift" {
			w.keyShift = true
		}
		if name == "Control" {
			w.keyCtrl = true
		}
		if name == "Alt" {
			w.keyAlt = true
		}
		if name == "Meta" {
			w.keyMeta = true
		}
	}
	return nil
}

func (w *Window) keyboardTarget() *dom.Node {
	if w.doc.focused != nil {
		return w.doc.focused
	}
	if b := w.doc.n; b != nil && b.LastChild != nil && b.LastChild.Is(atom.Html) {
		for c := b.LastChild.FirstChild; c != nil; c = c.NextSibling {
			if c.Is(atom.Body) {
				return c
			}
		}
	}
	return w.doc.n
}

func (w *Window) controlNode(n *dom.Node) *node { return w.obj(n).(based).base() }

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
	if key == "Enter" {
		return 13
	}
	if len(key) == 1 && key[0] < utf8.RuneSelf {
		return uint32(key[0])
	}
	return 0
}

func lineBoundary(s string, offset uint32, toEnd bool) uint32 {
	units, start := uint32(0), uint32(0)
	for _, r := range s {
		width := uint32(utf16.RuneLen(r))
		if r == '\n' {
			if units < offset {
				start = units + width
			} else if !toEnd {
				return start
			} else {
				return units
			}
		}
		units += width
	}
	if toEnd {
		return units
	}
	return start
}

func (w *Window) inputEvent(n *dom.Node, typ, inputType string, data *string, cancelable bool) bool {
	e := &inputEvent{uiEvent: uiEvent{event: event{w: w}}, i: api.InputEventInit{InputType: inputType, Data: data}}
	e.initUI(typ, api.UIEventInit{EventInit: api.EventInit{Bubbles: true, Cancelable: cancelable, Composed: true}, View: w})
	e.Event.Trusted, e.Event.Host = true, e
	ok, _ := w.dispatch(&e.Event, n, n)
	return ok
}

// typable reports whether the user can type into the control. That is more than
// selectable, as scripts may not see the selection of email and number inputs.
func (w *Window) typable(n *dom.Node) bool {
	if n == nil || n.Document() != w.doc.n || disabled(n) || n.HasAttributeNS("", "readonly") {
		return false
	}
	if n.Is(atom.Textarea) {
		return true
	}
	kind := inputType(n)
	return n.Is(atom.Input) && (selectableInputType(kind) || kind == "email" || kind == "number")
}

// typed is what the user sees in the control: the text before sanitization, so
// that "1." can become "1.5" in a number input whose value is empty meanwhile.
func (n *node) typed() (text string, start, end uint32) {
	s := n.state()
	text = n.Value()
	if s.dirty {
		text = s.value
	}
	size := uint32(dom.Units(text))
	return text, min(s.start, size), min(s.end, size)
}

func (w *Window) editText(n *dom.Node, data string, inputType string) {
	if !w.typable(n) {
		return
	}
	var d *string
	if data != "" {
		d = &data
	}
	if !w.inputEvent(n, "beforeinput", inputType, d, true) || !w.typable(n) {
		return
	}
	v := w.controlNode(n)
	text, from, to := v.typed()
	if inputType == "deleteContentBackward" && from == to && from > 0 {
		from = previousGrapheme(text, from)
	}
	if inputType == "deleteContentForward" && from == to && int(to) < dom.Units(text) {
		to = nextGrapheme(text, to)
	}
	if inputType == "insertText" && v.MaxLength() >= 0 && int32(dom.Units(text)-int(to-from)+dom.Units(data)) > v.MaxLength() {
		return
	}
	if from == to && data == "" {
		return
	}
	// Set the state directly: SetRangeText queues select events.
	s := v.state()
	s.value = replaceUTF16(text, from, to, data)
	s.dirty, s.edited = true, true
	s.start = from + uint32(dom.Units(data))
	s.end, s.direction = s.start, "none"
	n.Changed()
	w.inputEvent(n, "input", inputType, d, false)
}

func previousGrapheme(s string, end uint32) uint32 {
	pos, last := uint32(0), uint32(0)
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		next := pos + uint32(dom.Units(g.Str()))
		if next >= end {
			return pos
		}
		last, pos = pos, next
	}
	return last
}
func nextGrapheme(s string, start uint32) uint32 {
	pos := uint32(0)
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		next := pos + uint32(dom.Units(g.Str()))
		if next > start {
			return next
		}
		pos = next
	}
	return start
}
func replaceUTF16(s string, from, to uint32, insert string) string {
	byteAt := func(offset uint32) int {
		if offset == 0 {
			return 0
		}
		units := uint32(0)
		for i, r := range s {
			units += uint32(utf16.RuneLen(r))
			if units >= offset {
				return i + utf8.RuneLen(r)
			}
		}
		return len(s)
	}
	a, b := byteAt(from), byteAt(to)
	if b < a {
		b = a
	}
	return s[:a] + insert + s[b:]
}

func (w *Window) commitChange(n *dom.Node) {
	if n == nil || !(n.Is(atom.Input) || n.Is(atom.Textarea)) {
		return
	}
	v := w.controlNode(n)
	s := v.state()
	if !s.edited {
		return
	}
	s.edited = false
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
		if v := w.controlNode(n); v.selectable() {
			a, b, dir := v.selection()
			if a != b {
				if !i.ShiftKey {
					_ = v.SetSelectionRange(a, a, idl.Some("none"))
				} else {
					anchor, caret := a, b
					if dir == "backward" {
						anchor, caret = b, a
					}
					caret = previousGrapheme(v.Value(), caret)
					if caret <= anchor {
						_ = v.SetSelectionRange(caret, anchor, idl.Some("backward"))
					} else {
						_ = v.SetSelectionRange(anchor, caret, idl.Some("forward"))
					}
				}
			} else if a > 0 {
				p := previousGrapheme(v.Value(), a)
				if i.ShiftKey {
					_ = v.SetSelectionRange(p, a, idl.Some("backward"))
				} else {
					_ = v.SetSelectionRange(p, p, idl.Some("none"))
				}
			}
		}
	case "ArrowRight":
		if n.Is(atom.Input) && inputType(n) == "radio" {
			w.moveRadio(n, true)
		}
		if n.Is(atom.Select) {
			w.moveSelect(n, true)
		}
		if v := w.controlNode(n); v.selectable() {
			a, b, dir := v.selection()
			if a != b {
				if !i.ShiftKey {
					_ = v.SetSelectionRange(b, b, idl.Some("none"))
				} else {
					anchor, caret := a, b
					if dir == "backward" {
						anchor, caret = b, a
					}
					caret = nextGrapheme(v.Value(), caret)
					if caret >= anchor {
						_ = v.SetSelectionRange(anchor, caret, idl.Some("forward"))
					} else {
						_ = v.SetSelectionRange(caret, anchor, idl.Some("backward"))
					}
				}
			} else if b < uint32(dom.Units(v.Value())) {
				p := nextGrapheme(v.Value(), b)
				if i.ShiftKey {
					_ = v.SetSelectionRange(b, p, idl.Some("forward"))
				} else {
					_ = v.SetSelectionRange(p, p, idl.Some("none"))
				}
			}
		}
	case "Home", "End":
		if v := w.controlNode(n); v.selectable() {
			start, end, dir := v.selection()
			caret := end
			if dir == "backward" {
				caret = start
			}
			pos := uint32(0)
			if i.Key == "End" {
				pos = uint32(dom.Units(v.Value()))
			}
			if n.Is(atom.Textarea) {
				pos = lineBoundary(v.Value(), caret, i.Key == "End")
			}
			if i.ShiftKey {
				anchor := start
				if dir == "backward" {
					anchor = end
				}
				direction := "forward"
				if pos < anchor {
					direction = "backward"
				}
				_ = v.SetSelectionRange(min(anchor, pos), max(anchor, pos), idl.Some(direction))
			} else {
				_ = v.SetSelectionRange(pos, pos, idl.Some("none"))
			}
		}
	case "a", "A":
		if i.CtrlKey || i.MetaKey {
			if v := w.controlNode(n); v.selectable() {
				_ = v.SetSelectionRange(0, uint32(dom.Units(v.Value())), idl.Some("forward"))
			}
		}
	case "Enter":
		if n.Is(atom.Textarea) {
			w.editText(n, "\n", "insertLineBreak")
			return
		}
		if n.Is(atom.Button) || n.Is(atom.A) && n.HasAttributeNS("", "href") {
			w.trustedClick(n)
			return
		}
		w.commitChange(n)
		if n.Is(atom.Input) && slices.Contains([]string{"submit", "button", "image", "reset"}, inputType(n)) {
			w.trustedClick(n)
			return
		}
		if f := formOwner(n); f != nil && n.Is(atom.Input) && implicitSubmitInput(inputType(n)) {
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

func implicitSubmitInput(t string) bool {
	return t == "text" || t == "search" || t == "url" || t == "tel" || t == "email" || t == "password" || t == "number"
}

func (w *Window) focusNext(current *dom.Node, backwards bool) {
	type entry struct {
		n     *dom.Node
		tab   int32
		order int
	}
	var list []entry
	order := 0
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == dom.ElementNode {
				tab, focusable := tabOrder(c)
				if focusable && tab >= 0 && !disabled(c) && !inert(c) {
					visible, err := w.view().CheckVisibility(c, false, true)
					if err == nil && !visible {
						continue
					}
					list = append(list, entry{c, tab, order})
					order++
				}
			}
			if c.Is(atom.Slot) {
				slot, ok := w.obj(c).(api.HTMLSlotElement)
				if ok {
					nodes, err := slot.AssignedElements(api.AssignedNodesOptions{Flatten: true})
					if err == nil && len(nodes) > 0 {
						for _, node := range nodes {
							assigned := domNode(node)
							if tab, focusable := tabOrder(assigned); focusable && tab >= 0 && !disabled(assigned) && !inert(assigned) {
								visible, err := w.view().CheckVisibility(assigned, false, true)
								if err != nil || visible {
									list = append(list, entry{assigned, tab, order})
									order++
								}
							}
							walk(assigned)
						}
						continue
					}
				}
			}
			if c.Wrapper != nil {
				if host, ok := c.Wrapper.(api.Element); ok {
					if sr := host.ShadowRoot(); sr != nil {
						walk(domNode(sr))
						continue
					}
				}
			}
			walk(c)
		}
	}
	walk(w.doc.n)
	sort.SliceStable(list, func(i, j int) bool {
		if (list[i].tab > 0) != (list[j].tab > 0) {
			return list[i].tab > 0
		}
		if list[i].tab > 0 && list[i].tab != list[j].tab {
			return list[i].tab < list[j].tab
		}
		return list[i].order < list[j].order
	})
	if len(list) == 0 {
		w.focus(nil)
		return
	}
	idx := -1
	for i, e := range list {
		if e.n == current {
			idx = i
			break
		}
	}
	if backwards {
		if idx <= 0 {
			w.focus(nil)
		} else {
			w.focus(list[idx-1].n)
		}
	} else if idx < 0 {
		w.focus(list[0].n)
	} else if idx+1 >= len(list) {
		w.focus(nil)
	} else {
		w.focus(list[idx+1].n)
	}
}

func tabOrder(n *dom.Node) (int32, bool) {
	if v, ok := n.GetAttributeNS("", "tabindex"); ok {
		x, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
		return int32(x), err == nil
	}
	switch n.DataAtom {
	case atom.A, atom.Area:
		if n.HasAttributeNS("", "href") {
			return 0, true
		}
	case atom.Button, atom.Frame, atom.Iframe, atom.Input, atom.Object, atom.Select, atom.Textarea:
		if !(n.Is(atom.Input) && inputType(n) == "hidden") {
			return 0, true
		}
	case atom.Summary:
		if n.Parent != nil && n.Parent.Is(atom.Details) && child(n.Parent, atom.Summary) == n {
			return 0, true
		}
	}
	if getAttr(n, "contenteditable") == "true" {
		return 0, true
	}
	return -1, false
}

func inert(n *dom.Node) bool {
	for p := n; p != nil; p = inputParent(p) {
		if p.HasAttributeNS("", "inert") {
			return true
		}
	}
	return false
}

func (w *Window) implicitSubmit(f *dom.Node) {
	fm := w.obj(f).(*form)
	for _, n := range fm.controls() {
		if isSubmit(n) {
			if !disabled(n) {
				w.trustedClick(n)
			}
			return
		}
	}
	count := 0
	for _, n := range fm.controls() {
		if n.Is(atom.Input) && implicitSubmitInput(inputType(n)) && !disabled(n) {
			count++
		}
	}
	if count != 1 {
		return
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
			for step := 1; step < len(group); step++ {
				j := i + step
				if !forward {
					j = i - step
				}
				j = (j%len(group) + len(group)) % len(group)
				if disabled(group[j]) {
					continue
				}
				w.focus(group[j])
				w.trustedClick(group[j])
				return
			}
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
