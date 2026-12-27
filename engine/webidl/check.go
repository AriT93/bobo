package webidl

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// model holds the definitions after partials, mixins and typedefs are resolved.
type model struct {
	defs  map[string]*Definition
	order []*Definition   // parents before children
	open  map[string]bool // typedefs being resolved
}

// attrs lists where each supported extended attribute may stand.
var attrs = map[string]string{
	"Exposed": "interface partial mixin callback-interface attribute operation const",
	"Global":  "interface", "LegacyOverrideBuiltIns": "interface partial", "LegacyUnenumerableNamedProperties": "interface",
	"LegacyTreatNonObjectAsNull": "callback",
	"SameObject":                 "attribute", "PutForwards": "attribute", "Replaceable": "attribute",
	"NewObject": "attribute operation", "LegacyUnforgeable": "attribute operation",
	"CEReactions":   "attribute operation constructor",
	"SecureContext": "interface partial mixin attribute operation const", "HTMLConstructor": "constructor",
	"LegacyFactoryFunction": "interface", "Unscopable": "attribute operation", "LegacyLenientThis": "attribute",
	"Reflect": "attribute", "ReflectURL": "attribute", "ReflectSetter": "attribute", "ReflectNonNegative": "attribute",
	"ReflectPositive": "attribute", "ReflectPositiveWithFallback": "attribute", "ReflectDefault": "attribute", "ReflectRange": "attribute",
	// Our own. README.md describes them.
	"Throws": "attribute", "EventHandler": "attribute",
	"ReflectEnum": "attribute", "EnumMissing": "attribute", "EnumInvalid": "attribute",
	"Clamp": "type", "EnforceRange": "type", "LegacyNullToEmptyString": "type",
}

func find(list []Ext, name string) *Ext {
	for i := range list {
		if list[i].Name == name {
			return &list[i]
		}
	}
	return nil
}

func has(list []Ext, name string) bool { return find(list, name) != nil }

// checkExts reports attributes that the generator does not know at this place.
func checkExts(pos Pos, place string, list []Ext) error {
	for i, e := range list {
		if !slices.Contains(strings.Fields(attrs[e.Name]), place) {
			return pos.errorf("[%s] is not supported on this %s", e.Name, place)
		}
		if has(list[:i], e.Name) {
			return pos.errorf("[%s] appears twice", e.Name)
		}
		needs := slices.Contains([]string{"Exposed", "PutForwards", "LegacyFactoryFunction", "ReflectDefault", "ReflectRange", "ReflectEnum", "EnumMissing", "EnumInvalid"}, e.Name)
		many := slices.Contains([]string{"Exposed", "Global", "ReflectRange", "ReflectEnum"}, e.Name)
		may := many || strings.HasPrefix(e.Name, "Reflect")
		if e.HasArgs != (e.Name == "LegacyFactoryFunction") || needs && len(e.Values) == 0 || !needs && !may && len(e.Values) > 0 ||
			!many && len(e.Values) > 1 {
			return pos.errorf("[%s] has the wrong form", e.Name)
		}
	}
	return nil
}

func exposed(list []Ext) []string {
	if e := find(list, "Exposed"); e != nil {
		return e.Values
	}
	return nil
}

// splitExts moves the attributes that belong to the type to it.
func splitExts(list []Ext, t *Type) []Ext {
	var rest []Ext
	for _, e := range list {
		if t != nil && attrs[e.Name] == "type" {
			t.Ext = append(slices.Clone(t.Ext), e)
		} else {
			rest = append(rest, e)
		}
	}
	return rest
}

func resolve(defs []*Definition) (*model, error) {
	m := &model{defs: map[string]*Definition{}, open: map[string]bool{}}
	for _, d := range defs {
		place := strings.ReplaceAll(d.Kind, " ", "-")
		if d.Kind == "namespace" {
			return nil, d.Pos.errorf("namespaces are not supported")
		}
		if d.Partial {
			place = "partial"
		}
		if d.Kind == "typedef" {
			d.Ext = splitExts(d.Ext, d.Type)
		}
		if err := checkExts(d.Pos, place, d.Ext); err != nil {
			return nil, err
		}
		if d.Partial || d.Kind == "includes" {
			continue
		}
		if old := m.defs[d.Name]; old != nil || builtin(d.Name) {
			return nil, d.Pos.errorf("%s is already defined", d.Name)
		}
		m.defs[d.Name] = d
	}
	target := func(d *Definition, name, kind string) (*Definition, error) {
		t := m.defs[name]
		if t == nil || t.Kind != kind {
			return nil, d.Pos.errorf("there is no %s %s", kind, name)
		}
		return t, nil
	}
	add := func(to, from *Definition) {
		for _, x := range from.Members {
			c := *x
			if c.home == nil {
				c.home = from
			}
			if c.exposure == nil {
				c.exposure = exposed(from.Ext)
			}
			c.secure = c.secure || has(from.Ext, "SecureContext")
			to.Members = append(to.Members, &c)
		}
	}
	for _, d := range defs {
		if d.Partial {
			t, err := target(d, d.Name, d.Kind)
			if err != nil {
				return nil, err
			}
			add(t, d)
			if e := find(d.Ext, "LegacyOverrideBuiltIns"); e != nil {
				t.Ext = append(slices.Clone(t.Ext), *e)
			}
		}
	}
	for _, d := range defs {
		if d.Kind != "includes" {
			continue
		}
		t, err := target(d, d.Name, "interface")
		if err != nil {
			return nil, err
		}
		mixin, err := target(d, d.Parent, "mixin")
		if err != nil {
			return nil, err
		}
		add(t, mixin)
	}
	// Parents first, so that children can look at them.
	done := map[string]bool{}
	var visit func(d *Definition, depth int) error
	visit = func(d *Definition, depth int) error {
		if done[d.Name] {
			return nil
		}
		if depth > len(m.defs) {
			return d.Pos.errorf("%s inherits from itself", d.Name)
		}
		if d.Parent != "" {
			p, err := target(d, d.Parent, d.Kind)
			if err != nil {
				return err
			}
			if err := visit(p, depth+1); err != nil {
				return err
			}
		}
		done[d.Name] = true
		m.order = append(m.order, d)
		return nil
	}
	for _, d := range defs {
		if !d.Partial && d.Kind != "includes" {
			if err := visit(d, 0); err != nil {
				return nil, err
			}
		}
	}
	for _, d := range m.order {
		if err := m.check(d); err != nil {
			return nil, err
		}
	}
	for _, d := range m.order {
		if d.Kind == "dictionary" && m.contains(d, d, map[*Definition]bool{}) {
			return nil, d.Pos.errorf("dictionary %s contains itself", d.Name)
		}
	}
	return m, nil
}

func builtin(name string) bool {
	return name == "DOMException" || name == "ArrayBufferView" || name == "BufferSource" || slices.Contains(bufferTypes, name)
}

var bufferTypes = strings.Fields(`ArrayBuffer DataView Int8Array Uint8Array Uint8ClampedArray Int16Array Uint16Array
	Int32Array Uint32Array Float16Array Float32Array Float64Array BigInt64Array BigUint64Array`)

// buffers returns the buffer types that a name stands for.
func buffers(name string) []string {
	switch {
	case name == "BufferSource":
		return bufferTypes
	case name == "ArrayBufferView":
		return bufferTypes[1:]
	case slices.Contains(bufferTypes, name):
		return []string{name}
	}
	return nil
}

func (m *model) check(d *Definition) (err error) {
	typ := func(t **Type) {
		if err == nil {
			*t, err = m.typ(*t)
		}
	}
	args := func(list []*Arg) {
		for i, a := range list {
			if err != nil {
				return
			}
			a.Type = clone(a.Type)
			a.Ext = splitExts(a.Ext, a.Type)
			if err = checkExts(a.Type.Pos, "argument", a.Ext); err != nil {
				return
			}
			typ(&a.Type)
			if err != nil {
				return
			}
			switch {
			case a.Type.Name == "undefined":
				err = a.Type.Pos.errorf("an argument cannot be undefined")
			case m.kind(a.Type) == "dictionary" && a.Type.Nullable:
				err = a.Type.Pos.errorf("a dictionary argument cannot be nullable")
			case a.Default == nil && !a.Variadic && m.canBeEmpty(a.Type) &&
				!slices.ContainsFunc(list[i+1:], func(a *Arg) bool { return !a.Optional && !a.Variadic }):
				err = a.Type.Pos.errorf("a dictionary that can be empty must be optional and have a default, such as {}")
			case a.Default != nil:
				_, err = m.literal(a.Type, a.Default)
			}
		}
	}
	if d.Type != nil && d.Kind == "callback" {
		typ(&d.Type)
		args(d.Args)
	}
	for _, e := range d.Ext {
		args(e.Args)
	}
	for _, x := range d.Members {
		if err != nil {
			return err
		}
		if x.Type != nil && x.Kind != "operation" {
			x.Type = clone(x.Type)
			x.Ext = splitExts(x.Ext, x.Type)
		}
		if err := checkExts(x.Pos, strings.ReplaceAll(x.Kind, " ", "-"), x.Ext); err != nil {
			return err
		}
		if e := exposed(x.Ext); e != nil {
			x.exposure = e
		}
		x.secure = x.secure || has(x.Ext, "SecureContext")
		if x.Type != nil {
			typ(&x.Type)
		}
		if x.Key != nil {
			typ(&x.Key)
		}
		args(x.Args)
		if err == nil {
			err = m.checkMember(d, x)
		}
	}
	if err != nil {
		return err
	}
	switch d.Kind {
	case "interface":
		if !has(d.Ext, "Exposed") {
			return d.Pos.errorf("interface %s needs [Exposed]", d.Name)
		}
	case "callback interface":
		n := 0
		for _, x := range d.Members {
			if x.Kind == "operation" && !x.Static && x.Special == "" {
				n++
			} else if x.Kind != "const" {
				return x.Pos.errorf("a callback interface cannot have this %s", x.Kind)
			}
		}
		if n != 1 {
			return d.Pos.errorf("callback interface %s needs exactly one operation", d.Name)
		}
		if n < len(d.Members) && !has(d.Ext, "Exposed") {
			return d.Pos.errorf("callback interface %s has constants and needs [Exposed]", d.Name)
		}
	case "dictionary":
		for p := d; p != nil; p = m.defs[p.Parent] {
			for i, x := range p.Members {
				for _, y := range d.Members {
					if x != y && x.Name == y.Name {
						return p.Members[i].Pos.errorf("member %s appears twice", x.Name)
					}
				}
			}
		}
	}
	return nil
}

func (m *model) checkMember(d *Definition, x *Member) error {
	fail := func(format string, args ...any) error { return x.Pos.errorf(format, args...) }
	if d.Kind == "dictionary" {
		if x.Type.Name == "undefined" {
			return fail("a member cannot be undefined")
		}
		if x.Type.Nullable && m.kind(x.Type) == "dictionary" {
			return fail("a dictionary member cannot be a nullable dictionary")
		}
		if x.Value != nil {
			_, err := m.literal(x.Type, x.Value)
			return err
		}
		return nil
	}
	switch x.Kind {
	case "async iterable":
		return fail("async iterables are not supported")
	case "const":
		if m.goType(x.Type, "") == "" || !numeric(x.Type.Name) && x.Type.Name != "boolean" || x.Type.Nullable {
			return fail("a constant cannot have this type")
		}
		if x.Value.Text == "NaN" || strings.HasSuffix(x.Value.Text, "Infinity") {
			return fail("constants must be finite")
		}
		_, err := m.literal(x.Type, x.Value)
		return err
	case "attribute":
		if x.Inherit {
			return fail("inherited attributes are not supported")
		}
		if x.Special != "" && (x.Special != "stringifier" || x.Type.Name != "DOMString" && x.Type.Name != "USVString" || x.Type.Nullable) {
			return fail("only a string attribute can be a stringifier")
		}
		k := m.kind(x.Type)
		if k == "dictionary" || slices.Contains([]string{"sequence", "record", "undefined"}, x.Type.Name) ||
			x.Type.Name == "Promise" && !x.ReadOnly {
			return fail("an attribute cannot have this type")
		}
		if (has(x.Ext, "SameObject") || has(x.Ext, "PutForwards") || has(x.Ext, "Replaceable")) && (!x.ReadOnly || x.Static) {
			return fail("the attribute must be readonly for this extended attribute")
		}
		if has(x.Ext, "Replaceable") && has(x.Ext, "PutForwards") {
			return fail("[Replaceable] and [PutForwards] exclude each other")
		}
		if e := find(x.Ext, "PutForwards"); e != nil {
			ok := false
			for t := m.defs[x.Type.Name]; t != nil && t.Kind == "interface"; t = m.defs[t.Parent] {
				ok = ok || slices.ContainsFunc(t.Members, func(y *Member) bool { return y.Kind == "attribute" && y.Name == e.Values[0] })
			}
			if !ok {
				return fail("[PutForwards] names an unknown attribute")
			}
		}
	case "operation":
		if x.Special == "stringifier" && (x.Type.Name != "DOMString" && x.Type.Name != "USVString" || x.Type.Nullable || len(x.Args) > 0) {
			return fail("a stringifier takes nothing and returns a string")
		}
		if x.Special != "" && x.Special != "stringifier" {
			want := 1
			if x.Special == "setter" {
				want = 2
			}
			if len(x.Args) != want || slices.ContainsFunc(x.Args, func(a *Arg) bool { return a.Optional || a.Variadic }) ||
				len(x.Args[0].Type.Ext) > 0 || x.Args[0].Type.Nullable ||
				x.Args[0].Type.Name != "unsigned long" && x.Args[0].Type.Name != "DOMString" {
				return fail("a %s with these arguments is not supported", x.Special)
			}
			if x.Special == "deleter" && (x.Args[0].Type.Name != "DOMString" || x.Type.Name != "undefined" && x.Type.Name != "boolean") {
				return fail("a deleter takes a name and returns nothing or a boolean")
			}
		}
	}
	return nil
}

// contains tells whether converting dictionary d can lead to converting target
// or a dictionary that inherits from it. If so, a script could nest objects
// without end and with them the calls of our converters.
func (m *model) contains(d, target *Definition, seen map[*Definition]bool) bool {
	var in func(t *Type) bool
	in = func(t *Type) bool {
		e := m.defs[t.Name]
		if e == nil || e.Kind != "dictionary" {
			return t.Name != "Promise" && slices.ContainsFunc(t.Params, in)
		}
		for p := e; p != nil; p = m.defs[p.Parent] {
			if p == target {
				return true
			}
		}
		return m.contains(e, target, seen)
	}
	if seen[d] {
		return false
	}
	seen[d] = true
	for p := d; p != nil; p = m.defs[p.Parent] {
		for _, x := range p.Members {
			if in(x.Type) {
				return true
			}
		}
	}
	return false
}

// canBeEmpty tells whether a type is or includes a dictionary without required
// members.
func (m *model) canBeEmpty(t *Type) bool {
	return slices.ContainsFunc(members(t), func(u *Type) bool {
		if m.kind(u) != "dictionary" {
			return false
		}
		for p := m.defs[u.Name]; p != nil; p = m.defs[p.Parent] {
			if slices.ContainsFunc(p.Members, func(x *Member) bool { return x.Required }) {
				return false
			}
		}
		return true
	})
}

func clone(t *Type) *Type {
	c := *t
	return &c
}

func numeric(name string) bool { _, ok := numbers[name]; return ok }

// numbers has the Go types.
var numbers = map[string]string{"byte": "int8", "octet": "uint8", "short": "int16", "unsigned short": "uint16", "long": "int32",
	"unsigned long": "uint32", "long long": "int64", "unsigned long long": "uint64", "float": "float32",
	"unrestricted float": "float32", "double": "float64", "unrestricted double": "float64"}

func integer(name string) bool { return strings.Contains(numbers[name], "int") }

// typ replaces typedefs and checks a type.
func (m *model) typ(t *Type) (*Type, error) {
	t = clone(t)
	if d := m.defs[t.Name]; d != nil && d.Kind == "typedef" {
		if m.open[t.Name] {
			return nil, t.Pos.errorf("type %s refers to itself", t.Name)
		}
		m.open[t.Name] = true
		u, err := m.typ(d.Type)
		delete(m.open, t.Name)
		if err != nil {
			return nil, err
		}
		if u.Nullable && t.Nullable {
			return nil, t.Pos.errorf("type %s is already nullable", t.Name)
		}
		u.Nullable = u.Nullable || t.Nullable
		u.Ext = append(slices.Clone(u.Ext), t.Ext...)
		u.Pos = t.Pos
		t = u
	}
	for i := range t.Params {
		if i == 0 {
			t.Params = slices.Clone(t.Params)
		}
		p, err := m.typ(t.Params[i])
		if err != nil {
			return nil, err
		}
		t.Params[i] = p
		if p.Name == "undefined" && t.Name != "Promise" && t.Name != "union" {
			return nil, t.Pos.errorf("undefined cannot be used here")
		}
	}
	if err := checkExts(t.Pos, "type", t.Ext); err != nil {
		return nil, err
	}
	for _, e := range t.Ext {
		ok := integer(t.Name) || e.Name != "Clamp" && t.Name == "float" || e.Name != "Clamp" && t.Name == "double"
		if e.Name == "LegacyNullToEmptyString" {
			ok = (t.Name == "DOMString" || t.Name == "USVString") && !t.Nullable
		} else if !integer(t.Name) || len(t.Ext) > 1 {
			ok = false
		}
		if !ok {
			return nil, t.Pos.errorf("[%s] does not fit type %s", e.Name, t.Name)
		}
	}
	switch t.Name {
	case "any", "undefined", "Promise":
		if t.Nullable {
			return nil, t.Pos.errorf("%s cannot be nullable", t.Name)
		}
	case "bigint", "symbol", "ObservableArray", "async_sequence":
		return nil, t.Pos.errorf("type %s is not supported", t.Name)
	case "record":
		if k := t.Params[0]; k.Nullable || !slices.Contains([]string{"DOMString", "USVString", "ByteString"}, k.Name) {
			return nil, t.Pos.errorf("the keys of a record must be strings")
		}
	case "union":
		return t, m.checkUnion(t)
	case "boolean", "DOMString", "USVString", "ByteString", "object", "sequence", "FrozenArray":
	default:
		if !numeric(t.Name) && m.kind(t) == "" {
			return nil, t.Pos.errorf("unknown type %s", t.Name)
		}
	}
	return t, nil
}

// kind returns the kind of the definition that a type names.
func (m *model) kind(t *Type) string {
	if t.Name == "DOMException" {
		return "interface"
	}
	if buffers(t.Name) != nil {
		return "buffer"
	}
	if d := m.defs[t.Name]; d != nil && d.Kind != "mixin" && d.Kind != "includes" && d.Kind != "typedef" {
		return d.Kind
	}
	return ""
}

// members lists the types in a union, without nested unions.
func members(t *Type) []*Type {
	if t.Name != "union" {
		return []*Type{t}
	}
	var list []*Type
	for _, p := range t.Params {
		list = append(list, members(p)...)
	}
	return list
}

// nullable tells whether null is a value of the type.
func nullable(t *Type) bool {
	return t.Nullable || slices.ContainsFunc(t.Params, func(p *Type) bool { return t.Name == "union" && nullable(p) })
}

func (m *model) checkUnion(t *Type) error {
	nulls := 0
	var count func(t *Type)
	count = func(t *Type) {
		if t.Nullable {
			nulls++
		}
		if t.Name == "union" {
			for _, p := range t.Params {
				count(p)
			}
		}
	}
	count(t)
	list := members(t)
	for i, a := range list {
		if a.Name == "any" || a.Name == "Promise" {
			return t.Pos.errorf("a union cannot contain %s", a.Name)
		}
		if m.kind(a) == "dictionary" {
			nulls++
		}
		for _, b := range list[:i] {
			x, y := clone(a), clone(b)
			x.Nullable, y.Nullable = false, false
			if !m.distinguishable(x, y) {
				return t.Pos.errorf("%s and %s cannot be told apart in a union", m.typeName(b), m.typeName(a))
			}
		}
	}
	if nulls > 1 {
		return t.Pos.errorf("a union can have only one member that takes null")
	}
	return nil
}

// distinguishable follows the table of the Web IDL Standard.
func (m *model) distinguishable(a, b *Type) bool {
	nullish := func(t *Type) bool {
		return nullable(t) || slices.ContainsFunc(members(t), func(t *Type) bool { return m.kind(t) == "dictionary" })
	}
	if nullable(a) && nullish(b) || nullable(b) && nullish(a) {
		return false
	}
	for _, x := range members(a) {
		for _, y := range members(b) {
			if !m.apart(x, y) {
				return false
			}
		}
	}
	return true
}

func (m *model) category(t *Type) string {
	switch t.Name {
	case "undefined", "boolean", "object", "any":
		return t.Name
	case "Promise":
		return "any"
	case "DOMString", "USVString", "ByteString":
		return "string"
	case "sequence", "FrozenArray":
		return "sequence"
	case "record":
		return "dictionary"
	}
	switch k := m.kind(t); k {
	case "enum":
		return "string"
	case "callback interface":
		return "dictionary"
	case "buffer":
		return "interface"
	case "":
		return "numeric"
	default:
		return k // interface, dictionary, callback
	}
}

func (m *model) apart(a, b *Type) bool {
	x, y := m.category(a), m.category(b)
	if x > y {
		a, b, x, y = b, a, y, x
	}
	switch {
	case x == "any" || y == "any":
		return false
	case x == "interface" && y == "interface":
		p, q := buffers(a.Name), buffers(b.Name)
		return !m.derives(a.Name, b.Name) && !m.derives(b.Name, a.Name) &&
			!slices.ContainsFunc(p, func(s string) bool { return slices.Contains(q, s) })
	case x == y:
		return false
	case x == "callback" && y == "dictionary":
		return !has(m.defs[a.Name].Ext, "LegacyTreatNonObjectAsNull")
	case x == "dictionary" && y == "undefined":
		return false
	case x == "object" || y == "object":
		return !slices.Contains([]string{"interface", "callback", "dictionary", "sequence"}, x) && y != "sequence"
	}
	return true
}

func (m *model) derives(name, from string) bool {
	for name != from {
		d := m.defs[name]
		if d == nil || d.Parent == "" {
			return false
		}
		name = d.Parent
	}
	return true
}

// number reads a number. The integer is nil if it is a fraction.
func number(s string) (*big.Int, float64, bool) {
	switch s {
	case "Infinity":
		return nil, math.Inf(1), true
	case "-Infinity":
		return nil, math.Inf(-1), true
	case "NaN":
		return nil, math.NaN(), true
	}
	if strings.ContainsAny(s, "_oObBpP") && !strings.Contains(strings.ToLower(s), "0x") || strings.ContainsAny(s, "_oOpP") {
		return nil, 0, false
	}
	if i, ok := new(big.Int).SetString(s, 0); ok {
		f, _ := new(big.Float).SetInt(i).Float64()
		return i, f, true
	}
	if digits := strings.TrimPrefix(s, "-"); len(digits) > 1 && digits[0] == '0' && isDigit(digits[1]) || strings.ContainsAny(s, "xX") {
		return nil, 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return nil, f, err == nil
}

// literal returns the Go expression of a constant or default value. It is ""
// for {}, which stands for converting undefined.
func (m *model) literal(t *Type, v *Value) (string, error) {
	bad := t.Pos.errorf("%s is not a value of type %s", v.Text, m.typeName(t))
	switch v.Kind {
	case "null":
		if t.Name == "any" || nullable(t) {
			return "nil", nil
		}
		return "", bad
	case "undefined":
		if t.Name == "any" || t.Name == "union" && slices.ContainsFunc(members(t), func(u *Type) bool { return u.Name == "undefined" }) {
			return "idl.Undefined{}", nil
		}
		return "", bad
	case "{}":
		if slices.ContainsFunc(members(t), func(u *Type) bool { return m.kind(u) == "dictionary" && !u.Nullable }) {
			return "", nil
		}
		return "", bad
	}
	if t.Name == "union" {
		for _, u := range members(t) {
			u = clone(u)
			u.Nullable = false
			if s, err := m.literal(u, v); err == nil && s != "" {
				return m.goType(u, "api.") + "(" + s + ")", nil
			}
		}
		return "", bad
	}
	s := ""
	switch {
	case v.Kind == "[]" && t.Name == "sequence":
		s = m.goType(&Type{Name: t.Name, Params: t.Params}, "api.") + "{}"
	case v.Kind == "boolean" && (t.Name == "boolean" || t.Name == "any"):
		s = v.Text
	case v.Kind == "string" && (m.category(t) == "string" || t.Name == "any"):
		if d := m.defs[t.Name]; d != nil && !slices.Contains(d.Values, v.Text) {
			return "", bad
		}
		s = strconv.Quote(v.Text)
		if t.Nullable && m.defs[t.Name] != nil {
			s = "api." + goName(t.Name) + "(" + s + ")"
		}
	case v.Kind == "number" && (numeric(t.Name) || t.Name == "any"):
		i, f, _ := number(v.Text)
		if integer(t.Name) {
			g := numbers[t.Name]
			bits, _ := strconv.Atoi(strings.TrimLeft(g, "uint"))
			lo, hi := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(bits))
			if g[0] == 'i' {
				hi.Rsh(hi, 1)
				lo.Neg(hi)
			}
			if i == nil || i.Cmp(lo) < 0 || i.Cmp(hi) >= 0 {
				return "", bad
			}
			s = i.String()
		} else {
			finite := !math.IsNaN(f) && !math.IsInf(f, 0) && !(numbers[t.Name] == "float32" && math.IsInf(float64(float32(f)), 0))
			switch {
			case finite:
				s = strconv.FormatFloat(f, 'g', -1, 64)
			case math.IsNaN(f):
				s = "math.NaN()"
			case f > 0:
				s = "math.Inf(1)"
			default:
				s = "math.Inf(-1)"
			}
			if !finite && !strings.HasPrefix(t.Name, "unrestricted") && t.Name != "any" {
				return "", bad
			}
			if t.Name != "any" && !finite || t.Name == "any" {
				s = map[bool]string{true: "float64", false: numbers[t.Name]}[t.Name == "any"] + "(" + s + ")"
			}
		}
	default:
		return "", bad
	}
	if t.Nullable {
		return "bind.Ptr[" + m.goType(&Type{Name: t.Name, Params: t.Params}, "api.") + "](" + s + ")", nil
	}
	return s, nil
}
