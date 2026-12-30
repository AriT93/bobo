package web

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// control is the state of a form control, which its attributes do not show.
type control struct {
	files         []chosenFile
	fileList      idl.Any
	value         string // of a dialog, the return value
	dirty         bool   // value counts, not the attribute
	checked       bool   // or selected
	dirtyChecked  bool
	indeterminate bool
	modal         bool // of a dialog
	start, end    uint32
	direction     string
	lastChange    string
	edited        bool
	selectQueued  bool
	custom        string // validity message
	before        []*dom.Node
	wasChecked    bool
	wasUncertain  bool
	userValidity  bool      // the user tried to submit it
	opener        *dom.Node // of a modal dialog, what had the focus
	validity      *validity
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
	if customFormAssociated(n) {
		return true
	}
	switch n.DataAtom {
	case atom.Button, atom.Fieldset, atom.Input, atom.Object, atom.Output, atom.Select, atom.Textarea:
		return n.NamespaceURI == dom.HTML
	}
	return false
}

func customFormAssociated(n *dom.Node) bool {
	b, ok := n.Wrapper.(based)
	return ok && b.base().ce != nil && b.base().ce.def != nil && b.base().ce.def.formAssociated
}

func (n *node) FormAssociated() bool { return customFormAssociated(n.n) }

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
			if id != "" {
				if f := n.Root().GetElementById(id); f != nil && f.Is(atom.Form) {
					return f
				}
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
	if n.NamespaceURI != dom.HTML {
		return false
	}
	switch n.DataAtom {
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Fieldset, atom.Optgroup, atom.Option:
	default:
		if !customFormAssociated(n) {
			return false
		}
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
func (n *node) Autocomplete() string {
	value := strings.ToLower(strings.Join(strings.Fields(n.attr("autocomplete")), " "))
	if n.n.Is(atom.Form) {
		if value != "off" {
			return "on"
		}
		return value
	}
	if n.n.Is(atom.Input) && inputType(n.n) == "hidden" {
		return ""
	}
	return autocompleteTokens(value)
}

var autocompleteFields = map[string]bool{}

func init() {
	for _, field := range strings.Fields("name honorific-prefix given-name additional-name family-name honorific-suffix nickname username new-password current-password one-time-code organization-title organization street-address address-line1 address-line2 address-line3 address-level4 address-level3 address-level2 address-level1 country country-name postal-code cc-name cc-given-name cc-additional-name cc-family-name cc-number cc-exp cc-exp-month cc-exp-year cc-csc cc-type transaction-currency transaction-amount language bday bday-day bday-month bday-year sex url photo tel tel-country-code tel-national tel-area-code tel-local tel-local-prefix tel-local-suffix tel-extension email impp webauthn") {
		autocompleteFields[field] = true
	}
}

func autocompleteTokens(value string) string {
	if value == "" {
		return ""
	}
	tokens := strings.Fields(value)
	if len(tokens) == 1 && (tokens[0] == "on" || tokens[0] == "off") {
		return tokens[0]
	}
	if len(tokens) == 0 || len(tokens) > 5 {
		return ""
	}
	i := 0
	if strings.HasPrefix(tokens[i], "section-") && len(tokens[i]) > len("section-") {
		i++
	}
	if i < len(tokens) && (tokens[i] == "shipping" || tokens[i] == "billing") {
		i++
	}
	if i < len(tokens) && slices.Contains([]string{"home", "work", "mobile", "fax", "pager"}, tokens[i]) {
		i++
	}
	if i >= len(tokens) || !autocompleteFields[tokens[i]] {
		return ""
	}
	i++
	if i < len(tokens) && tokens[i] == "webauthn" {
		i++
	}
	if i != len(tokens) {
		return ""
	}
	return strings.Join(tokens, " ")
}

// inputTypes are the types of input elements.
var inputTypes = strings.Fields("hidden text search tel url email password date month week time datetime-local number range color checkbox radio file submit image reset button")

func inputType(n *dom.Node) string {
	if v := lower(getAttr(n, "type")); slices.Contains(inputTypes, v) {
		return v
	}
	return "text"
}

func inputTypeMode(kind string) string {
	switch kind {
	case "hidden", "submit", "image", "reset", "button":
		return "default"
	case "checkbox", "radio":
		return "default/on"
	case "file":
		return "filename"
	default:
		return "value"
	}
}

func inputValueInType(n *dom.Node, kind string) string {
	s := stateOf(n)
	if s != nil && s.dirty {
		return s.value
	}
	v, ok := n.GetAttributeNS("", "value")
	if inputTypeMode(kind) == "default/on" && !ok {
		return "on"
	}
	if inputTypeMode(kind) == "filename" {
		return ""
	}
	return sanitizeType(n, kind, v)
}

func (w *Window) inputTypeChanged(n *dom.Node, oldType string) {
	oldMode, newMode := inputTypeMode(oldType), inputTypeMode(inputType(n))
	s := w.controlNode(n).state()
	value := ""
	if oldMode == "value" {
		value = inputValueInType(n, oldType)
	}
	switch newMode {
	case "default", "default/on":
		if oldMode == "value" && value != "" {
			n.SetAttributeNS("", "value", value)
		}
		s.dirty, s.value = false, ""
	case "filename":
		s.dirty, s.value = false, ""
		s.files, s.fileList = nil, nil
	case "value":
		if oldMode != "value" {
			s.dirty, s.value = false, ""
		} else if s.dirty {
			s.value = sanitize(n, value)
		}
	}
	if !selectableInputType(oldType) && w.controlNode(n).selectable() {
		s.start, s.end, s.direction = 0, 0, "none"
	}
}

// sanitize is the value sanitization algorithm.
func sanitize(n *dom.Node, v string) string {
	return sanitizeType(n, inputType(n), v)
}

func sanitizeType(n *dom.Node, kind, v string) string {
	strip := func() string { return strings.NewReplacer("\n", "", "\r", "").Replace(v) }
	valid := func(re *regexp.Regexp) string {
		if re.MatchString(v) {
			return v
		}
		return ""
	}
	switch kind {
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
		if _, ok := parseDate(v); ok {
			return v
		}
		return ""
	case "month":
		return valid(monthRE)
	case "week":
		return valid(weekRE)
	case "time":
		return valid(timeRE)
	case "datetime-local":
		if f := numberOf("datetime-local", v); !math.IsNaN(f) {
			return stringOf("datetime-local", f)
		}
		return ""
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
			if s != nil && len(s.files) > 0 {
				return `C:\fakepath\` + s.files[0].name
			}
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
		s.files = nil
		s.fileList = nil
		n.n.Changed()
		return nil
	}
	old := n.Value()
	s.dirty, s.value = true, sanitize(n.n, v)
	n.n.Changed()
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

// Selections in text controls.

func (n *node) selectable() bool {
	return n.n.Is(atom.Textarea) || n.n.Is(atom.Input) && selectableInputType(inputType(n.n))
}

func selectableInputType(kind string) bool {
	switch kind {
	case "text", "search", "url", "tel", "password":
		return true
	}
	return false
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
	start = min(start, size)
	end = min(end, size)
	if end <= start {
		start = end
	}
	if direction != "forward" && direction != "backward" {
		direction = "none"
	}
	s := n.state()
	oldStart, oldEnd, oldDirection := n.selection()
	if oldStart != start || oldEnd != end || oldDirection != direction {
		s.start, s.end, s.direction = start, end, direction
		if !s.selectQueued {
			s.selectQueued = true
			n.w.loop.Post(js.SourceUser, func() error {
				s.selectQueued = false
				n.w.fire(n.n, "select", true, false)
				return nil
			})
		}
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

func (n *node) SetRangeText(replacement string, start, end idl.Optional[uint32], mode api.SelectionMode) error {
	if !n.selectable() {
		return ex(dom.InvalidStateError)
	}
	if start.Set && !end.Set {
		return js.TypeErrorf("setRangeText requires end when start is provided")
	}
	value := n.textValue()
	oldStart, oldEnd, direction := n.selection()
	from, to := oldStart, oldEnd
	if start.Set {
		from = start.Value
	}
	if end.Set {
		to = end.Value
	}
	size := uint32(dom.Units(value))
	if from > to {
		return ex(dom.IndexSizeError)
	}
	from, to = min(from, size), min(to, size)
	replacementSize := uint32(dom.Units(replacement))
	nextStart, nextEnd := oldStart, oldEnd
	switch mode {
	case "select":
		nextStart, nextEnd = from, from+replacementSize
	case "start":
		nextStart, nextEnd, direction = from, from, "none"
	case "end":
		nextStart, nextEnd, direction = from+replacementSize, from+replacementSize, "none"
	case "preserve":
		delta := int64(replacementSize) - int64(to-from)
		adjustStart := func(offset uint32) uint32 {
			if offset > to {
				return uint32(int64(offset) + delta)
			}
			if offset > from {
				return from
			}
			return offset
		}
		adjustEnd := func(offset uint32) uint32 {
			if offset > to {
				return uint32(int64(offset) + delta)
			}
			if offset > from {
				return from + replacementSize
			}
			return offset
		}
		nextStart, nextEnd = adjustStart(oldStart), adjustEnd(oldEnd)
	}
	nextValue := dom.SliceData(value, 0, int(from)) + replacement + dom.SliceData(value, int(to), int(size))
	if err := n.SetValue(nextValue); err != nil {
		return err
	}
	return n.selectRange(nextStart, nextEnd, direction)
}

func (n *node) Select() error {
	if n.selectable() {
		return n.selectRange(0, math.MaxUint32, "none")
	}
	return nil
}

// Labels.

func labelable(n *dom.Node) bool {
	if customFormAssociated(n) {
		return true
	}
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
	controlsList *dom.NodeList
	submitting   bool
	building     bool                   // of the entry list
	planned      map[string]*Navigation // that are about to start, by target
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
		if (listed(v) || customFormAssociated(v)) && formOwner(v) == f.n && !(v.Is(atom.Input) && inputType(v) == "image") {
			out = append(out, v)
		}
	}
	return out
}

func (f *form) controlList() *dom.NodeList {
	if f.controlsList == nil {
		f.controlsList = f.n.LiveList(f.controls)
	}
	return f.controlsList
}

func (f *form) Elements() api.HTMLFormControlsCollection {
	return &formControls{collection{nodeList{f.w, f.controlList()}}}
}
func (f *form) Length() uint32 { return uint32(f.controlList().Length()) }
func (f *form) Index(i uint32) (api.Element, error) {
	if item := f.controlList().Item(int(i)); item != nil {
		return as[api.Element](item), nil
	}
	return nil, nil
}

func (f *form) byName(name string) (out []*dom.Node) {
	if name == "" {
		return nil
	}
	is := func(n *dom.Node) bool { return getAttr(n, "id") == name || getAttr(n, "name") == name }
	list := f.controlList()
	for i := 0; i < list.Length(); i++ {
		n := list.Item(i)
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
	return f.controlList().Names()
}

// check fires invalid on each control that is, and returns the first whose
// event was not canceled.
func (f *form) check(user bool) (first *node, ok bool) {
	ok = true
	for _, n := range f.controls() {
		x := f.w.obj(n).(based).base()
		if user {
			x.state().userValidity = true
			x.n.Changed()
		}
		if x.invalid() {
			ok = false
			if f.w.fire(n, "invalid", false, true) && first == nil {
				first = x
			}
		}
	}
	return first, ok
}

func (f *form) CheckValidity() (bool, error) {
	_, ok := f.check(false)
	return ok, nil
}

// validate is interactive validation: the first control gets the focus.
func (f *form) validate() bool {
	first, ok := f.check(true)
	if first != nil {
		first.Focus(api.FocusOptions{})
	}
	return ok
}
func (f *form) ReportValidity() (bool, error) { return f.validate(), nil }

func (f *form) Submit() error { return f.navigate(nil, false) }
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
	if !f.has("novalidate") && (submitter == nil || !submitter.HasAttributeNS("", "formnovalidate")) && !f.validate() {
		return nil
	}
	e := &submitEvent{event{w: f.w}, as[api.HTMLElement](submitter)}
	e.init("submit", api.EventInit{Bubbles: true, Cancelable: true})
	if !f.w.fireEvent(f.n, e) {
		return nil
	}
	return f.navigate(submitter, true)
}

func (f *form) Reset() error {
	if f.w.fire(f.n, "reset", true, true) {
		for _, n := range f.controls() {
			if customFormAssociated(n) {
				f.w.callback(f.w.obj(n).(based).base(), "formResetCallback")
			} else {
				f.w.resetControl(n)
			}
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
	*s = control{custom: s.custom, validity: s.validity}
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
func (f *fieldset) Elements() api.HTMLCollection {
	return f.live(func(n *dom.Node) bool { return listed(n) || customFormAssociated(n) })
}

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
