package selector

import "github.com/AriT93/bobo/engine/css/syntax"

// Namespace URIs with special meaning in selectors.
const (
	HTMLNamespace = "http://www.w3.org/1999/xhtml"
	XMLNamespace  = "http://www.w3.org/XML/1998/namespace"
)

// Container is a node whose element children can be walked: a document, a
// document fragment, a shadow root or an element.
type Container interface {
	// FirstElement returns the first element child, or nil.
	FirstElement() Element
}

// Element is what matching needs from a DOM element. Implementations must be
// comparable, with one value per element, and must return a plain nil rather
// than a nil pointer in an interface.
type Element interface {
	Container
	// ParentElement returns nil at the root of a tree.
	ParentElement() Element
	PreviousElement() Element
	NextElement() Element
	LocalName() string
	Namespace() string
	// IsHTML reports whether this is an HTML element in an HTML document.
	// Names then compare without case.
	IsHTML() bool
	// Attr returns an attribute by namespace and local name.
	Attr(namespace, name string) (string, bool)
	// EachAttr calls f for each attribute until f returns false.
	EachAttr(f func(namespace, name, value string) bool)
	// IsEmpty reports whether there are no element children and no text.
	IsEmpty() bool
	States() State
	// ShadowHost returns the host when the element's root is a shadow root.
	ShadowHost() Element
	// AssignedSlot returns the slot the element is assigned to, or nil.
	AssignedSlot() Element
}

// CustomStater is implemented by elements with a CustomStateSet.
type CustomStater interface{ HasCustomState(name string) bool }

// FormAssociated reports whether an element is a form-associated custom
// element, which participates in enabled/disabled state matching.
type FormAssociated interface{ FormAssociated() bool }

// Directioner is implemented by elements that know their directionality.
// Without it, dir="auto" counts as left to right, since resolving it needs
// the text.
type Directioner interface{ Direction() string }

// Rooter lets a DOM tell the document element from a detached one. Without
// it, any element that has no parent and no shadow host matches :root.
type Rooter interface{ IsRoot() bool }

// State is a set of element states that pseudo-classes test.
type State uint64

// Element states. StateLink covers :link and :any-link. There is no state for
// :visited, which never matches.
const (
	StateHover State = 1 << iota
	StateActive
	StateFocus
	StateFocusVisible
	StateFocusWithin
	StateTarget
	StateLink
	StateEnabled
	StateDisabled
	StateChecked
	StateIndeterminate
	StateDefault
	StateRequired
	StateOptional
	StateReadWrite
	StatePlaceholderShown
	StateValid
	StateInvalid
	StateInRange
	StateOutOfRange
	StateUserValid
	StateUserInvalid
	StateAutofill
	StateDefined
	StateOpen
	StateModal
	StatePopoverOpen
	StateFullscreen
	StatePictureInPicture
	StatePlaying
	StatePaused
	StateSeeking
	StateBuffering
	StateStalled
	StateMuted
	StateVolumeLocked
)

var statePseudos = map[string]State{
	"hover": StateHover, "active": StateActive, "focus": StateFocus,
	"focus-visible": StateFocusVisible, "focus-within": StateFocusWithin,
	"target": StateTarget, "link": StateLink, "any-link": StateLink, "-webkit-any-link": StateLink,
	"enabled": StateEnabled, "disabled": StateDisabled, "checked": StateChecked,
	"indeterminate": StateIndeterminate, "default": StateDefault, "required": StateRequired,
	"optional": StateOptional, "read-write": StateReadWrite,
	"placeholder-shown": StatePlaceholderShown, "valid": StateValid, "invalid": StateInvalid,
	"in-range": StateInRange, "out-of-range": StateOutOfRange, "user-valid": StateUserValid,
	"user-invalid": StateUserInvalid, "autofill": StateAutofill, "-webkit-autofill": StateAutofill,
	"defined": StateDefined, "open": StateOpen, "modal": StateModal,
	"popover-open": StatePopoverOpen, "fullscreen": StateFullscreen,
	"-webkit-full-screen": StateFullscreen, "picture-in-picture": StatePictureInPicture,
	"playing": StatePlaying, "paused": StatePaused, "seeking": StateSeeking,
	"buffering": StateBuffering, "stalled": StateStalled, "muted": StateMuted,
	"volume-locked": StateVolumeLocked,
	// Parsed, but nothing in this engine can be in these states.
	"visited": 0,
}

func attr(el Element, name string) string { v, _ := el.Attr("", name); return v }
func has(el Element, name string) bool    { _, ok := el.Attr("", name); return ok }

// AttrStates derives the states that follow from markup alone. A DOM can use
// it as a base and then add user state, such as focus or a changed checkbox.
func AttrStates(el Element) State {
	s := StateDefined
	if el.Namespace() != HTMLNamespace {
		if el.LocalName() == "a" {
			if has(el, "href") {
				s |= StateLink
			} else if _, ok := el.Attr("http://www.w3.org/1999/xlink", "href"); ok {
				s |= StateLink
			}
		}
		return s
	}
	name := el.LocalName()
	control := false
	switch name {
	case "a", "area":
		if has(el, "href") {
			s |= StateLink
		}
	case "button", "input", "select", "textarea", "fieldset", "optgroup", "option":
		control = true
	case "details", "dialog":
		if has(el, "open") {
			s |= StateOpen
		}
	case "progress":
		if !has(el, "value") {
			s |= StateIndeterminate
		}
	}
	if c, ok := el.(FormAssociated); ok && c.FormAssociated() {
		control = true
	}
	if control {
		if disabled(el, name) {
			s |= StateDisabled
		} else {
			s |= StateEnabled
		}
	}
	mutable := s&StateDisabled == 0 && !has(el, "readonly")
	switch name {
	case "option":
		if has(el, "selected") {
			s |= StateChecked | StateDefault
		}
	case "textarea", "select", "input":
		kind := ""
		if name == "input" {
			kind = syntax.Lower(attr(el, "type"))
		}
		textual := name == "textarea"
		if name == "input" {
			switch kind {
			case "checkbox", "radio":
				if has(el, "checked") {
					s |= StateChecked | StateDefault
				}
			case "hidden", "range", "color", "submit", "image", "reset", "button", "file":
			case "date", "month", "week", "time", "datetime-local":
				if mutable {
					s |= StateReadWrite
				}
			default:
				textual = true
			}
		}
		if textual {
			if mutable {
				s |= StateReadWrite
			}
			blank := name == "textarea" && el.IsEmpty() || name == "input" && attr(el, "value") == ""
			if has(el, "placeholder") && blank {
				s |= StatePlaceholderShown
			}
		}
		switch kind {
		case "hidden", "range", "color", "submit", "image", "reset", "button":
		default:
			if has(el, "required") {
				s |= StateRequired
			} else {
				s |= StateOptional
			}
		}
	}
	if s&StateReadWrite == 0 && editable(el) {
		s |= StateReadWrite
	}
	return s
}

func editable(el Element) bool {
	for ; el != nil; el = el.ParentElement() {
		if v, ok := el.Attr("", "contenteditable"); ok {
			switch syntax.Lower(v) {
			case "", "true", "plaintext-only":
				return true
			case "false":
				return false
			}
		}
	}
	return false
}

func disabled(el Element, name string) bool {
	if has(el, "disabled") {
		return true
	}
	html := func(e Element, name string) bool {
		return e != nil && e.LocalName() == name && e.Namespace() == HTMLNamespace
	}
	if name == "option" {
		p := el.ParentElement()
		return html(p, "optgroup") && has(p, "disabled")
	}
	if name == "optgroup" {
		return false
	}
	// A disabled fieldset disables its descendants, except those in its
	// first legend.
	child := el
	for p := el.ParentElement(); p != nil; child, p = p, p.ParentElement() {
		if !html(p, "fieldset") || !has(p, "disabled") {
			continue
		}
		if !html(child, "legend") {
			return true
		}
		for s := child.PreviousElement(); s != nil; s = s.PreviousElement() {
			if html(s, "legend") {
				return true
			}
		}
	}
	return false
}
