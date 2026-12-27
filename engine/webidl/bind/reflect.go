package bind

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// Reflector is an element whose attributes reflect content attributes.
type Reflector interface {
	ReflectGet(attr string) (string, bool)
	// ReflectSet sets the content attribute, or removes it if value is nil.
	ReflectSet(attr string, value *string)
	// ReflectURL resolves a URL against the base of the document. It returns
	// its argument if that fails.
	ReflectURL(value string) string
	// ReflectTokens returns the same token list each time.
	ReflectTokens(attr string) idl.Object
}

// ReflectKind is the type of a reflecting attribute.
type ReflectKind uint8

// The kinds.
const (
	ReflectString ReflectKind = iota
	ReflectURL
	ReflectBool
	ReflectLong
	ReflectULong
	ReflectDouble
	ReflectEnum
	ReflectTokens
)

// ReflectLimit narrows numbers.
type ReflectLimit uint8

// The limits. PositiveWithFallback gives the default instead of an error.
const (
	NoLimit ReflectLimit = iota
	NonNegative
	Positive
	PositiveWithFallback
)

// Reflected describes a reflecting attribute, in the terms of the HTML Standard.
type Reflected struct {
	Attr     string
	Kind     ReflectKind
	Limit    ReflectLimit
	Nullable bool
	// NullToEmpty is LegacyNullToEmptyString.
	NullToEmpty bool
	Default     float64
	Min, Max    float64 // if not equal
	// Of an enumerated attribute. Missing and Invalid are the defaults. A
	// nullable one without Missing is null when the attribute is.
	Values           []string
	Missing, Invalid string
}

// Reflect makes a member that reflects a content attribute.
func Reflect(class *js.Class, name string, flags Flags, r Reflected) *js.Member {
	return &js.Member{Name: name, Get: Method(class, name, 0, flags&LenientThis, func(c *Ctx, self Reflector) (js.Value, error) {
		return r.get(c, self)
	}), Set: ReflectSetter(class, name, flags, r)}
}

// ReflectSetter is the setter of Reflect.
func ReflectSetter(class *js.Class, name string, flags Flags, r Reflected) js.HostFunc {
	return Method(class, name, 0, flags, func(c *Ctx, self Reflector) (js.Value, error) {
		return js.Undefined, r.set(c, self, c.Call.Arg(0))
	})
}

// ReflectTokenList makes the attribute of a DOMTokenList.
func ReflectTokenList(class *js.Class, classes Classes, name string, r Reflected) *js.Member {
	return &js.Member{Name: name, Get: Method(class, name, 0, 0, func(c *Ctx, self Reflector) (js.Value, error) {
		return classes.Wrap(c.Realm, self.ReflectTokens(r.Attr))
	}), Set: PutForwards(class, name, "value", 0)}
}

func (r *Reflected) get(c *Ctx, self Reflector) (js.Value, error) {
	s, ok := self.ReflectGet(r.Attr)
	switch r.Kind {
	case ReflectBool:
		return js.Bool(ok), nil
	case ReflectLong, ReflectULong, ReflectDouble:
		return js.Number(r.number(s, ok)), nil
	case ReflectURL:
		if s = js.USVString(s); ok {
			s = self.ReflectURL(s)
		}
	case ReflectEnum:
		if !ok && r.Nullable && r.Missing == "" {
			return js.Null, nil
		}
		s = r.Keyword(s, ok)
	default:
		if !ok && r.Nullable {
			return js.Null, nil
		}
	}
	return c.NewString(s)
}

// Keyword is the state of an enumerated attribute.
func (r *Reflected) Keyword(s string, ok bool) string {
	if !ok {
		return r.Missing
	}
	if s = asciiLower(s); slices.Contains(r.Values, s) {
		return s
	}
	return r.Invalid
}

func asciiLower(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'A' && c <= 'Z' {
			return c + 32
		}
		return c
	}, s)
}

func (r *Reflected) number(s string, ok bool) float64 {
	n := math.NaN()
	if ok && r.Kind == ReflectDouble {
		n = ParseFloat(s)
	} else if ok {
		n = ParseInteger(s)
		if n > math.MaxInt32 && r.Min == r.Max || n < math.MinInt32 || n < 0 && (r.Kind == ReflectULong || r.Limit != NoLimit) {
			n = math.NaN()
		}
	}
	if r.Limit >= Positive && !(n > 0) {
		n = math.NaN()
	}
	switch {
	case math.IsNaN(n):
		if r.Default == 0 && r.Limit == NonNegative && r.Kind == ReflectLong {
			return -1
		}
		if r.Default == 0 && r.Limit >= Positive && r.Kind == ReflectULong {
			return 1
		}
		return r.Default
	case r.Min != r.Max:
		return min(max(n, r.Min), r.Max)
	}
	return n + 0 // no negative zero
}

func (r *Reflected) set(c *Ctx, self Reflector, v js.Value) error {
	if r.Nullable && v.IsNullish() {
		self.ReflectSet(r.Attr, nil)
		return nil
	}
	var s string
	switch r.Kind {
	case ReflectBool:
		if !c.rt().ToBool(v) {
			self.ReflectSet(r.Attr, nil)
			return nil
		}
	case ReflectLong, ReflectULong:
		var n float64
		if r.Kind == ReflectLong {
			x, err := Int[int32](c, v)
			if err != nil {
				return err
			}
			n = float64(x)
		} else {
			x, err := Int[uint32](c, v)
			if err != nil {
				return err
			}
			n = float64(x)
		}
		switch {
		case r.Limit == NonNegative && n < 0, r.Limit == Positive && n == 0:
			return idl.NewDOMException("IndexSizeError", "the number is out of range")
		case r.Kind == ReflectULong && n > math.MaxInt32, r.Limit == PositiveWithFallback && n == 0:
			if n = r.Default; n == 0 && r.Limit >= Positive {
				n = 1
			}
		}
		s = strconv.FormatInt(int64(n), 10)
	case ReflectDouble:
		x, err := Double(c, v)
		if err != nil {
			return err
		}
		if r.Limit == Positive && !(x > 0) {
			return nil
		}
		if s, err = c.ToString(js.Number(x)); err != nil {
			return err
		}
	default:
		var err error
		if r.NullToEmpty && v.Kind() == js.KindNull {
			break
		}
		if s, err = c.ToString(v); err != nil {
			return err
		}
		if r.Kind == ReflectURL {
			s = js.USVString(s)
		}
	}
	self.ReflectSet(r.Attr, &s)
	return nil
}

const spaces = " \t\n\f\r"

// ParseInteger follows the rules for parsing integers of HTML. It gives NaN on
// an error.
func ParseInteger(s string) float64 {
	s = strings.TrimLeft(s, spaces)
	sign := 1.0
	if s != "" && (s[0] == '-' || s[0] == '+') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	n, i := 0.0, 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + float64(s[i]-'0')
	}
	if i == 0 {
		return math.NaN()
	}
	return sign * n
}

// ParseFloat follows the rules for parsing floating-point number values.
func ParseFloat(s string) float64 {
	s = strings.TrimLeft(s, spaces)
	i, digits := 0, 0
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		i++
	}
	run := func() (n int) {
		for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			n++
		}
		return n
	}
	digits = run()
	if i < len(s) && s[i] == '.' {
		i++
		n := run()
		if digits += n; n == 0 {
			i--
		}
	}
	if digits == 0 {
		return math.NaN()
	}
	end := i
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		if i++; i < len(s) && (s[i] == '-' || s[i] == '+') {
			i++
		}
		if run() > 0 {
			end = i
		}
	}
	n, err := strconv.ParseFloat(s[:end], 64)
	if err != nil {
		return math.NaN()
	}
	return n
}

// HandlerTarget has event handler attributes.
type HandlerTarget interface {
	// EventHandler returns the handler, or Null. The type has no "on".
	EventHandler(c *Ctx, event string) (js.Value, error)
	// SetEventHandler gets an object, or Null for no handler.
	SetEventHandler(c *Ctx, event string, v js.Value) error
}

// EventHandler makes an event handler attribute.
func EventHandler(class *js.Class, name string, flags Flags) *js.Member {
	event := name[2:]
	return &js.Member{Name: name, Get: Method(class, name, 0, flags, func(c *Ctx, self HandlerTarget) (js.Value, error) {
		return self.EventHandler(c, event)
	}), Set: Method(class, name, 0, flags, func(c *Ctx, self HandlerTarget) (js.Value, error) {
		v := c.Call.Arg(0)
		if !v.IsObject() {
			v = js.Null
		}
		return js.Undefined, self.SetEventHandler(c, event, v)
	})}
}

// Secure marks a member as one of secure contexts only.
func Secure(m *js.Member) *js.Member {
	m.Secure = true
	return m
}

// HTMLConstructor makes the constructor of an HTML element interface, which
// only works for custom elements.
func HTMLConstructor(name string) func(*js.Call) (any, error) {
	return func(call *js.Call) (any, error) {
		if h := host(call.Realm); h != nil && h.Construct != nil {
			obj, err := h.Construct(call, name)
			return obj, Throwable(err)
		}
		return nil, js.TypeErrorf("Illegal constructor")
	}
}
