package web

import (
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// event is the Event interface. The other events embed it.
type event struct {
	dom.Event
	w    *Window
	time float64
}

type eventer interface{ ev() *event }

func (e *event) ev() *event         { return e }
func (*event) IDLName() string      { return "Event" }
func (e *event) TimeStamp() float64 { return e.time }

func (e *event) init(typ string, i api.EventInit) {
	e.Event.Type, e.Event.Bubbles, e.Event.Cancelable, e.Event.Composed = typ, i.Bubbles, i.Cancelable, i.Composed
	e.Init, e.time = true, e.w.now()
}

func (e *event) Type() string                   { return e.Event.Type }
func (e *event) Target() api.EventTarget        { return e.w.object(e.Event.Target) }
func (e *event) SrcElement() api.EventTarget    { return e.Target() }
func (e *event) CurrentTarget() api.EventTarget { return e.w.object(e.Event.CurrentTarget) }
func (e *event) EventPhase() uint16             { return uint16(e.Phase) }
func (e *event) CancelBubble() bool             { return e.Stop }
func (e *event) Bubbles() bool                  { return e.Event.Bubbles }
func (e *event) Cancelable() bool               { return e.Event.Cancelable }
func (e *event) ReturnValue() bool              { return !e.Canceled }
func (e *event) DefaultPrevented() bool         { return e.Canceled }
func (e *event) Composed() bool                 { return e.Event.Composed }
func (e *event) IsTrusted() bool                { return e.Trusted }
func (e *event) StopPropagation() error         { e.Stop = true; return nil }
func (e *event) StopImmediatePropagation() error {
	e.Event.StopImmediatePropagation()
	return nil
}
func (e *event) PreventDefault() error { e.Event.PreventDefault(); return nil }
func (e *event) SetCancelBubble(v bool) error {
	e.Stop = e.Stop || v
	return nil
}
func (e *event) SetReturnValue(v bool) error {
	if !v {
		e.Event.PreventDefault()
	}
	return nil
}
func (e *event) ComposedPath() ([]api.EventTarget, error) {
	var out []api.EventTarget
	for _, t := range e.Event.ComposedPath() {
		out = append(out, e.w.object(t))
	}
	return out, nil
}
func (e *event) InitEvent(typ string, bubbles, cancelable bool) error {
	e.reinit(typ, bubbles, cancelable)
	return nil
}

// reinit is the shared part of the init methods. It returns false during a
// dispatch.
func (e *event) reinit(typ string, bubbles, cancelable bool) bool {
	if e.Dispatching {
		return false
	}
	e.Reset()
	e.Event.Type, e.Event.Bubbles, e.Event.Cancelable = typ, bubbles, cancelable
	return true
}

func keepAll(t idl.Trace, vs ...any) {
	for _, v := range vs {
		if v == nil {
			continue
		}
		if n, ok := v.(noder); ok {
			// A node may have no wrapper of its own, but others of its tree.
			n.dom().TraceTo(t)
			continue
		}
		t.Keep(v)
	}
}

type customEvent struct {
	event
	detail idl.Any
}

func (*customEvent) IDLName() string   { return "CustomEvent" }
func (e *customEvent) Detail() idl.Any { return e.detail }
func (e *customEvent) InitCustomEvent(typ string, bubbles, cancelable bool, detail idl.Any) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.detail = detail
	}
	return nil
}

type errorEvent struct {
	event
	message, filename string
	lineno, colno     uint32
	value             idl.Any
}

func (*errorEvent) IDLName() string    { return "ErrorEvent" }
func (e *errorEvent) Message() string  { return e.message }
func (e *errorEvent) Filename() string { return e.filename }
func (e *errorEvent) Lineno() uint32   { return e.lineno }
func (e *errorEvent) Colno() uint32    { return e.colno }
func (e *errorEvent) Error() idl.Any   { return e.value }

type promiseEvent struct {
	event
	promise, reason idl.Any
}

func (*promiseEvent) IDLName() string    { return "PromiseRejectionEvent" }
func (e *promiseEvent) Promise() idl.Any { return e.promise }
func (e *promiseEvent) Reason() idl.Any  { return e.reason }

type submitEvent struct {
	event
	submitter api.HTMLElement
}

func (*submitEvent) IDLName() string              { return "SubmitEvent" }
func (e *submitEvent) Submitter() api.HTMLElement { return e.submitter }
func (e *submitEvent) TraceJS(t idl.Trace)        { e.Event.TraceJS(t); keepAll(t, e.submitter) }

type toggleEvent struct {
	event
	i api.ToggleEventInit
}

func (*toggleEvent) IDLName() string       { return "ToggleEvent" }
func (e *toggleEvent) OldState() string    { return e.i.OldState }
func (e *toggleEvent) NewState() string    { return e.i.NewState }
func (e *toggleEvent) Source() api.Element { return e.i.Source }
func (e *toggleEvent) TraceJS(t idl.Trace) { e.Event.TraceJS(t); keepAll(t, e.i.Source) }

type popStateEvent struct {
	event
	i api.PopStateEventInit
}

func (*popStateEvent) IDLName() string               { return "PopStateEvent" }
func (e *popStateEvent) State() idl.Any              { return e.i.State }
func (e *popStateEvent) HasUAVisualTransition() bool { return e.i.HasUAVisualTransition }

type hashChangeEvent struct {
	event
	i api.HashChangeEventInit
}

func (*hashChangeEvent) IDLName() string  { return "HashChangeEvent" }
func (e *hashChangeEvent) OldURL() string { return e.i.OldURL }
func (e *hashChangeEvent) NewURL() string { return e.i.NewURL }

type pageTransitionEvent struct {
	event
	i api.PageTransitionEventInit
}

func (*pageTransitionEvent) IDLName() string   { return "PageTransitionEvent" }
func (e *pageTransitionEvent) Persisted() bool { return e.i.Persisted }

type mediaQueryListEvent struct {
	event
	i api.MediaQueryListEventInit
}

func (*mediaQueryListEvent) IDLName() string { return "MediaQueryListEvent" }
func (e *mediaQueryListEvent) Media() string { return e.i.Media }
func (e *mediaQueryListEvent) Matches() bool { return e.i.Matches }

type beforeUnloadEvent struct {
	event
	text string
}

func (*beforeUnloadEvent) IDLName() string                        { return "BeforeUnloadEvent" }
func (e *beforeUnloadEvent) BeforeUnloadEventReturnValue() string { return e.text }
func (e *beforeUnloadEvent) BeforeUnloadEventSetReturnValue(s string) error {
	e.text = s
	return nil
}

type messageEvent struct {
	event
	i api.MessageEventInit
}

func (*messageEvent) IDLName() string       { return "MessageEvent" }
func (e *messageEvent) Data() idl.Any       { return e.i.Data }
func (e *messageEvent) Origin() string      { return e.i.Origin }
func (e *messageEvent) LastEventId() string { return e.i.LastEventId }
func (e *messageEvent) Source() api.Window  { return e.i.Source }

type storageEvent struct {
	event
	i api.StorageEventInit
}

func (*storageEvent) IDLName() string            { return "StorageEvent" }
func (e *storageEvent) Key() *string             { return e.i.Key }
func (e *storageEvent) OldValue() *string        { return e.i.OldValue }
func (e *storageEvent) NewValue() *string        { return e.i.NewValue }
func (e *storageEvent) Url() string              { return e.i.Url }
func (e *storageEvent) StorageArea() api.Storage { return e.i.StorageArea }
func (e *storageEvent) TraceJS(t idl.Trace)      { e.Event.TraceJS(t); keepAll(t, e.i.StorageArea) }
func (e *storageEvent) InitStorageEvent(typ string, bubbles, cancelable bool, key, old, value *string, url string, area api.Storage) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.i = api.StorageEventInit{Key: key, OldValue: old, NewValue: value, Url: url, StorageArea: area}
	}
	return nil
}

type uiEvent struct {
	event
	view   api.Window
	detail int32
	which  uint32
}

func (*uiEvent) IDLName() string    { return "UIEvent" }
func (e *uiEvent) View() api.Window { return e.view }
func (e *uiEvent) Detail() int32    { return e.detail }
func (e *uiEvent) Which() uint32    { return e.which }
func (e *uiEvent) initUI(typ string, i api.UIEventInit) {
	e.init(typ, i.EventInit)
	e.view, e.detail, e.which = i.View, i.Detail, i.Which
}
func (e *uiEvent) InitUIEvent(typ string, bubbles, cancelable bool, view api.Window, detail int32) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.view, e.detail = view, detail
	}
	return nil
}

type focusEvent struct{ uiEvent }

func (*focusEvent) IDLName() string                  { return "FocusEvent" }
func (e *focusEvent) RelatedTarget() api.EventTarget { return e.w.object(e.Related) }

type inputEvent struct {
	uiEvent
	i api.InputEventInit
}

func (*inputEvent) IDLName() string     { return "InputEvent" }
func (e *inputEvent) Data() *string     { return e.i.Data }
func (e *inputEvent) IsComposing() bool { return e.i.IsComposing }
func (e *inputEvent) InputType() string { return e.i.InputType }

// modifiers is what mouse and keyboard events share.
type modifiers struct{ m api.EventModifierInit }

func (e *modifiers) CtrlKey() bool  { return e.m.CtrlKey }
func (e *modifiers) ShiftKey() bool { return e.m.ShiftKey }
func (e *modifiers) AltKey() bool   { return e.m.AltKey }
func (e *modifiers) MetaKey() bool  { return e.m.MetaKey }
func (e *modifiers) GetModifierState(key string) (bool, error) {
	return map[string]bool{
		"Control": e.m.CtrlKey, "Shift": e.m.ShiftKey, "Alt": e.m.AltKey, "Meta": e.m.MetaKey, "AltGraph": e.m.ModifierAltGraph,
		"CapsLock": e.m.ModifierCapsLock, "Fn": e.m.ModifierFn, "FnLock": e.m.ModifierFnLock, "Hyper": e.m.ModifierHyper,
		"NumLock": e.m.ModifierNumLock, "ScrollLock": e.m.ModifierScrollLock, "Super": e.m.ModifierSuper,
		"Symbol": e.m.ModifierSymbol, "SymbolLock": e.m.ModifierSymbolLock,
	}[key], nil
}

type keyboardEvent struct {
	uiEvent
	modifiers
	i api.KeyboardEventInit
}

func (*keyboardEvent) IDLName() string     { return "KeyboardEvent" }
func (e *keyboardEvent) Key() string       { return e.i.Key }
func (e *keyboardEvent) Code() string      { return e.i.Code }
func (e *keyboardEvent) Location() uint32  { return e.i.Location }
func (e *keyboardEvent) Repeat() bool      { return e.i.Repeat }
func (e *keyboardEvent) IsComposing() bool { return e.i.IsComposing }
func (e *keyboardEvent) CharCode() uint32  { return e.i.CharCode }
func (e *keyboardEvent) KeyCode() uint32   { return e.i.KeyCode }
func (e *keyboardEvent) InitKeyboardEvent(typ string, bubbles, cancelable bool, view api.Window, key string, location uint32, ctrl, alt, shift, meta bool) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.view, e.i.Key, e.i.Location = view, key, location
		e.m = api.EventModifierInit{CtrlKey: ctrl, AltKey: alt, ShiftKey: shift, MetaKey: meta}
	}
	return nil
}

type mouseEvent struct {
	uiEvent
	modifiers
	i api.MouseEventInit
}

func (*mouseEvent) IDLName() string                  { return "MouseEvent" }
func (e *mouseEvent) ScreenX() int32                 { return e.i.ScreenX }
func (e *mouseEvent) ScreenY() int32                 { return e.i.ScreenY }
func (e *mouseEvent) ClientX() int32                 { return e.i.ClientX }
func (e *mouseEvent) ClientY() int32                 { return e.i.ClientY }
func (e *mouseEvent) LayerX() int32                  { return e.i.ClientX }
func (e *mouseEvent) LayerY() int32                  { return e.i.ClientY }
func (e *mouseEvent) Button() int16                  { return e.i.Button }
func (e *mouseEvent) Buttons() uint16                { return e.i.Buttons }
func (e *mouseEvent) RelatedTarget() api.EventTarget { return e.w.object(e.Related) }
func (e *mouseEvent) initMouse(typ string, i api.MouseEventInit) {
	e.initUI(typ, i.UIEventInit)
	e.Related, e.m, e.i = domTarget(i.RelatedTarget), i.EventModifierInit, i
	e.i.RelatedTarget = nil
	e.Click = typ == "click"
}
func (e *mouseEvent) InitMouseEvent(typ string, bubbles, cancelable bool, view api.Window, detail, sx, sy, cx, cy int32, ctrl, alt, shift, meta bool, button int16, related api.EventTarget) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.view, e.detail, e.Related = view, detail, domTarget(related)
		e.i.ScreenX, e.i.ScreenY, e.i.ClientX, e.i.ClientY, e.i.Button = sx, sy, cx, cy, button
		e.m = api.EventModifierInit{CtrlKey: ctrl, AltKey: alt, ShiftKey: shift, MetaKey: meta}
		e.Click = typ == "click"
	}
	return nil
}

type wheelEvent struct {
	mouseEvent
	wi api.WheelEventInit
}

func (*wheelEvent) IDLName() string     { return "WheelEvent" }
func (e *wheelEvent) DeltaX() float64   { return e.wi.DeltaX }
func (e *wheelEvent) DeltaY() float64   { return e.wi.DeltaY }
func (e *wheelEvent) DeltaZ() float64   { return e.wi.DeltaZ }
func (e *wheelEvent) DeltaMode() uint32 { return e.wi.DeltaMode }
func (e *wheelEvent) Momentum() bool    { return e.wi.Momentum }

type pointerEvent struct {
	mouseEvent
	pi api.PointerEventInit
}

func (*pointerEvent) IDLName() string               { return "PointerEvent" }
func (e *pointerEvent) PointerId() int32            { return e.pi.PointerId }
func (e *pointerEvent) Width() float64              { return e.pi.Width }
func (e *pointerEvent) Height() float64             { return e.pi.Height }
func (e *pointerEvent) Pressure() float32           { return e.pi.Pressure }
func (e *pointerEvent) TangentialPressure() float32 { return e.pi.TangentialPressure }
func (e *pointerEvent) TiltX() int32                { return e.pi.TiltX.Value }
func (e *pointerEvent) TiltY() int32                { return e.pi.TiltY.Value }
func (e *pointerEvent) Twist() int32                { return e.pi.Twist }
func (e *pointerEvent) AltitudeAngle() float64 {
	if !e.pi.AltitudeAngle.Set {
		return 1.5707963267948966
	}
	return e.pi.AltitudeAngle.Value
}
func (e *pointerEvent) AzimuthAngle() float64     { return e.pi.AzimuthAngle.Value }
func (e *pointerEvent) PointerType() string       { return e.pi.PointerType }
func (e *pointerEvent) IsPrimary() bool           { return e.pi.IsPrimary }
func (e *pointerEvent) PersistentDeviceId() int32 { return e.pi.PersistentDeviceId }
func (e *pointerEvent) GetCoalescedEvents() ([]api.PointerEvent, error) {
	return e.pi.CoalescedEvents, nil
}
func (e *pointerEvent) GetPredictedEvents() ([]api.PointerEvent, error) {
	return e.pi.PredictedEvents, nil
}
func (e *pointerEvent) TraceJS(t idl.Trace) {
	e.Event.TraceJS(t)
	for _, v := range append(e.pi.CoalescedEvents[:len(e.pi.CoalescedEvents):len(e.pi.CoalescedEvents)], e.pi.PredictedEvents...) {
		t.Keep(v)
	}
}

type compositionEvent struct {
	uiEvent
	data string
}

func (*compositionEvent) IDLName() string { return "CompositionEvent" }
func (e *compositionEvent) Data() string  { return e.data }
func (e *compositionEvent) InitCompositionEvent(typ string, bubbles, cancelable bool, view api.Window, data string) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.view, e.data = view, data
	}
	return nil
}

type textEvent struct {
	uiEvent
	data string
}

func (*textEvent) IDLName() string { return "TextEvent" }
func (e *textEvent) Data() string  { return e.data }
func (e *textEvent) InitTextEvent(typ string, bubbles, cancelable bool, view api.Window, data string) error {
	if e.reinit(typ, bubbles, cancelable) {
		e.view, e.data = view, data
	}
	return nil
}

// events makes an event with a constructor.
type events[Init, E any] struct {
	w    *Window
	make func(w *Window, typ string, i Init) E
}

func (s events[Init, E]) New(typ string, i Init) (E, error) { return s.make(s.w, typ, i), nil }

func (w *Window) eventStatics(m map[string]any) {
	b := event{w: w}
	m["Event"] = events[api.EventInit, api.Event]{w, func(w *Window, t string, i api.EventInit) api.Event {
		e := &event{w: w}
		e.init(t, i)
		return e
	}}
	m["CustomEvent"] = events[api.CustomEventInit, api.CustomEvent]{w, func(w *Window, t string, i api.CustomEventInit) api.CustomEvent {
		e := &customEvent{b, i.Detail}
		e.init(t, i.EventInit)
		return e
	}}
	m["ErrorEvent"] = events[api.ErrorEventInit, api.ErrorEvent]{w, func(w *Window, t string, i api.ErrorEventInit) api.ErrorEvent {
		e := &errorEvent{b, i.Message, i.Filename, i.Lineno, i.Colno, idl.Undefined{}}
		if i.Error.Set {
			e.value = i.Error.Value
		}
		e.init(t, i.EventInit)
		return e
	}}
	m["PromiseRejectionEvent"] = events[api.PromiseRejectionEventInit, api.PromiseRejectionEvent]{w, func(w *Window, t string, i api.PromiseRejectionEventInit) api.PromiseRejectionEvent {
		e := &promiseEvent{b, i.Promise, idl.Undefined{}}
		if i.Reason.Set {
			e.reason = i.Reason.Value
		}
		e.init(t, i.EventInit)
		return e
	}}
	m["SubmitEvent"] = events[api.SubmitEventInit, api.SubmitEvent]{w, func(w *Window, t string, i api.SubmitEventInit) api.SubmitEvent {
		e := &submitEvent{b, i.Submitter}
		e.init(t, i.EventInit)
		return e
	}}
	m["ToggleEvent"] = events[api.ToggleEventInit, api.ToggleEvent]{w, func(w *Window, t string, i api.ToggleEventInit) api.ToggleEvent {
		e := &toggleEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["PopStateEvent"] = events[api.PopStateEventInit, api.PopStateEvent]{w, func(w *Window, t string, i api.PopStateEventInit) api.PopStateEvent {
		e := &popStateEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["HashChangeEvent"] = events[api.HashChangeEventInit, api.HashChangeEvent]{w, func(w *Window, t string, i api.HashChangeEventInit) api.HashChangeEvent {
		e := &hashChangeEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["PageTransitionEvent"] = events[api.PageTransitionEventInit, api.PageTransitionEvent]{w, func(w *Window, t string, i api.PageTransitionEventInit) api.PageTransitionEvent {
		e := &pageTransitionEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["MediaQueryListEvent"] = events[api.MediaQueryListEventInit, api.MediaQueryListEvent]{w, func(w *Window, t string, i api.MediaQueryListEventInit) api.MediaQueryListEvent {
		e := &mediaQueryListEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["MessageEvent"] = events[api.MessageEventInit, api.MessageEvent]{w, func(w *Window, t string, i api.MessageEventInit) api.MessageEvent {
		e := &messageEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	m["StorageEvent"] = events[api.StorageEventInit, api.StorageEvent]{w, func(w *Window, t string, i api.StorageEventInit) api.StorageEvent {
		e := &storageEvent{b, i}
		e.init(t, i.EventInit)
		return e
	}}
	ui := uiEvent{event: b}
	m["UIEvent"] = events[api.UIEventInit, api.UIEvent]{w, func(w *Window, t string, i api.UIEventInit) api.UIEvent {
		e := &uiEvent{event: b}
		e.initUI(t, i)
		return e
	}}
	m["FocusEvent"] = events[api.FocusEventInit, api.FocusEvent]{w, func(w *Window, t string, i api.FocusEventInit) api.FocusEvent {
		e := &focusEvent{ui}
		e.initUI(t, i.UIEventInit)
		e.Related = domTarget(i.RelatedTarget)
		return e
	}}
	m["InputEvent"] = events[api.InputEventInit, api.InputEvent]{w, func(w *Window, t string, i api.InputEventInit) api.InputEvent {
		e := &inputEvent{ui, i}
		e.initUI(t, i.UIEventInit)
		return e
	}}
	m["KeyboardEvent"] = events[api.KeyboardEventInit, api.KeyboardEvent]{w, func(w *Window, t string, i api.KeyboardEventInit) api.KeyboardEvent {
		e := &keyboardEvent{ui, modifiers{i.EventModifierInit}, i}
		e.initUI(t, i.UIEventInit)
		return e
	}}
	m["CompositionEvent"] = events[api.CompositionEventInit, api.CompositionEvent]{w, func(w *Window, t string, i api.CompositionEventInit) api.CompositionEvent {
		e := &compositionEvent{ui, i.Data}
		e.initUI(t, i.UIEventInit)
		return e
	}}
	m["MouseEvent"] = events[api.MouseEventInit, api.MouseEvent]{w, func(w *Window, t string, i api.MouseEventInit) api.MouseEvent {
		e := &mouseEvent{uiEvent: ui}
		e.initMouse(t, i)
		return e
	}}
	m["WheelEvent"] = events[api.WheelEventInit, api.WheelEvent]{w, func(w *Window, t string, i api.WheelEventInit) api.WheelEvent {
		e := &wheelEvent{mouseEvent{uiEvent: ui}, i}
		e.initMouse(t, i.MouseEventInit)
		return e
	}}
	m["PointerEvent"] = events[api.PointerEventInit, api.PointerEvent]{w, func(w *Window, t string, i api.PointerEventInit) api.PointerEvent {
		e := &pointerEvent{mouseEvent{uiEvent: ui}, i}
		e.initMouse(t, i.MouseEventInit)
		return e
	}}
}

// CreateEvent makes one of the events that the DOM Standard lists.
func (d *document) CreateEvent(name string) (api.Event, error) {
	var e interface {
		api.Event
		eventer
	}
	b := event{w: d.w}
	ui := uiEvent{event: b}
	switch strings.ToLower(name) {
	case "event", "events", "htmlevents", "svgevents":
		e = &b
	case "customevent":
		e = &customEvent{event: b}
	case "beforeunloadevent":
		e = &beforeUnloadEvent{event: b}
	case "compositionevent":
		e = &compositionEvent{uiEvent: ui}
	case "focusevent":
		e = &focusEvent{ui}
	case "hashchangeevent":
		e = &hashChangeEvent{event: b}
	case "keyboardevent":
		e = &keyboardEvent{uiEvent: ui}
	case "messageevent":
		e = &messageEvent{event: b}
	case "mouseevent", "mouseevents":
		e = &mouseEvent{uiEvent: ui}
	case "storageevent":
		e = &storageEvent{event: b}
	case "textevent":
		e = &textEvent{uiEvent: ui}
	case "uievent", "uievents":
		e = &ui
	default:
		return nil, notSupported("the event interface " + name)
	}
	v := e.ev()
	v.time = d.w.now()
	return e, nil
}

func (w *Window) now() float64 {
	// Coarse, as in browsers, and without a clock that scripts can measure with.
	return float64(w.loop.Now().Sub(w.start)/(100*time.Microsecond)) / 10
}
