package web

import (
	"math"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// control is the state of a form control, which its attributes do not show.
type control struct {
	value         string // of a dialog, the return value
	dirty         bool   // value counts, not the attribute
	checked       bool   // or selected
	dirtyChecked  bool
	indeterminate bool
	modal         bool // of a dialog
	start, end    uint32
	direction     string
	custom        string // validity message
	before        []*dom.Node
	wasChecked    bool
	wasUncertain  bool
}

func (n *node) state() *control {
	if n.form == nil {
		n.form = &control{}
	}
	return n.form
}

// stateOf returns the state of a control, or nil if it is all default.
func stateOf(n *dom.Node) *control {
	if b, ok := n.Wrapper.(based); ok {
		return b.base().form
	}
	return nil
}

func getAttr(n *dom.Node, name string) string { v, _ := n.GetAttributeNS("", name); return v }

func listed(n *dom.Node) bool {
	switch n.DataAtom {
	case atom.Button, atom.Fieldset, atom.Input, atom.Object, atom.Output, atom.Select, atom.Textarea:
		return n.NamespaceURI == dom.HTML
	}
	return false
}

func ancestor(n *dom.Node, name atom.Atom) *dom.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(name) {
			return p
		}
	}
	return nil
}

// formOwner finds the form of an element: by the form attribute, by what the
// parser saw, or the nearest one around it.
func formOwner(n *dom.Node) *dom.Node {
	if n.Type != dom.ElementNode || n.NamespaceURI != dom.HTML {
		return nil
	}
	if listed(n) {
		if id, ok := n.GetAttributeNS("", "form"); ok && n.Connected() {
			if f := n.Root().GetElementById(id); f.Is(atom.Form) {
				return f
			}
			return nil
		}
	}
	if !listed(n) && !n.Is(atom.Img) {
		return nil
	}
	if f := n.FormOwner.Value(); f != nil && f.Root() == n.Root() {
		return f
	}
	return ancestor(n, atom.Form)
}

func (n *node) Form() api.HTMLFormElement {
	f := formOwner(n.n)
	switch n.n.DataAtom {
	case atom.Legend:
		if p := n.n.Parent; p.Is(atom.Fieldset) {
			f = formOwner(p)
		}
	case atom.Option:
		if s := selectOf(n.n); s != nil {
			f = formOwner(s)
		}
	case atom.Label:
		if c := n.control(); c != nil {
			f = formOwner(c)
		}
	}
	return as[api.HTMLFormElement](f)
}

func disabled(n *dom.Node) bool {
	switch n.DataAtom {
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Fieldset, atom.Optgroup, atom.Option:
	default:
		return false
	}
	if n.NamespaceURI != dom.HTML {
		return false
	}
	if n.HasAttributeNS("", "disabled") {
		return true
	}
	if n.Is(atom.Option) {
		return n.Parent.Is(atom.Optgroup) && n.Parent.HasAttributeNS("", "disabled")
	}
	for c, p := n, n.Parent; p != nil; c, p = p, p.Parent {
		if p.Is(atom.Fieldset) && p.HasAttributeNS("", "disabled") && !(c.Is(atom.Legend) && child(p, atom.Legend) == c) {
			return true
		}
	}
	return false
}

func (n *node) FormAction() string {
	if v := n.attr("formaction"); v != "" {
		return n.ReflectURL(js.USVString(v))
	}
	return n.n.Document().Info.URL
}

func (n *node) Type() string {
	if n.n.Is(atom.Output) {
		return "output"
	}
	switch v := lower(n.attr("type")); v { // of a button
	case "reset", "button":
		return v
	}
	return "submit"
}
func (n *node) Autocomplete() string { return n.attr("autocomplete") }

// inputTypes are the types of input elements.
var inputTypes = strings.Fields("hidden text search tel url email password date month week time datetime-local number range color checkbox radio file submit image reset button")

func inputType(n *dom.Node) string {
	if v := lower(getAttr(n, "type")); slices.Contains(inputTypes, v) {
		return v
	}
	return "text"
}

// sanitize is the value sanitization algorithm.
func sanitize(n *dom.Node, v string) string {
	strip := func() string { return strings.NewReplacer("\n", "", "\r", "").Replace(v) }
	valid := func(re *regexp.Regexp) string {
		if re.MatchString(v) {
			return v
		}
		return ""
	}
	switch inputType(n) {
	case "text", "search", "tel", "password":
		return strip()
	case "url":
		return strings.Trim(strip(), " \t\f")
	case "email":
		return strings.Trim(strip(), " \t\f")
	case "number":
		if !validNumber(v) {
			return ""
		}
	case "range":
		f, lo, hi := bind.ParseFloat(v), numberAttr(n, "min", 0), numberAttr(n, "max", 100)
		if !validNumber(v) {
			f = lo + (hi-lo)/2
		}
		f = max(lo, min(f, hi))
		return strconv.FormatFloat(f, 'g', -1, 64)
	case "color":
		if colorRE.MatchString(v) {
			return lower(v)
		}
		return "#000000"
	case "date":
		return valid(dateRE)
	case "month":
		return valid(monthRE)
	case "week":
		return valid(weekRE)
	case "time":
		return valid(timeRE)
	}
	return v
}

var (
	colorRE  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	dateRE   = regexp.MustCompile(`^\d{4,}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
	monthRE  = regexp.MustCompile(`^\d{4,}-(0[1-9]|1[0-2])$`)
	weekRE   = regexp.MustCompile(`^\d{4,}-W(0[1-9]|[1-4]\d|5[0-3])$`)
	timeRE   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,3})?)?$`)
	numberRE = regexp.MustCompile(`^-?(\d+(\.\d+)?|\.\d+)([eE][-+]?\d+)?$`)
)

func validNumber(s string) bool { return numberRE.MatchString(s) }

func numberAttr(n *dom.Node, name string, def float64) float64 {
	if v := getAttr(n, name); validNumber(v) {
		return bind.ParseFloat(v)
	}
	return def
}

// controlValue is the value of a control.
func controlValue(n *dom.Node) string {
	s := stateOf(n)
	switch n.DataAtom {
	case atom.Textarea:
		if s != nil && s.dirty {
			return s.value
		}
		return newlines(childText(n))
	case atom.Input:
		v, ok := n.GetAttributeNS("", "value")
		switch inputType(n) {
		case "hidden", "submit", "image", "reset", "button":
			return v
		case "checkbox", "radio":
			if !ok {
				return "on"
			}
			return v
		case "file":
			return ""
		}
		if s != nil && s.dirty {
			v = s.value
		}
		return sanitize(n, v)
	case atom.Output:
		return n.TextContent()
	case atom.Select:
		for _, o := range selectOptions(n) {
			if isSelected(o) {
				return optionValue(o)
			}
		}
		return ""
	}
	return getAttr(n, "value")
}

func newlines(s string) string { return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s) }

func (n *node) Value() string {
	if n.n.Type == dom.AttributeNode {
		return n.n.Value()
	}
	return controlValue(n.n)
}

func (n *node) SetValue(v string) error {
	s := n.state()
	switch {
	case n.n.Type == dom.AttributeNode:
		n.n.SetValue(v)
		return nil
	case n.n.Is(atom.Output):
		if !s.dirty {
			s.dirty, s.value = true, n.n.TextContent()
		}
		n.n.SetTextContent(v)
		return nil
	}
	switch inputType(n.n) {
	case "hidden", "submit", "image", "reset", "button", "checkbox", "radio":
		n.set("value", v)
		return nil
	case "file":
		if v != "" {
			return ex(dom.InvalidStateError)
		}
		return nil
	}
	old := n.Value()
	s.dirty, s.value = true, sanitize(n.n, v)
	if s.value != old {
		s.start = uint32(dom.Units(s.value))
		s.end, s.direction = s.start, "none"
		n.n.Changed()
	}
	return nil
}

func (n *node) DefaultValue() string { // of an output element
	if s := n.form; s != nil && s.dirty {
		return s.value
	}
	return n.n.TextContent()
}
func (n *node) SetDefaultValue(v string) error {
	if s := n.form; s != nil && s.dirty {
		s.value = v
		return nil
	}
	n.n.SetTextContent(v)
	return nil
}

func isChecked(n *dom.Node) bool {
	if s := stateOf(n); s != nil && s.dirtyChecked {
		return s.checked
	}
	return n.HasAttributeNS("", "checked")
}

func (n *node) Checked() bool { return isChecked(n.n) }
func (n *node) SetChecked(v bool) error {
	s := n.state()
	s.checked, s.dirtyChecked = v, true
	n.n.Changed()
	if v && inputType(n.n) == "radio" {
		n.w.uncheck(n.n)
	}
	return nil
}

// radios lists the other buttons of a radio group.
func radios(n *dom.Node) (out []*dom.Node) {
	name := getAttr(n, "name")
	if name == "" {
		return nil
	}
	f, r := formOwner(n), n.Root()
	for v := r; v != nil; v = v.Next(r) {
		if v != n && v.Is(atom.Input) && inputType(v) == "radio" && getAttr(v, "name") == name && formOwner(v) == f {
			out = append(out, v)
		}
	}
	return out
}

func (w *Window) uncheck(n *dom.Node) {
	for _, v := range radios(n) {
		s := w.obj(v).(*node).state()
		s.checked, s.dirtyChecked = false, true
	}
}

func (n *node) Indeterminate() bool { return n.state().indeterminate }
func (n *node) SetIndeterminate(v bool) error {
	n.state().indeterminate = v
	n.n.Changed()
	return nil
}

func (n *node) List() api.HTMLDataListElement {
	if id := n.attr("list"); id != "" {
		if d := n.n.Root().GetElementById(id); d.Is(atom.Datalist) {
			return as[api.HTMLDataListElement](d)
		}
	}
	return nil
}

func (n *node) limit(name string) int32 {
	if v := bind.ParseInteger(n.attr(name)); v >= 0 && v < 1<<31 {
		return int32(v)
	}
	return -1
}
func (n *node) setLimit(name string, v int32) error {
	if v < 0 {
		return ex(dom.IndexSizeError)
	}
	n.set(name, strconv.Itoa(int(v)))
	return nil
}
func (n *node) MaxLength() int32           { return n.limit("maxlength") }
func (n *node) SetMaxLength(v int32) error { return n.setLimit("maxlength", v) }
func (n *node) MinLength() int32           { return n.limit("minlength") }
func (n *node) SetMinLength(v int32) error { return n.setLimit("minlength", v) }

func (n *node) numeric() bool {
	t := inputType(n.n)
	return t == "number" || t == "range"
}
func (n *node) ValueAsNumber() float64 {
	if !n.numeric() {
		return math.NaN()
	}
	return bind.ParseFloat(n.Value())
}
func (n *node) SetValueAsNumber(v float64) error {
	if math.IsInf(v, 0) {
		return idl.TypeErrorf("the value is infinite")
	}
	if !n.numeric() {
		return ex(dom.InvalidStateError)
	}
	if math.IsNaN(v) {
		return n.SetValue("")
	}
	return n.SetValue(strconv.FormatFloat(v, 'g', -1, 64))
}
func (n *node) step(by float64) error {
	if !n.numeric() || lower(n.attr("step")) == "any" {
		return ex(dom.InvalidStateError)
	}
	size := numberAttr(n.n, "step", 1)
	if size <= 0 {
		size = 1
	}
	v := n.ValueAsNumber()
	if math.IsNaN(v) {
		v = 0
	}
	base := numberAttr(n.n, "min", numberAttr(n.n, "value", 0))
	if k := (v - base) / size; k != math.Trunc(k) {
		if by > 0 {
			v = base + math.Floor(k)*size
		} else {
			v = base + math.Ceil(k)*size
		}
	}
	v += by * size
	lo, hi := numberAttr(n.n, "min", math.Inf(-1)), numberAttr(n.n, "max", math.Inf(1))
	if lo > hi {
		return nil
	}
	if v > hi {
		v = base + math.Floor((hi-base)/size)*size
	}
	if v < lo {
		v = lo
	}
	return n.SetValueAsNumber(v)
}
func (n *node) StepUp(k int32) error   { return n.step(float64(k)) }
func (n *node) StepDown(k int32) error { return n.step(-float64(k)) }

// Selections in text controls.

func (n *node) selectable() bool {
	switch inputType(n.n) {
	case "text", "search", "url", "tel", "password":
		return true
	}
	return n.n.Is(atom.Textarea)
}

func (n *node) selection() (start, end uint32, direction string) {
	s, size := n.state(), uint32(dom.Units(n.textValue()))
	direction = s.direction
	if direction == "" {
		direction = "none"
	}
	return min(s.start, size), min(s.end, size), direction
}

func (n *node) textValue() string { return controlValue(n.n) }

func (n *node) selectRange(start, end uint32, direction string) error {
	size := uint32(dom.Units(n.textValue()))
	end = min(end, size)
	start = min(start, end)
	if direction != "forward" && direction != "backward" {
		direction = "none"
	}
	s := n.state()
	if s.start != start || s.end != end || s.direction != direction {
		s.start, s.end, s.direction = start, end, direction
		n.w.post(func() error { n.w.fire(n.n, "select", true, false); return nil })
	}
	return nil
}

func (n *node) SelectionStart() *uint32 {
	if !n.selectable() {
		return nil
	}
	v, _, _ := n.selection()
	return &v
}
func (n *node) SelectionEnd() *uint32 {
	if !n.selectable() {
		return nil
	}
	_, v, _ := n.selection()
	return &v
}
func (n *node) SelectionDirection() *string {
	if !n.selectable() {
		return nil
	}
	_, _, v := n.selection()
	return &v
}
func (n *node) SetSelectionStart(v *uint32) error {
	if !n.selectable() {
		return ex(dom.InvalidStateError)
	}
	_, end, d := n.selection()
	start := uint32(0)
	if v != nil {
		start = *v
	}
	return n.selectRange(start, max(start, end), d)
}
func (n *node) SetSelectionEnd(v *uint32) error {
	if !n.selectable() {
		return ex(dom.InvalidStateError)
	}
	start, _, d := n.selection()
	end := uint32(0)
	if v != nil {
		end = *v
	}
	return n.selectRange(start, end, d)
}
func (n *node) SetSelectionDirection(v *string) error {
	if !n.selectable() {
		return ex(dom.InvalidStateError)
	}
	start, end, _ := n.selection()
	return n.selectRange(start, end, str(v))
}
func (n *node) SetSelectionRange(start, end uint32, d idl.Optional[string]) error {
	if !n.selectable() {
		return ex(dom.InvalidStateError)
	}
	return n.selectRange(start, end, d.Value)
}
func (n *node) Select() error {
	if n.selectable() {
		return n.selectRange(0, math.MaxUint32, "none")
	}
	return nil
}

// Validation.

func (n *node) WillValidate() bool {
	if disabled(n.n) || ancestor(n.n, atom.Datalist) != nil {
		return false
	}
	switch n.n.DataAtom {
	case atom.Input:
		t := inputType(n.n)
		return t != "hidden" && t != "reset" && t != "button" && !n.has("readonly")
	case atom.Button:
		return n.Type() == "submit"
	case atom.Textarea:
		return !n.has("readonly")
	case atom.Select:
		return true
	}
	return false
}

func (n *node) problem() string {
	if s := n.form; s != nil && s.custom != "" {
		return s.custom
	}
	v := controlValue(n.n)
	required := n.has("required")
	if n.n.Is(atom.Input) {
		switch t := inputType(n.n); t {
		case "checkbox":
			if required && !n.Checked() {
				return "Please check this box."
			}
			return ""
		case "radio":
			if n.Checked() {
				return ""
			}
			for _, r := range append(radios(n.n), n.n) {
				if isChecked(r) {
					return ""
				}
				required = required || r.HasAttributeNS("", "required")
			}
			if required {
				return "Please select one of these options."
			}
			return ""
		case "email":
			if v != "" {
				if a, err := mail.ParseAddress(v); err != nil || a.Address != v {
					return "Please enter an email address."
				}
			}
		case "url":
			if v != "" && !url.CanParse(v, nil) {
				return "Please enter a URL."
			}
		case "number", "range":
			f := bind.ParseFloat(v)
			if f < numberAttr(n.n, "min", math.Inf(-1)) || f > numberAttr(n.n, "max", math.Inf(1)) {
				return "The value is out of range."
			}
		}
	}
	if required && v == "" && !n.has("readonly") {
		return "Please fill out this field."
	}
	if s := n.form; s != nil && s.dirty && v != "" {
		if m := n.limit("minlength"); m >= 0 && dom.Units(v) < int(m) {
			return "The value is too short."
		}
	}
	return ""
}

func (n *node) ValidationMessage() string {
	if !n.WillValidate() {
		return ""
	}
	return n.problem()
}
func (n *node) CheckValidity() (bool, error) {
	if !n.WillValidate() || n.problem() == "" {
		return true, nil
	}
	n.w.fire(n.n, "invalid", false, true)
	return false, nil
}
func (n *node) ReportValidity() (bool, error)    { return n.CheckValidity() }
func (n *node) SetCustomValidity(v string) error { n.state().custom = newlines(v); return nil }

// Labels.

func labelable(n *dom.Node) bool {
	switch n.DataAtom {
	case atom.Button, atom.Input, atom.Meter, atom.Output, atom.Progress, atom.Select, atom.Textarea:
		return n.NamespaceURI == dom.HTML && !(n.Is(atom.Input) && inputType(n) == "hidden")
	}
	return false
}

func labeled(l *dom.Node) *dom.Node {
	if id, ok := l.GetAttributeNS("", "for"); ok {
		if n := l.Root().GetElementById(id); n != nil && labelable(n) {
			return n
		}
		return nil
	}
	return find(l, labelable)
}
func (n *node) control() *dom.Node       { return labeled(n.n) }
func (n *node) Control() api.HTMLElement { return as[api.HTMLElement](n.control()) }

func (n *node) Labels() api.NodeList {
	if !labelable(n.n) {
		return nil
	}
	c := n.n
	return &nodeList{n.w, c.LiveList(func() (out []*dom.Node) {
		r := c.Root()
		for v := r; v != nil; v = v.Next(r) {
			if v.Is(atom.Label) && labeled(v) == c {
				out = append(out, v)
			}
		}
		return out
	})}
}

// form is a form element.
type form struct {
	node
	submitting bool
}

func (f *form) IDLName() string { return "HTMLFormElement" }

func (f *form) Action() string {
	if v := f.attr("action"); v != "" {
		return f.ReflectURL(js.USVString(v))
	}
	return f.n.Document().Info.URL
}

// controls lists the listed elements of the form.
func (f *form) controls() (out []*dom.Node) {
	r := f.n.Root()
	for v := r; v != nil; v = v.Next(r) {
		if listed(v) && formOwner(v) == f.n && !(v.Is(atom.Input) && inputType(v) == "image") {
			out = append(out, v)
		}
	}
	return out
}

func (f *form) Elements() api.HTMLFormControlsCollection {
	return &formControls{collection{nodeList{f.w, f.n.LiveList(f.controls)}}}
}
func (f *form) Length() uint32 { return uint32(len(f.controls())) }
func (f *form) Index(i uint32) (api.Element, error) {
	if list := f.controls(); int64(i) < int64(len(list)) {
		return as[api.Element](list[i]), nil
	}
	return nil, nil
}

func (f *form) byName(name string) (out []*dom.Node) {
	if name == "" {
		return nil
	}
	is := func(n *dom.Node) bool { return getAttr(n, "id") == name || getAttr(n, "name") == name }
	for _, n := range f.controls() {
		if is(n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		r := f.n.Root()
		for v := r; v != nil; v = v.Next(r) {
			if v.Is(atom.Img) && formOwner(v) == f.n && is(v) {
				out = append(out, v)
			}
		}
	}
	return out
}

func (f *form) Named(name string) (any, error) {
	switch list := f.byName(name); len(list) {
	case 0:
		return nil, nil
	case 1:
		return as[api.Element](list[0]), nil
	default:
		return &radioList{nodeList{f.w, f.n.LiveList(func() []*dom.Node { return f.byName(name) })}}, nil
	}
}
func (f *form) SupportsName(name string) bool { return len(f.byName(name)) > 0 }
func (f *form) SupportedNames() []string {
	return dom.StaticList(f.controls()).Names()
}

func (f *form) CheckValidity() (bool, error) {
	ok := true
	for _, n := range f.controls() {
		v, _ := f.w.obj(n).(interface{ CheckValidity() (bool, error) }).CheckValidity()
		ok = ok && v
	}
	return ok, nil
}
func (f *form) ReportValidity() (bool, error) { return f.CheckValidity() }

func (f *form) Submit() error { return f.navigate(nil) }
func (f *form) RequestSubmit(submitter api.HTMLElement) error {
	var s *dom.Node
	if submitter != nil {
		if s = domNode(submitter); !isSubmit(s) {
			return idl.TypeErrorf("the submitter is not a submit button")
		}
		if formOwner(s) != f.n {
			return ex(dom.NotFoundError)
		}
	}
	return f.submit(s)
}

func isSubmit(n *dom.Node) bool {
	if n.Is(atom.Button) {
		t := lower(getAttr(n, "type"))
		return t != "reset" && t != "button"
	}
	return n.Is(atom.Input) && (inputType(n) == "submit" || inputType(n) == "image")
}

func (f *form) submit(submitter *dom.Node) error {
	if f.submitting || !f.n.Connected() {
		return nil
	}
	f.submitting = true
	defer func() { f.submitting = false }()
	if !f.has("novalidate") && (submitter == nil || !submitter.HasAttributeNS("", "formnovalidate")) {
		if ok, _ := f.CheckValidity(); !ok {
			return nil
		}
	}
	e := &submitEvent{event{w: f.w}, as[api.HTMLElement](submitter)}
	e.init("submit", api.EventInit{Bubbles: true, Cancelable: true})
	if !f.w.fireEvent(f.n, e) {
		return nil
	}
	return f.navigate(submitter)
}

// navigate gives the entries of the form to the host.
func (f *form) navigate(submitter *dom.Node) error {
	if f.n.Document() != f.w.doc.n || !f.n.Connected() {
		return nil
	}
	pick := func(name string) string {
		if submitter != nil && submitter.HasAttributeNS("", "form"+name) {
			return getAttr(submitter, "form"+name)
		}
		return f.attr(name)
	}
	method := lower(pick("method"))
	if method == "dialog" {
		if d := ancestor(f.n, atom.Dialog); d != nil {
			v := idl.Optional[string]{}
			if submitter != nil && submitter.HasAttributeNS("", "value") {
				v = idl.Some(getAttr(submitter, "value"))
			}
			return f.w.obj(d).(*node).Close(v)
		}
		return nil
	}
	u, err := f.w.resolve(f.n.Document(), pick("action"))
	if err != nil {
		return nil
	}
	params := url.NewURLSearchParams("")
	for _, n := range f.controls() {
		name := getAttr(n, "name")
		if name == "" || disabled(n) || ancestor(n, atom.Datalist) != nil {
			continue
		}
		switch {
		case n.Is(atom.Input):
			switch inputType(n) {
			case "checkbox", "radio":
				if !isChecked(n) {
					continue
				}
			case "submit", "image":
				if n != submitter {
					continue
				}
			case "reset", "button", "file":
				continue
			}
			params.Append(name, js.USVString(controlValue(n)))
		case n.Is(atom.Textarea):
			params.Append(name, js.USVString(strings.ReplaceAll(controlValue(n), "\n", "\r\n")))
		case n.Is(atom.Button) && n == submitter:
			params.Append(name, js.USVString(getAttr(n, "value")))
		case n.Is(atom.Select):
			for _, o := range selectOptions(n) {
				if isSelected(o) && !disabled(o) {
					params.Append(name, js.USVString(optionValue(o)))
				}
			}
		}
	}
	nav := Navigation{Method: "GET"}
	if method == "post" {
		nav.Method, nav.Body = "POST", params.String()
	} else {
		u.SetSearch(params.String())
	}
	nav.URL = u.Href()
	f.w.navigate(nav)
	return nil
}

func (f *form) Reset() error {
	if f.w.fire(f.n, "reset", true, true) {
		for _, n := range f.controls() {
			f.w.resetControl(n)
		}
	}
	return nil
}

func (w *Window) resetControl(n *dom.Node) {
	s := stateOf(n)
	if n.Is(atom.Select) {
		for _, o := range selectOptions(n) {
			w.obj(o).(*option).form = nil
		}
		return
	}
	if s == nil {
		return
	}
	if n.Is(atom.Output) && s.dirty {
		n.SetTextContent(s.value)
	}
	*s = control{custom: s.custom}
	n.Changed()
}

// formControls is form.elements.
type formControls struct{ collection }

func (*formControls) IDLName() string { return "HTMLFormControlsCollection" }
func (c *formControls) HTMLFormControlsCollectionNamedItem(name string) (any, error) {
	match := func() (out []*dom.Node) {
		for _, n := range c.l.Nodes() {
			if name != "" && (getAttr(n, "id") == name || getAttr(n, "name") == name) {
				out = append(out, n)
			}
		}
		return out
	}
	list := match()
	switch len(list) {
	case 0:
		return nil, nil
	case 1:
		return as[api.Element](list[0]), nil
	}
	return &radioList{nodeList{c.w, list[0].Document().LiveList(match)}}, nil
}

type radioList struct{ nodeList }

func (*radioList) IDLName() string { return "RadioNodeList" }
func (l *radioList) Value() string {
	for _, n := range l.l.Nodes() {
		if n.Is(atom.Input) && inputType(n) == "radio" && isChecked(n) {
			return controlValue(n)
		}
	}
	return ""
}
func (l *radioList) SetValue(v string) error {
	for _, n := range l.l.Nodes() {
		if n.Is(atom.Input) && inputType(n) == "radio" && controlValue(n) == v {
			return l.w.obj(n).(*node).SetChecked(true)
		}
	}
	return nil
}

// fieldset is a fieldset element.
type fieldset struct{ node }

func (f *fieldset) Type() string                  { return "fieldset" }
func (f *fieldset) WillValidate() bool            { return false }
func (f *fieldset) CheckValidity() (bool, error)  { return true, nil }
func (f *fieldset) ReportValidity() (bool, error) { return true, nil }
func (f *fieldset) Elements() api.HTMLCollection  { return f.live(listed) }

type datalist struct{ node }

func (d *datalist) Options() api.HTMLCollection {
	return d.live(func(n *dom.Node) bool { return n.Is(atom.Option) })
}

// textarea is a textarea element, whose selection is never null.
type textarea struct{ node }

func (t *textarea) Type() string { return "textarea" }
func (t *textarea) count(name string, def uint32) uint32 {
	if v := bind.ParseInteger(t.attr(name)); v > 0 && v < 1<<31 {
		return uint32(v)
	}
	return def
}
func (t *textarea) setCount(name string, v, def uint32) error {
	if v == 0 || v >= 1<<31 {
		v = def
	}
	t.set(name, strconv.Itoa(int(v)))
	return nil
}
func (t *textarea) Cols() uint32           { return t.count("cols", 20) }
func (t *textarea) SetCols(v uint32) error { return t.setCount("cols", v, 20) }
func (t *textarea) Rows() uint32           { return t.count("rows", 2) }
func (t *textarea) SetRows(v uint32) error { return t.setCount("rows", v, 2) }
func (t *textarea) DefaultValue() string   { return childText(t.n) }
func (t *textarea) TextLength() uint32     { return uint32(dom.Units(t.Value())) }
func (t *textarea) SetDefaultValue(v string) error {
	t.n.SetTextContent(v)
	return nil
}
func (t *textarea) SetValue(v string) error {
	s, old := t.state(), t.Value()
	s.dirty, s.value = true, newlines(v)
	if s.value != old {
		s.start = uint32(dom.Units(s.value))
		s.end, s.direction = s.start, "none"
		t.n.Changed()
	}
	return nil
}
func (t *textarea) SelectionStart() uint32               { v, _, _ := t.selection(); return v }
func (t *textarea) SelectionEnd() uint32                 { _, v, _ := t.selection(); return v }
func (t *textarea) SelectionDirection() string           { _, _, v := t.selection(); return v }
func (t *textarea) SetSelectionStart(v uint32) error     { return t.node.SetSelectionStart(&v) }
func (t *textarea) SetSelectionEnd(v uint32) error       { return t.node.SetSelectionEnd(&v) }
func (t *textarea) SetSelectionDirection(v string) error { return t.node.SetSelectionDirection(&v) }

type progress struct{ node }

func (p *progress) number(name string, def float64) float64 {
	if v := bind.ParseFloat(p.attr(name)); v == v {
		return v
	}
	return def
}
func (p *progress) Max() float64 {
	if v := p.number("max", 1); v > 0 {
		return v
	}
	return 1
}
func (p *progress) SetMax(v float64) error {
	if v > 0 {
		p.set("max", strconv.FormatFloat(v, 'g', -1, 64))
	}
	return nil
}
func (p *progress) Value() float64 { return max(0, min(p.number("value", 0), p.Max())) }
func (p *progress) Position() float64 {
	if !p.has("value") {
		return -1
	}
	return p.Value() / p.Max()
}

type meter struct{ node }

func (m *meter) number(name string, def float64) float64 {
	if v := bind.ParseFloat(m.attr(name)); v == v {
		return v
	}
	return def
}
func (m *meter) within(v float64) float64 { return max(m.Min(), min(v, m.Max())) }
func (m *meter) Min() float64             { return m.number("min", 0) }
func (m *meter) Max() float64             { return max(m.Min(), m.number("max", 1)) }
func (m *meter) Value() float64           { return m.within(m.number("value", 0)) }
func (m *meter) Low() float64             { return m.within(m.number("low", m.Min())) }
func (m *meter) High() float64            { return max(m.Low(), m.within(m.number("high", m.Max()))) }
func (m *meter) Optimum() float64         { return m.within(m.number("optimum", (m.Min()+m.Max())/2)) }
