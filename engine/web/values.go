package web

// Typed values of inputs and constraint validation, from the HTML Standard.

import (
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// scale says how the values of a type count: the unit of its step attribute in
// numbers, its default step and where steps start.
type scale struct{ unit, step, base float64 }

var scales = map[string]scale{
	"number": {1, 1, 0}, "range": {1, 1, 0}, "date": {86400000, 1, 0}, "month": {1, 1, 0},
	"week": {604800000, 1, -259200000}, "time": {1000, 60, 0}, "datetime-local": {1000, 60, 0},
}

var localRE = regexp.MustCompile(`^(\d{4,}-\d\d-\d\d)[T ](\d\d:\d\d(?::\d\d(?:\.\d{1,3})?)?)$`)

const maxYear = 275760 // of a Date

func parseDate(s string) (time.Time, bool) {
	year, rest, ok := strings.Cut(s, "-")
	y, err := strconv.Atoi(year)
	if !ok || err != nil || y < 1 || y > maxYear || !dateRE.MatchString(s) {
		return time.Time{}, false
	}
	m, _ := strconv.Atoi(rest[:2])
	d, _ := strconv.Atoi(rest[3:])
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t, t.Day() == d
}

func parseTime(s string) (float64, bool) {
	if !timeRE.MatchString(s) {
		return 0, false
	}
	h, _ := strconv.Atoi(s[:2])
	m, _ := strconv.Atoi(s[3:5])
	ms := float64(h*3600+m*60) * 1000
	if len(s) > 5 {
		sec, err := strconv.ParseFloat(s[6:], 64)
		if err != nil {
			return 0, false
		}
		ms += math.Round(sec * 1000)
	}
	return ms, true
}

// weekStart is the Monday of week 1 of a year.
func weekStart(year int) time.Time {
	t := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// numberOf converts a value of a type of input to a number, or gives NaN.
func numberOf(kind, s string) float64 {
	switch kind {
	case "number", "range":
		if validNumber(s) {
			return bind.ParseFloat(s)
		}
	case "date":
		if t, ok := parseDate(s); ok {
			return float64(t.UnixMilli())
		}
	case "month":
		if t, ok := parseDate(s + "-01"); ok {
			return float64((t.Year()-1970)*12 + int(t.Month()) - 1)
		}
	case "week":
		if weekRE.MatchString(s) {
			year, week, _ := strings.Cut(s, "-W")
			y, _ := strconv.Atoi(year)
			w, _ := strconv.Atoi(week)
			if y >= 1 && y <= maxYear {
				t := weekStart(y).AddDate(0, 0, 7*(w-1))
				if ty, tw := t.ISOWeek(); ty == y && tw == w {
					return float64(t.UnixMilli())
				}
			}
		}
	case "time":
		if ms, ok := parseTime(s); ok {
			return ms
		}
	case "datetime-local":
		if m := localRE.FindStringSubmatch(s); m != nil {
			d, ok := parseDate(m[1])
			ms, ok2 := parseTime(m[2])
			if ok && ok2 {
				return float64(d.UnixMilli()) + ms
			}
		}
	}
	return math.NaN()
}

func timeString(ms float64) string {
	n := int(ms)
	out := []byte(time.UnixMilli(int64(n)).UTC().Format("15:04"))
	if n%60000 != 0 {
		out = append(out, time.UnixMilli(int64(n)).UTC().Format(":05")...)
	}
	if n%1000 != 0 {
		out = append(out, strings.TrimRight(time.UnixMilli(int64(n)).UTC().Format(".000"), "0")...)
	}
	return string(out)
}

// stringOf is the opposite of numberOf. A number out of range gives "".
func stringOf(kind string, f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	day := func(f float64) (time.Time, bool) {
		if math.Abs(f) > 8.64e15 {
			return time.Time{}, false
		}
		t := time.UnixMilli(int64(math.Floor(f))).UTC()
		return t, t.Year() >= 1 && t.Year() <= maxYear
	}
	year := func(y int) string {
		s := strconv.Itoa(y)
		return strings.Repeat("0", max(0, 4-len(s))) + s
	}
	switch kind {
	case "number", "range":
		return strconv.FormatFloat(f, 'g', -1, 64)
	case "date":
		if t, ok := day(f); ok {
			return year(t.Year()) + t.Format("-01-02")
		}
	case "month":
		if math.Abs(f) < 1e7 {
			m := int(math.Floor(f))
			y := 1970 + int(math.Floor(float64(m)/12))
			if y >= 1 && y <= maxYear {
				return year(y) + "-" + twoDigits(((m%12)+12)%12+1)
			}
		}
	case "week":
		if t, ok := day(f); ok {
			y, w := t.ISOWeek()
			return year(y) + "-W" + twoDigits(w)
		}
	case "time":
		return timeString(math.Mod(math.Mod(f, 86400000)+86400000, 86400000))
	case "datetime-local":
		if t, ok := day(f); ok {
			return year(t.Year()) + t.Format("-01-02") + "T" + timeString(float64(t.UnixMilli()-t.Truncate(24*time.Hour).UnixMilli()))
		}
	}
	return ""
}

func twoDigits(n int) string {
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

// stepping returns the step of an input and where it starts. A step of zero
// means any.
func stepping(n *dom.Node, kind string) (step, base float64) {
	sc := scales[kind]
	step = sc.step
	if v := getAttr(n, "step"); lower(v) == "any" {
		step = 0
	} else if validNumber(v) && bind.ParseFloat(v) > 0 {
		step = bind.ParseFloat(v)
		if kind == "date" || kind == "month" || kind == "week" {
			step = max(1, math.Round(step))
		}
	}
	base = sc.base
	if v := numberOf(kind, getAttr(n, "min")); !math.IsNaN(v) {
		base = v
	} else if v := numberOf(kind, getAttr(n, "value")); !math.IsNaN(v) {
		base = v
	}
	return step * sc.unit, base
}

func offStep(v, step, base float64) bool {
	if step == 0 {
		return false
	}
	k := (v - base) / step
	return math.Abs(k-math.Round(k)) > 1e-7*math.Max(1, math.Abs(k))
}

func limits(n *dom.Node, kind string) (lo, hi float64) {
	lo, hi = numberOf(kind, getAttr(n, "min")), numberOf(kind, getAttr(n, "max"))
	if kind == "range" {
		if math.IsNaN(lo) {
			lo = 0
		}
		if math.IsNaN(hi) {
			hi = 100
		}
	}
	return lo, hi
}

func (n *node) numeric() bool {
	_, ok := scales[inputType(n.n)]
	return ok && n.n.Is(atom.Input)
}

func (n *node) ValueAsNumber() float64 {
	if !n.numeric() {
		return math.NaN()
	}
	return numberOf(inputType(n.n), n.Value())
}

func (n *node) SetValueAsNumber(v float64) error {
	if math.IsInf(v, 0) {
		return idl.TypeErrorf("the value is infinite")
	}
	if !n.numeric() {
		return ex(dom.InvalidStateError)
	}
	return n.SetValue(stringOf(inputType(n.n), v))
}

func dated(kind string) bool {
	return kind == "date" || kind == "month" || kind == "week" || kind == "time"
}

func (n *node) ValueAsDate() idl.Any {
	kind := inputType(n.n)
	if !dated(kind) {
		return nil
	}
	f := n.ValueAsNumber()
	if math.IsNaN(f) {
		return nil
	}
	if kind == "month" {
		t, _ := parseDate(n.Value() + "-01")
		f = float64(t.UnixMilli())
	}
	rl := n.w.rl
	ctor, err := rl.Get(rl.Global(), "Date")
	if err != nil {
		return nil
	}
	v, err := rl.Construct(ctor, js.Number(f))
	if err != nil {
		return nil
	}
	x, err := bind.Any(&bind.Ctx{Realm: rl}, v)
	if err != nil {
		return nil
	}
	return x
}

func (n *node) SetValueAsDate(v idl.Any) error {
	kind := inputType(n.n)
	if !dated(kind) {
		return ex(dom.InvalidStateError)
	}
	if v == nil {
		return n.SetValue("")
	}
	rl := n.w.rl
	x, err := bind.ToAny(nil)(&bind.Ctx{Realm: rl}, v)
	if err != nil {
		return err
	}
	// The original method refuses all but dates.
	get := rl.Cached("web.getTime")
	r, err := rl.Call(get, x)
	if err != nil {
		return idl.TypeErrorf("the value is not a Date")
	}
	f, _ := r.Float()
	if kind == "month" && !math.IsNaN(f) && math.Abs(f) <= 8.64e15 {
		t := time.UnixMilli(int64(f)).UTC()
		f = float64((t.Year()-1970)*12 + int(t.Month()) - 1)
	}
	return n.SetValue(stringOf(kind, f))
}

func (n *node) step(by float64) error {
	kind := inputType(n.n)
	if !n.numeric() {
		return ex(dom.InvalidStateError)
	}
	size, base := stepping(n.n, kind)
	if size == 0 {
		return ex(dom.InvalidStateError)
	}
	lo, hi := limits(n.n, kind)
	if lo > hi {
		return nil
	}
	v := n.ValueAsNumber()
	if math.IsNaN(v) {
		v = 0
	}
	before := v
	if offStep(v, size, base) {
		if by > 0 {
			v = base + math.Ceil((v-base)/size)*size
		} else {
			v = base + math.Floor((v-base)/size)*size
		}
	} else {
		v += by * size
	}
	if v < lo {
		v = base + math.Ceil((lo-base)/size)*size
	}
	if v > hi {
		v = base + math.Floor((hi-base)/size)*size
	}
	if by > 0 && v < before || by < 0 && v > before {
		return nil
	}
	return n.SetValueAsNumber(v)
}
func (n *node) StepUp(k int32) error   { return n.step(float64(k)) }
func (n *node) StepDown(k int32) error { return n.step(-float64(k)) }

// Validation.

// flaws are the reasons why a value is not valid.
type flaws uint16

const (
	valueMissing flaws = 1 << iota
	typeMismatch
	patternMismatch
	tooLong
	tooShort
	rangeUnderflow
	rangeOverflow
	stepMismatch
	badInput
	customError
)

var messagesOfFlaws = [...]string{"Please fill out this field.", "Please enter a value of the right form.",
	"Please match the requested format.", "The value is too long.", "The value is too short.",
	"The value is too small.", "The value is too large.", "Please choose a value that fits the steps.", "Please enter a valid value."}

func (n *node) WillValidate() bool {
	if n.n.NamespaceURI != dom.HTML || disabled(n.n) || ancestor(n.n, atom.Datalist) != nil {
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
	if n.ce != nil && n.ce.def != nil && n.ce.def.formAssociated {
		return !n.has("readonly")
	}
	return false
}

// flaws are computed even for an element that is barred from validation.
func (n *node) flaws() (f flaws) {
	if n.ce != nil {
		f |= n.ce.validityFlags
	}
	if s := n.form; s != nil && s.custom != "" {
		f |= customError
	}
	input := n.n.Is(atom.Input)
	if !input && !n.n.Is(atom.Textarea) && !n.n.Is(atom.Select) {
		return f
	}
	required := n.has("required")
	kind := ""
	if input {
		kind = inputType(n.n)
		switch kind {
		case "checkbox":
			if required && !isChecked(n.n) {
				f |= valueMissing
			}
			return f
		case "radio":
			group := append(radios(n.n), n.n)
			checked := false
			for _, r := range group {
				checked = checked || isChecked(r)
				required = required || r.HasAttributeNS("", "required")
			}
			if required && !checked && getAttr(n.n, "name") != "" {
				f |= valueMissing
			}
			return f
		case "file":
			if required && controlValue(n.n) == "" {
				f |= valueMissing
			}
			return f
		case "hidden", "range", "color", "submit", "image", "reset", "button":
			required = false
		default:
			if inputTypeMode(kind) != "value" {
				break
			}
			required = required && !disabled(n.n) && !n.has("readonly")
		}
	} else if n.n.Is(atom.Textarea) {
		required = required && !disabled(n.n) && !n.has("readonly")
	}
	v := controlValue(n.n)
	if required && v == "" {
		f |= valueMissing
	}
	if !input || v == "" {
		return f
	}
	switch kind {
	case "email":
		list := []string{v}
		if n.has("multiple") {
			list = strings.Split(v, ",")
		}
		for _, e := range list {
			e = strings.TrimSpace(e)
			if a, err := mail.ParseAddress(e); err != nil || a.Address != e {
				f |= typeMismatch
			}
		}
	case "url":
		if !url.CanParse(v, nil) {
			f |= typeMismatch
		}
	}
	switch kind {
	case "text", "search", "url", "tel", "email", "password":
		if p, ok := n.n.GetAttributeNS("", "pattern"); ok && !n.w.matches(p, v) {
			f |= patternMismatch
		}
	}
	if _, ok := scales[kind]; ok {
		x := numberOf(kind, v)
		if math.IsNaN(x) {
			return f
		}
		lo, hi := limits(n.n, kind)
		if kind == "time" && lo > hi { // the range goes over midnight
			if x > hi && x < lo {
				f |= rangeUnderflow | rangeOverflow
			}
		} else {
			if x < lo {
				f |= rangeUnderflow
			}
			if x > hi {
				f |= rangeOverflow
			}
		}
		if step, base := stepping(n.n, kind); offStep(x, step, base) {
			f |= stepMismatch
		}
	}
	return f
}

// matches tells whether all of v matches the pattern attribute. A pattern that
// is not a regular expression matches everything.
func (w *Window) matches(pattern, v string) bool {
	ok := true
	w.rt.Scope(func() error {
		rl := w.rl
		make, err := rl.NewString(pattern)
		if err != nil {
			return err
		}
		s, err := rl.NewString(v)
		if err != nil {
			return err
		}
		r, err := rl.Call(rl.Cached("web.matches"), js.Undefined, make, s)
		if err == nil {
			ok = w.rt.ToBool(r)
		}
		return err
	})
	return ok
}

// matcher and the original getTime of dates, from before the first script.
const formIntrinsics = `((RegExp, apply, test) => [(p, v) => {
	try { new RegExp(p, "v") } catch { return true }
	return apply(test, new RegExp("^(?:" + p + ")$", "v"), [v])
}, Date.prototype.getTime])(RegExp, Reflect.apply, RegExp.prototype.test)`

func (w *Window) installForms() error {
	rl := w.rl
	v, err := rl.Eval("start", formIntrinsics)
	if err != nil {
		return err
	}
	for i, name := range []string{"web.matches", "web.getTime"} {
		f, err := rl.Get(v, i)
		if err != nil {
			return err
		}
		rl.SetCached(name, f)
	}
	return nil
}

func (n *node) ValidationMessage() string {
	if n.ce != nil && n.ce.def != nil && n.ce.def.formAssociated {
		if !n.WillValidate() {
			return ""
		}
		return n.ce.validationMessage
	}
	if !n.WillValidate() {
		return ""
	}
	f := n.flaws()
	if f&customError != 0 {
		return n.form.custom
	}
	for i, m := range messagesOfFlaws {
		if f&(1<<i) != 0 {
			return m
		}
	}
	return ""
}

func (n *node) invalid() bool { return n.WillValidate() && n.flaws() != 0 }

func (n *node) CheckValidity() (bool, error) {
	if !n.invalid() {
		return true, nil
	}
	n.w.fire(n.n, "invalid", false, true)
	return false, nil
}

func (n *node) ReportValidity() (bool, error) {
	if !n.invalid() {
		return true, nil
	}
	n.state().userValidity = true
	n.n.Changed()
	if n.w.fire(n.n, "invalid", false, true) {
		return false, n.Focus(api.FocusOptions{})
	}
	return false, nil
}

func (n *node) SetCustomValidity(v string) error {
	n.state().custom = newlines(v)
	n.n.Changed()
	return nil
}

// validity is the ValidityState of an element.
type validity struct{ n *node }

func (*validity) IDLName() string         { return "ValidityState" }
func (v *validity) TraceJS(t idl.Trace)   { v.n.n.TraceTo(t) }
func (v *validity) is(f flaws) bool       { return v.n.flaws()&f != 0 }
func (v *validity) ValueMissing() bool    { return v.is(valueMissing) }
func (v *validity) TypeMismatch() bool    { return v.is(typeMismatch) }
func (v *validity) PatternMismatch() bool { return v.is(patternMismatch) }
func (v *validity) TooLong() bool         { return v.is(tooLong) }
func (v *validity) TooShort() bool        { return v.is(tooShort) }
func (v *validity) RangeUnderflow() bool  { return v.is(rangeUnderflow) }
func (v *validity) RangeOverflow() bool   { return v.is(rangeOverflow) }
func (v *validity) StepMismatch() bool    { return v.is(stepMismatch) }
func (v *validity) BadInput() bool        { return v.is(badInput) }
func (v *validity) CustomError() bool     { return v.is(customError) }
func (v *validity) Valid() bool           { return v.n.flaws() == 0 }
func (n *node) Validity() api.ValidityState {
	s := n.state()
	if s.validity == nil {
		s.validity = &validity{n}
	}
	return s.validity
}

// validityStates are the states of the validation pseudo-classes.
func (w *Window) validityStates(n *dom.Node) (valid, invalid, user bool) {
	switch n.DataAtom {
	case atom.Form, atom.Fieldset:
		for v := n; v != nil; v = v.Next(n) {
			if n.DataAtom == atom.Fieldset && v != n && (listed(v) || customFormAssociated(v)) && w.obj(v).(based).base().invalid() {
				return false, true, false
			}
		}
		if n.DataAtom == atom.Form {
			for _, v := range w.obj(n).(*form).controls() {
				if w.obj(v).(based).base().invalid() {
					return false, true, false
				}
			}
		}
		return true, false, false
	case atom.Input, atom.Button, atom.Select, atom.Textarea:
		x := w.obj(n).(based).base()
		if !x.WillValidate() {
			return false, false, false
		}
		bad := x.flaws() != 0
		s := stateOf(n)
		return !bad, bad, s != nil && s.userValidity
	}
	if customFormAssociated(n) {
		x := w.obj(n).(based).base()
		if !x.WillValidate() {
			return false, false, false
		}
		bad := x.flaws() != 0
		return !bad, bad, false
	}
	return false, false, false
}
