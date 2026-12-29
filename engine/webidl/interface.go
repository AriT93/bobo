package webidl

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// iface writes the Go interface of an interface and its class.
func (g *gen) iface(d *Definition) error {
	name := goName(d.Name)
	names := map[string]goMember{}
	for k, v := range g.names[d.Parent] {
		names[k] = v
	}
	g.names[d.Name] = names
	var methods, statics strings.Builder
	staticNames := map[string]bool{}
	// method claims a Go name. If a parent has it with another signature, the
	// name of the interface comes before it.
	method := func(pos Pos, base, sig, doc string) (string, error) {
		full := base
		if old, ok := names[full]; ok && old.from != d.Name {
			if old.sig == sig {
				return full, nil // embedded
			}
			full = name + full
		}
		if _, ok := names[full]; ok || full == "IDLName" {
			return "", pos.errorf("the Go method %s of %s is needed twice", full, name)
		}
		names[full] = goMember{sig, d.Name}
		if doc != "" {
			fmt.Fprintf(&methods, "// %s %s\n", full, doc)
		}
		fmt.Fprintf(&methods, "%s%s\n", full, sig)
		return full, nil
	}
	static := func(pos Pos, name, sig string) (string, error) {
		if staticNames[name] {
			return "", pos.errorf("the static Go method %s is needed twice", name)
		}
		staticNames[name] = true
		fmt.Fprintf(&statics, "%s%s\n", name, sig)
		return name, nil
	}

	class := classVar(d.Name)
	self := "api." + name
	var members, defaults []string
	add := func(x *Member, format string, args ...any) {
		s := fmt.Sprintf(format, args...)
		if x.Static {
			s += ", Static: true"
		}
		if has(x.Ext, "LegacyUnforgeable") {
			s += ", Unforgeable: true"
		}
		if x.exposure != nil {
			s += fmt.Sprintf(", Exposed: %#v", x.exposure)
		}
		if x.secure {
			s += ", Secure: true"
		}
		if has(x.Ext, "Unscopable") {
			s += ", Unscopable: true"
		}
		members = append(members, "{"+s+"},\n")
	}
	binder := func(x *Member) (string, string) {
		if x.Static {
			return "bind.Static", self + "Statics"
		}
		return "bind.Method", self
	}

	specials := map[string]*special{}
	ctor, length, collection := "", 0, ""
	declared := map[string]string{}
	groups, order := map[string][]*Member{}, []string{}
	for _, x := range d.Members {
		key := x.Name
		if x.Static {
			key = "static " + key
		}
		switch x.Kind {
		case "operation":
			if x.Special != "" && x.Special != "stringifier" {
				sp := &special{op: x}
				sp.slot = x.Special
				if x.Args[0].Type.Name == "unsigned long" {
					sp.slot = "indexed " + sp.slot
				}
				if specials[sp.slot] != nil {
					return x.Pos.errorf("%s has two of this %s", d.Name, x.Special)
				}
				specials[sp.slot] = sp
			}
			if x.Special == "stringifier" {
				if err := g.stringifier(d, x, method, add); err != nil {
					return err
				}
			}
			if x.Name == "" {
				continue
			}
			key += "()"
		case "constructor":
			if x.home != nil {
				return x.Pos.errorf("a constructor must be in the main definition of its interface")
			}
			if d.Kind == "interface" && has(d.Ext, "Global") {
				return x.Pos.errorf("a global interface cannot have a constructor")
			}
			if has(x.Ext, "HTMLConstructor") {
				ctor = fmt.Sprintf("bind.HTMLConstructor(%q)", d.Name)
				continue
			}
			key = "constructor()"
		case "stringifier":
			if err := g.stringifier(d, x, method, add); err != nil {
				return err
			}
			continue
		case "iterable", "maplike", "setlike":
			if collection != "" {
				return x.Pos.errorf("%s is already %s", d.Name, collection)
			}
			collection = x.Kind
			continue
		}
		if strings.HasSuffix(key, "()") {
			if groups[key] == nil {
				order = append(order, key)
			}
			groups[key] = append(groups[key], x)
		}
		bare := strings.TrimSuffix(key, "()")
		if old, ok := declared[bare]; ok && (old != key || !strings.HasSuffix(key, "()")) {
			return x.Pos.errorf("%s is declared twice", x.Name)
		}
		declared[bare] = key
	}
	reserved := []string{}
	if collection != "" {
		reserved = []string{"entries", "keys", "values", "forEach"}
	}
	if collection == "maplike" || collection == "setlike" {
		reserved = append(reserved, "size", "has", "get")
	}
	for _, n := range reserved {
		if declared[n] != "" {
			return d.Pos.errorf("%s cannot have a member %s as it is %s", d.Name, n, collection)
		}
	}

	for _, x := range d.Members {
		switch x.Kind {
		case "const":
			lit, err := g.literal(x.Type, x.Value)
			if err != nil {
				return err
			}
			add(x, "Name: %q, Value: %s", x.Name, constValue(x, lit))
		case "attribute":
			if s, err := g.reflected(d, x); err != nil {
				return err
			} else if s != "" {
				if x.secure {
					s = "bind.Secure(" + s + ")"
				}
				members = append(members, s+",\n")
				continue
			}
			if err := g.attribute(d, x, method, static, add, binder); err != nil {
				return err
			}
		case "iterable":
			if x.Key == nil {
				if specials["indexed getter"] == nil {
					return x.Pos.errorf("an iterable without keys needs an indexed getter")
				}
				defaults = append(defaults, "bind.ArrayMethods()")
				continue
			}
			if specials["indexed getter"] != nil {
				return x.Pos.errorf("an iterable with keys cannot have an indexed getter")
			}
			k, v := g.goType(x.Key, ""), g.goType(x.Type, "")
			m, err := method(x.Pos, "Pairs", "() []idl.Pair["+k+", "+v+"]", "lists the entries of the iterable.")
			if err != nil {
				return err
			}
			defaults = append(defaults, fmt.Sprintf("bind.Pairs(%s, %s.%s, %s, %s)", class, self, m, g.conv("to", x.Key), g.conv("to", x.Type)))
		case "maplike", "setlike":
			v := g.goType(x.Type, "")
			typ, goKind := "*idl.Set["+v+"]", "SetEntries"
			convs := g.conv("from", x.Type) + ", " + g.conv("to", x.Type)
			if x.Kind == "maplike" {
				typ, goKind = "*idl.Map["+g.goType(x.Key, "")+", "+v+"]", "MapEntries"
				convs = g.conv("from", x.Key) + ", " + g.conv("from", x.Type) + ", " + g.conv("to", x.Key) + ", " + g.conv("to", x.Type)
			}
			m, err := method(x.Pos, goKind, "() "+typ, "holds the entries. The host changes it directly.")
			if err != nil {
				return err
			}
			defaults = append(defaults, fmt.Sprintf("bind.%s(%s, %s.%s, %t, %s)", goName(x.Kind), class, self, m, x.ReadOnly, convs))
		}
	}
	for _, key := range order {
		ops := groups[key]
		x := ops[0]
		var goNames []string
		for i, op := range ops {
			base := goName(op.Name)
			if x.Kind == "constructor" {
				base = "New"
			}
			if i > 0 {
				base += strconv.Itoa(i + 1)
				if op.home != x.home {
					return op.Pos.errorf("the overloads of %s must be in one definition", x.Name)
				}
				if !slices.Equal(op.exposure, x.exposure) || fmt.Sprint(op.Ext) != fmt.Sprint(x.Ext) {
					return op.Pos.errorf("overloads with different extended attributes are not supported")
				}
				if (op.Type != nil) && (op.Type.Name == "Promise") != (x.Type.Name == "Promise") {
					return op.Pos.errorf("either all overloads return a promise or none")
				}
			}
			ret := "(" + name + ", error)"
			if x.Kind != "constructor" {
				ret = result(g.goType(op.Type, ""))
			}
			sig := "(" + g.params(op.Args, "") + ") " + ret
			var n string
			var err error
			if x.Static || x.Kind == "constructor" {
				n, err = static(op.Pos, base, sig)
			} else {
				doc := ""
				if has(op.Ext, "NewObject") {
					doc = "returns a new object each time."
				}
				n, err = method(op.Pos, base, sig, doc)
			}
			if err != nil {
				return err
			}
			goNames = append(goNames, n)
			for _, sp := range specials {
				if sp.op == op {
					sp.method = n
				}
			}
		}
		body, need, err := g.operation(d, key, ops, goNames)
		if err != nil {
			return err
		}
		flags := g.flags(x)
		if x.Kind == "constructor" {
			length = need
			ctor = fmt.Sprintf("bind.Constructor(%q, %d, %s, func(c *bind.Ctx, self %sStatics) (idl.Object, error) {\n%s})", d.Name, need, flags, self, body)
			continue
		}
		b, recv := binder(x)
		add(x, "Name: %q, Length: %d, Call: %s(%s, %q, %d, %s, func(c *bind.Ctx, self %s) (js.Value, error) {\n%s})",
			x.Name, need, b, class, x.Name, need, flags, recv, body)
	}

	for i := range d.Ext {
		if e := &d.Ext[i]; e.Name == "LegacyFactoryFunction" {
			if err := g.factory(d, e, static); err != nil {
				return err
			}
		}
	}
	exotic, err := g.exotic(d, specials, method)
	if err != nil {
		return err
	}
	if specials["indexed getter"] != nil && collection == "" {
		defaults = append(defaults, "bind.ArrayMethods()[:1]")
	}

	fmt.Fprintf(&g.types, "// %s is an interface.\ntype %s interface {\n", name, name)
	if d.Parent != "" {
		fmt.Fprintf(&g.types, "%s\n", goName(d.Parent))
	} else {
		g.types.WriteString("idl.Object\n")
	}
	fmt.Fprintf(&g.types, "%s}\n\n", methods.String())
	if statics.Len() > 0 {
		fmt.Fprintf(&g.types, "// %sStatics has the constructors and static members of %s.\ntype %sStatics interface {\n%s}\n\n", name, name, name, statics.String())
	}
	if err := g.consts(d); err != nil {
		return err
	}
	g.class(d, exotic, append(defaults, "[]*js.Member{\n"+strings.Join(members, "")+"}"), ctor)
	if ctor != "" {
		fmt.Fprintf(&g.classes, "%s.Length = %d\n", class, length)
	}
	return nil
}

func constValue(x *Member, lit string) string {
	if x.Type.Name == "boolean" {
		return "js.Bool(" + lit + ")"
	}
	return "js.Number(" + lit + ")"
}

// class writes the class of an interface or of the constants of a callback
// interface.
func (g *gen) class(d *Definition, exotic string, members []string, ctor string) {
	class := classVar(d.Name)
	if d.Kind == "callback interface" {
		s := "[]*js.Member{\n"
		for _, x := range d.Members {
			if x.Kind == "const" {
				lit, _ := g.literal(x.Type, x.Value)
				s += fmt.Sprintf("{Name: %q, Value: %s},\n", x.Name, constValue(x, lit))
			}
		}
		members = []string{s + "}"}
	}
	fmt.Fprintf(&g.classes, "\nClasses[%q] = %s\n%s.Exposed = %#v\n", d.Name, class, class, exposed(d.Ext))
	if d.Parent != "" {
		fmt.Fprintf(&g.classes, "%s.Parent = %s\n", class, classVar(d.Parent))
	}
	if has(d.Ext, "Global") {
		fmt.Fprintf(&g.classes, "%s.Global = true\n", class)
	}
	if has(d.Ext, "SecureContext") {
		fmt.Fprintf(&g.classes, "%s.Secure = true\n", class)
	}
	if ctor != "" {
		fmt.Fprintf(&g.classes, "%s.New = %s\n", class, ctor)
	}
	if exotic != "" {
		fmt.Fprintf(&g.classes, "%s.Exotic = %s\n", class, exotic)
	}
	// What the interface declares comes last and replaces the defaults.
	for _, m := range members {
		if m != "[]*js.Member{\n}" {
			fmt.Fprintf(&g.classes, "%s.Members = append(%s.Members, %s...)\n", class, class, m)
		}
	}
}

func (g *gen) flags(x *Member) string {
	var list []string
	if x.Type != nil && x.Type.Name == "Promise" {
		list = append(list, "bind.Async")
	}
	if has(x.Ext, "CEReactions") {
		list = append(list, "bind.CEReactions")
	}
	if has(x.Ext, "LegacyLenientThis") {
		list = append(list, "bind.LenientThis")
	}
	if list == nil {
		return "0"
	}
	return strings.Join(list, "|")
}

type (
	methodFunc func(pos Pos, name, sig, doc string) (string, error)
	staticFunc func(pos Pos, name, sig string) (string, error)
	addFunc    func(x *Member, format string, args ...any)
)

func (g *gen) stringifier(d *Definition, x *Member, method methodFunc, add addFunc) error {
	if x.Name != "" { // toString calls the operation of that name
		return x.Pos.errorf("a stringifier operation cannot have a name")
	}
	m, err := method(x.Pos, "String", "() string", "is the stringifier.")
	if err != nil {
		return err
	}
	g.toString(d, x, m, add)
	return nil
}

func (g *gen) toString(d *Definition, x *Member, method string, add addFunc) {
	y := *x
	y.Ext = nil
	if has(x.Ext, "LegacyUnforgeable") {
		y.Ext = []Ext{{Name: "LegacyUnforgeable"}}
	}
	add(&y, "Name: \"toString\", Call: bind.Method(%s, \"toString\", 0, 0, func(c *bind.Ctx, self api.%s) (js.Value, error) { return bind.ToDOMString(c, self.%s()) })",
		classVar(d.Name), goName(d.Name), method)
}

func (g *gen) attribute(d *Definition, x *Member, method methodFunc, static staticFunc, add addFunc, binder func(*Member) (string, string)) error {
	typ, name, class := g.goType(x.Type, ""), goName(x.Name), classVar(d.Name)
	claim := func(name, sig, doc string) (string, error) {
		if x.Static {
			return static(x.Pos, name, sig)
		}
		return method(x.Pos, name, sig, doc)
	}
	doc := ""
	switch {
	case has(x.Ext, "SameObject"):
		doc = "must return the same object each time."
	case has(x.Ext, "NewObject"):
		doc = "returns a new object each time."
	}
	throws, ret := has(x.Ext, "Throws"), typ
	if throws {
		ret = "(" + typ + ", error)"
	}
	getter, err := claim(name, "() "+ret, doc)
	if err != nil {
		return err
	}
	b, recv := binder(x)
	to := g.conv("to", x.Type)
	get := fmt.Sprintf("return %s(c, self.%s())", to, getter)
	switch {
	case throws:
		get = fmt.Sprintf("x, err := self.%s()\nif err != nil { return js.Value{}, err }\nreturn %s(c, x)", getter, to)
	case x.Type.Name == "Promise":
		get = fmt.Sprintf("return bind.ToStoredPromise(%s)(c, self.%s())", g.conv("to", x.Type.Params[0]), getter)
	case x.Static:
	case has(x.Ext, "SameObject"):
		get = fmt.Sprintf("return bind.Once(c, %q, self.%s, %s)", x.Name, getter, to)
	case x.Type.Name == "FrozenArray" && x.Type.Nullable:
		get = fmt.Sprintf("return bind.Same(c, %q, self.%s(), %s, bind.SameOptionalItems)", x.Name, getter, to)
	case x.Type.Name == "FrozenArray":
		get = fmt.Sprintf("return bind.Same(c, %q, self.%s(), %s, bind.SameItems)", x.Name, getter, to)
	}
	getFlags := "0"
	switch {
	case x.Type.Name == "Promise":
		getFlags = "bind.Async"
	case has(x.Ext, "LegacyLenientThis"):
		getFlags = "bind.LenientThis"
	}
	s := fmt.Sprintf("Name: %q, Get: %s(%s, %q, 0, %s, func(c *bind.Ctx, self %s) (js.Value, error) { %s })", x.Name, b, class, x.Name, getFlags, recv, get)
	switch e := find(x.Ext, "PutForwards"); {
	case e != nil:
		s += fmt.Sprintf(", Set: bind.PutForwards(%s, %q, %q, %s)", class, x.Name, e.Values[0], g.flags(x))
	case has(x.Ext, "Replaceable"):
		s += fmt.Sprintf(", Set: bind.Replace(%s, %q)", class, x.Name)
	case has(x.Ext, "ReflectSetter"):
		r, err := g.reflection(x)
		if err != nil {
			return err
		}
		s += fmt.Sprintf(", Set: bind.ReflectSetter(%s, %q, %s, %s)", class, x.Name, g.flags(x), r)
	case !x.ReadOnly:
		setter, err := claim("Set"+name, "(value "+typ+") error", "")
		if err != nil {
			return err
		}
		from := g.conv("from", x.Type)
		if g.lenient(x.Type) {
			from = g.lenientConv(x.Type)
		}
		read := fmt.Sprintf("v, err := bind.Arg(c, 0, %s)\nif err != nil { return js.Value{}, err }\n", from)
		if g.kind(x.Type) == "enum" && !x.Type.Nullable {
			read = fmt.Sprintf("v, ok, err := bind.EnumSetter(c, c.Call.Arg(0), %s)\nif err != nil || !ok { return js.Value{}, err }\n", g.enumValues(g.defs[x.Type.Name]))
		}
		s += fmt.Sprintf(", Set: %s(%s, %q, 0, %s, func(c *bind.Ctx, self %s) (js.Value, error) {\n%sreturn js.Value{}, self.%s(v)\n})",
			b, class, x.Name, g.flags(x), recv, read, setter)
	}
	add(x, "%s", s)
	if x.Special == "stringifier" {
		g.toString(d, x, getter, add)
	}
	return nil
}

// required is the number of arguments that a call needs. Optional ones before
// the last required one count.
func required(args []*Arg) int {
	for i, a := range slices.Backward(args) {
		if !a.Optional && !a.Variadic {
			return i + 1
		}
	}
	return 0
}

// operation writes the body of an operation with its overloads.
func (g *gen) operation(d *Definition, key string, ops []*Member, methods []string) (string, int, error) {
	need := required(ops[0].Args)
	for _, op := range ops {
		need = min(need, required(op.Args))
	}
	call := func(op *Member, method string) (string, error) {
		s, args := "", []string{}
		for i, a := range op.Args {
			from, v := g.conv("from", a.Type), fmt.Sprint("a", i)
			switch {
			case a.Variadic:
				s += fmt.Sprintf("%s, err := bind.RestArgs(c, %d, %s)\n", v, i, from)
				v += "..."
			case a.Optional && a.Default == nil:
				s += fmt.Sprintf("%s, err := bind.OptArg(c, %d, %s)\n", v, i, from)
			case a.Optional && a.Default.Kind != "{}":
				lit, err := g.literal(a.Type, a.Default)
				if err != nil {
					return "", err
				}
				s += fmt.Sprintf("%s, err := bind.DefArg[%s](c, %d, %s, %s)\n", v, g.goType(a.Type, "api."), i, from, lit)
			default:
				s += fmt.Sprintf("%s, err := bind.Arg(c, %d, %s)\n", v, i, from)
			}
			fail := "js.Value{}"
			if op.Kind == "constructor" {
				fail = "nil"
			}
			s += "if err != nil { return " + fail + ", err }\n"
			args = append(args, v)
		}
		run := "self." + method + "(" + strings.Join(args, ", ") + ")"
		switch {
		case op.Kind == "constructor":
			s += "return " + run + "\n"
		case op.Type.Name == "undefined":
			s += "return js.Value{}, " + run + "\n"
		default:
			s += "r, err := " + run + "\nif err != nil { return js.Value{}, err }\nreturn " + g.conv("to", op.Type) + "(c, r)\n"
		}
		return s, nil
	}
	if len(ops) == 1 {
		s, err := call(ops[0], methods[0])
		return s, need, err
	}
	before, err := g.checkOverloads(ops)
	if err != nil {
		return "", 0, err
	}
	table := "overloads" + goName(d.Name) + goName(strings.ReplaceAll(strings.TrimSuffix(key, "()"), " ", "-"))
	fmt.Fprintf(&g.vars, "var %s []bind.Overload\n", table)
	list := table + " = []bind.Overload{\n"
	body := "n, err := bind.Pick(c, " + table + "...)\nif err != nil { return js.Value{}, err }\nswitch n {\n"
	if ops[0].Kind == "constructor" {
		body = strings.Replace(body, "js.Value{}", "nil", 1)
	}
	for i, op := range ops {
		var tests, early, optional []string
		variadic := false
		for i, a := range op.Args {
			tests = append(tests, g.test(a.Type))
			if a.Optional {
				optional = append(optional, strconv.Itoa(i))
			}
			if i < before {
				early = append(early, "bind.Early("+g.conv("from", a.Type)+")")
			}
			variadic = variadic || a.Variadic
		}
		list += fmt.Sprintf("{Args: []bind.Test{%s}, Required: %d, Variadic: %t", strings.Join(tests, ", "), required(op.Args), variadic)
		if optional != nil {
			list += ", Optional: []int{" + strings.Join(optional, ", ") + "}"
		}
		if early != nil {
			list += ", Early: []func(*bind.Ctx, js.Value) (any, error){" + strings.Join(early, ", ") + "}"
		}
		list += "},\n"
		s, err := call(op, methods[i])
		if err != nil {
			return "", 0, err
		}
		if i < len(ops)-1 {
			body += fmt.Sprintf("case %d:\n%s", i, s)
		} else {
			body += "default:\n" + s
		}
	}
	g.convs.WriteString(list + "}\n")
	return body + "}\n", need, nil
}

// checkOverloads checks that for each number of arguments one argument tells all
// overloads apart, and that the arguments before it are the same. It returns how
// many arguments can come before such an argument.
func (g *gen) checkOverloads(ops []*Member) (before int, err error) {
	longest := 0
	for _, op := range ops {
		longest = max(longest, len(op.Args))
	}
	variadic := func(op *Member) bool { return len(op.Args) > 0 && op.Args[len(op.Args)-1].Variadic }
	at := func(op *Member, i int) *Arg { return op.Args[min(i, len(op.Args)-1)] }
	for n := 0; n <= longest+1; n++ {
		var left []*Member
		for _, op := range ops {
			if n >= required(op.Args) && (n <= len(op.Args) || variadic(op)) {
				left = append(left, op)
			}
		}
		// pairs calls f for each pair until it returns false.
		pairs := func(f func(a, b *Member) bool) bool {
			for i, a := range left {
				for _, b := range left[:i] {
					if !f(a, b) {
						return false
					}
				}
			}
			return true
		}
		if len(left) < 2 {
			continue
		}
		k := 0
		for k < n && !pairs(func(a, b *Member) bool { return g.distinguishable(at(a, k).Type, at(b, k).Type) }) {
			k++
		}
		if k == n {
			return 0, left[1].Pos.errorf("this overload and the one at line %d cannot be told apart by one of %d argument(s)", left[0].Pos.Line, n)
		}
		for i := range k {
			var pos Pos
			if !pairs(func(a, b *Member) bool {
				x, y := at(a, i), at(b, i)
				pos = a.Pos
				return g.typeName(x.Type) == g.typeName(y.Type) && x.Optional == y.Optional && x.Variadic == y.Variadic
			}) {
				return 0, pos.errorf("argument %d must be the same in all overloads, as argument %d tells them apart", i+1, k+1)
			}
		}
		before = max(before, k)
	}
	return before, nil
}

// special is a getter, setter or deleter.
type special struct {
	slot   string
	op     *Member
	method string
}

// exotic writes the indexed and named access of an interface. Slots that it
// does not declare come from its parents.
func (g *gen) exotic(d *Definition, own map[string]*special, method methodFunc) (string, error) {
	g.specials[d.Name] = own
	names := map[string]string{"indexed getter": "Index", "indexed setter": "SetIndex", "getter": "Named", "setter": "SetNamed", "deleter": "DeleteNamed"}
	for _, slot := range []string{"indexed getter", "indexed setter", "getter", "setter", "deleter"} {
		sp := own[slot]
		if sp == nil || sp.method != "" {
			continue
		}
		m, err := method(sp.op.Pos, names[slot], "("+g.params(sp.op.Args, "")+") "+result(g.goType(sp.op.Type, "")), "is the "+slot+".")
		if err != nil {
			return "", err
		}
		sp.method = m
	}
	all := map[string]*special{}
	for p := d; p != nil; p = g.defs[p.Parent] {
		for slot, sp := range g.specials[p.Name] {
			if all[slot] == nil {
				all[slot] = sp
			}
		}
	}
	legacy := has(d.Ext, "LegacyOverrideBuiltIns") || has(d.Ext, "LegacyUnenumerableNamedProperties")
	if len(own) == 0 && !legacy {
		return "", nil
	}
	fail := func(s string) (string, error) { return "", d.Pos.errorf("%s %s", d.Name, s) }
	index, named := all["indexed getter"], all["getter"]
	switch {
	case has(d.Ext, "Global"):
		return fail("is global and cannot have indexed or named properties")
	case all["indexed setter"] != nil && index == nil, (all["setter"] != nil || all["deleter"] != nil || legacy) && named == nil:
		return fail("needs a getter for its named or indexed properties")
	}
	var s strings.Builder
	self := "api." + goName(d.Name)
	get := func(field, wrapper, key string, sp *special) {
		fmt.Fprintf(&s, "%s: bind.%s(func(c *bind.Ctx, self %s, key %s) (js.Value, error) {\nr, err := self.%s(key)\n"+
			"if err != nil { return js.Value{}, err }\nreturn %s(c, r)\n}),\n", field, wrapper, self, key, sp.method, g.conv("to", sp.op.Type))
	}
	set := func(field, key string, sp *special) {
		ret := "return self." + sp.method + "(key, x)"
		if sp.op.Type.Name != "undefined" {
			ret = "_, err = self." + sp.method + "(key, x)\nreturn err"
		}
		fmt.Fprintf(&s, "%s: bind.SetKey(%s, func(c *bind.Ctx, self %s, key %s, v js.Value) error {\nx, err := %s(c, v)\n"+
			"if err != nil { return err }\n%s\n}),\n", field, g.flags(sp.op), self, key, g.conv("from", sp.op.Args[1].Type), ret)
	}
	if index != nil {
		ok := false
		for p := d; p != nil; p = g.defs[p.Parent] {
			ok = ok || slices.ContainsFunc(p.Members, func(x *Member) bool {
				return x.Kind == "attribute" && x.Name == "length" && x.Type.Name == "unsigned long" && !x.Type.Nullable && !x.Static
			})
		}
		if !ok {
			return fail("needs an attribute unsigned long length for its indexed getter")
		}
		fmt.Fprintf(&s, "Len: func(obj any) uint32 { return obj.(%s).Length() },\n", self)
		get("Index", "Index", "uint32", index)
	}
	if sp := all["indexed setter"]; sp != nil {
		set("SetIndex", "uint32", sp)
	}
	if named != nil {
		if own["getter"] != nil {
			for _, m := range [][3]string{{"SupportedNames", "() []string", "lists the named properties in order."},
				{"SupportsName", "(name string) bool", "tells whether there is a named property."}} {
				if _, err := method(d.Pos, m[0], m[1], m[2]); err != nil {
					return "", err
				}
			}
		}
		fmt.Fprintf(&s, "Names: func(obj any) []string { return obj.(%s).SupportedNames() },\n", self)
		fmt.Fprintf(&s, "HasKey: func(obj any, name string) bool { return obj.(%s).SupportsName(name) },\n", self)
		get("Named", "Named", "string", named)
	}
	if sp := all["setter"]; sp != nil {
		set("SetNamed", "string", sp)
	}
	if sp := all["deleter"]; sp != nil {
		ret := "return true, self." + sp.method + "(key)"
		if sp.op.Type.Name == "boolean" {
			ret = "return self." + sp.method + "(key)"
		}
		fmt.Fprintf(&s, "DeleteNamed: bind.DeleteKey(%s, func(self %s, key string) (bool, error) { %s }),\n", g.flags(sp.op), self, ret)
	}
	for _, e := range [][2]string{{"LegacyOverrideBuiltIns", "OverrideBuiltins"}, {"LegacyUnenumerableNamedProperties", "HiddenNames"}} {
		for p := d; p != nil; p = g.defs[p.Parent] {
			if has(p.Ext, e[0]) {
				s.WriteString(e[1] + ": true,\n")
				break
			}
		}
	}
	return "&js.Exotic{\n" + s.String() + "}", nil
}
