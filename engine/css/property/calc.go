package property

import (
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Limits on math functions from hostile input.
const (
	maxMathDepth = 32
	maxMathNodes = 512
)

// Math is a node of a math function tree: a number, percentage or dimension
// (Op 'v'), a sum ('+'), a product ('*'), a reciprocal ('/') or a function
// ('f').
type Math struct {
	Op   byte
	Name string // function name
	Unit string // "", "%" or a unit, for 'v'
	Num  float64
	Kids []*Math
}

// baseType is the type of a math expression.
type baseType uint8

const (
	tNumber baseType = iota + 1
	tPercent
	tLength
	tAngle
	tTime
	tFrequency
	tResolution
	tFlex
	// tLengthPercent is a mix of lengths and percentages.
	tLengthPercent
)

var units = map[string]baseType{
	"px": tLength, "cm": tLength, "mm": tLength, "q": tLength, "in": tLength, "pt": tLength, "pc": tLength,
	"em": tLength, "ex": tLength, "cap": tLength, "ch": tLength, "ic": tLength, "lh": tLength,
	"rem": tLength, "rex": tLength, "rcap": tLength, "rch": tLength, "ric": tLength, "rlh": tLength,
	"deg": tAngle, "grad": tAngle, "rad": tAngle, "turn": tAngle,
	"s": tTime, "ms": tTime, "hz": tFrequency, "khz": tFrequency,
	"dpi": tResolution, "dpcm": tResolution, "dppx": tResolution, "x": tResolution,
	"fr": tFlex,
}

func init() {
	for _, p := range []string{"", "s", "l", "d"} {
		for _, u := range []string{"vw", "vh", "vi", "vb", "vmin", "vmax"} {
			units[p+u] = tLength
		}
	}
	for _, u := range []string{"cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax"} {
		units[u] = tLength
	}
}

// canonicalUnit converts absolute units to px, deg, s, hz or dppx.
func canonicalUnit(n float64, u string) (float64, string) {
	switch u {
	case "cm":
		return n * 96 / 2.54, "px"
	case "mm":
		return n * 96 / 25.4, "px"
	case "q":
		return n * 96 / 101.6, "px"
	case "in":
		return n * 96, "px"
	case "pt":
		return n * 96 / 72, "px"
	case "pc":
		return n * 16, "px"
	case "grad":
		return n * 0.9, "deg"
	case "rad":
		return n * 180 / math.Pi, "deg"
	case "turn":
		return n * 360, "deg"
	case "ms":
		return n / 1000, "s"
	case "khz":
		return n * 1000, "hz"
	case "dpi":
		return n / 96, "dppx"
	case "dpcm":
		return n * 2.54 / 96, "dppx"
	case "x":
		return n, "dppx"
	}
	return n, u
}

var mathFunctions = map[string]bool{
	"calc": true, "min": true, "max": true, "clamp": true, "round": true, "mod": true, "rem": true,
	"abs": true, "sign": true, "sin": true, "cos": true, "tan": true, "asin": true, "acos": true,
	"atan": true, "atan2": true, "pow": true, "sqrt": true, "hypot": true, "log": true, "exp": true,
	"-webkit-calc": true,
}

type mathParser struct {
	nodes int
	// percent is the type percentages resolve against, or 0 when they keep
	// their own type.
	percent baseType
}

// parseMath parses a math function and returns its tree and type.
func parseMath(v *syntax.Value, percent baseType) (*Math, baseType, bool) {
	p := mathParser{percent: percent}
	m, t, ok := p.function(v, 0)
	if !ok {
		return nil, 0, false
	}
	return m.simplify(nil), t, true
}

func (p *mathParser) merge(a, b baseType) (baseType, bool) {
	if a == 0 || a == b {
		return b, true
	}
	lp := func(t baseType) bool { return t == tLength || t == tPercent || t == tLengthPercent }
	if p.percent == tLength && lp(a) && lp(b) {
		return tLengthPercent, true
	}
	return 0, false
}

func (p *mathParser) function(v *syntax.Value, depth int) (*Math, baseType, bool) {
	name := syntax.Lower(v.Text)
	if name == "-webkit-calc" {
		name = "calc"
	}
	args := syntax.Split(v.Args)
	if depth > maxMathDepth || len(args) == 0 {
		return nil, 0, false
	}
	strategy := ""
	if name == "round" {
		if a := args[0]; len(a) == 1 && a[0].Type == syntax.Ident {
			switch s := syntax.Lower(a[0].Text); s {
			case "nearest", "up", "down", "to-zero":
				strategy, args = s, args[1:]
			default:
				return nil, 0, false
			}
		}
	}
	node := &Math{Op: 'f', Name: name, Unit: strategy}
	var typ baseType
	var types []baseType
	for i, a := range args {
		// clamp() takes none for a bound.
		if name == "clamp" && i != 1 && len(a) == 1 && a[0].Is("none") {
			node.Kids = append(node.Kids, &Math{Op: 'v', Name: "none"})
			types = append(types, 0)
			continue
		}
		k, t, ok := p.sum(a, depth)
		if !ok {
			return nil, 0, false
		}
		node.Kids = append(node.Kids, k)
		types = append(types, t)
		if typ, ok = p.merge(typ, t); !ok {
			return nil, 0, false
		}
	}
	n := len(node.Kids)
	switch name {
	case "calc":
		if n != 1 {
			return nil, 0, false
		}
		return node.Kids[0], typ, true
	case "min", "max", "hypot":
		return node, typ, n > 0
	case "clamp":
		return node, typ, n == 3
	case "abs":
		return node, typ, n == 1
	case "sign":
		return node, tNumber, n == 1
	case "round":
		if n == 1 && typ == tNumber {
			node.Kids = append(node.Kids, &Math{Op: 'v', Num: 1})
			return node, typ, true
		}
		return node, typ, n == 2
	case "mod", "rem":
		return node, typ, n == 2
	case "sin", "cos", "tan":
		return node, tNumber, n == 1 && (typ == tNumber || typ == tAngle)
	case "asin", "acos", "atan":
		return node, tAngle, n == 1 && typ == tNumber
	case "atan2":
		return node, tAngle, n == 2 && types[0] == types[1]
	case "sqrt", "exp":
		return node, tNumber, n == 1 && typ == tNumber
	case "pow":
		return node, tNumber, n == 2 && typ == tNumber
	case "log":
		return node, tNumber, (n == 1 || n == 2) && typ == tNumber
	}
	return nil, 0, false
}

func (p *mathParser) sum(v []syntax.Value, depth int) (*Math, baseType, bool) {
	node := &Math{Op: '+'}
	var typ baseType
	i := 0
	neg := false
	for {
		k, t, next, ok := p.product(v, i, depth)
		if !ok {
			return nil, 0, false
		}
		if neg {
			k = &Math{Op: '*', Kids: []*Math{{Op: 'v', Num: -1}, k}}
		}
		if typ, ok = p.merge(typ, t); !ok {
			return nil, 0, false
		}
		node.Kids = append(node.Kids, k)
		i = next
		if i >= len(v) {
			break
		}
		// + and - need white space on both sides.
		if v[i].Type != syntax.Whitespace || i+3 > len(v) || !v[i+1].IsDelim("+") && !v[i+1].IsDelim("-") || v[i+2].Type != syntax.Whitespace {
			return nil, 0, false
		}
		neg = v[i+1].IsDelim("-")
		i += 3
	}
	if len(node.Kids) == 1 {
		return node.Kids[0], typ, true
	}
	return node, typ, true
}

func (p *mathParser) product(v []syntax.Value, i, depth int) (*Math, baseType, int, bool) {
	node := &Math{Op: '*'}
	var typ baseType = tNumber
	invert := false
	for {
		for i < len(v) && v[i].Type == syntax.Whitespace {
			i++
		}
		if i >= len(v) {
			return nil, 0, 0, false
		}
		k, t, ok := p.leaf(&v[i], depth)
		if !ok {
			return nil, 0, 0, false
		}
		i++
		switch {
		case invert && t != tNumber:
			return nil, 0, 0, false
		case invert:
			k = &Math{Op: '/', Kids: []*Math{k}}
		case typ == tNumber:
			typ = t
		case t != tNumber:
			return nil, 0, 0, false
		}
		node.Kids = append(node.Kids, k)
		j := i
		for j < len(v) && v[j].Type == syntax.Whitespace {
			j++
		}
		if j >= len(v) || !v[j].IsDelim("*") && !v[j].IsDelim("/") {
			break
		}
		invert = v[j].IsDelim("/")
		i = j + 1
	}
	if len(node.Kids) == 1 {
		return node.Kids[0], typ, i, true
	}
	return node, typ, i, true
}

func (p *mathParser) leaf(v *syntax.Value, depth int) (*Math, baseType, bool) {
	p.nodes++
	if p.nodes > maxMathNodes {
		return nil, 0, false
	}
	switch v.Type {
	case syntax.Number:
		return &Math{Op: 'v', Num: v.Num}, tNumber, true
	case syntax.Percentage:
		return &Math{Op: 'v', Num: v.Num, Unit: "%"}, tPercent, true
	case syntax.Dimension:
		u := syntax.Lower(v.Text)
		t := units[u]
		if t == 0 || t == tFlex {
			return nil, 0, false
		}
		n, u := canonicalUnit(v.Num, u)
		return &Math{Op: 'v', Num: n, Unit: u}, t, true
	case syntax.Ident:
		var n float64
		switch syntax.Lower(v.Text) {
		case "e":
			n = math.E
		case "pi":
			n = math.Pi
		case "infinity":
			n = math.Inf(1)
		case "-infinity":
			n = math.Inf(-1)
		case "nan":
			n = math.NaN()
		default:
			return nil, 0, false
		}
		return &Math{Op: 'v', Num: n}, tNumber, true
	case syntax.OpenParen:
		return p.sum(syntax.Trim(v.Args), depth+1)
	case syntax.Function:
		if mathFunctions[syntax.Lower(v.Text)] {
			return p.function(v, depth+1)
		}
	}
	return nil, 0, false
}

func leaf(n float64, u string) *Math { return &Math{Op: 'v', Num: n, Unit: u} }

// scale multiplies every term of m by f.
func (m *Math) scale(f float64) *Math {
	switch m.Op {
	case 'v':
		return leaf(m.Num*f, m.Unit)
	case '+':
		out := &Math{Op: '+'}
		for _, k := range m.Kids {
			out.Kids = append(out.Kids, k.scale(f))
		}
		return out
	}
	return &Math{Op: '*', Kids: []*Math{leaf(f, ""), m}}
}

// simplify folds what can be folded. resolve turns relative units into
// absolute ones. It may be nil.
func (m *Math) simplify(resolve func(float64, string) (float64, string)) *Math {
	if m.Op == 'v' {
		if resolve != nil && m.Name == "" {
			n, u := resolve(m.Num, m.Unit)
			return leaf(n, u)
		}
		return m
	}
	kids := make([]*Math, len(m.Kids))
	for i, k := range m.Kids {
		kids[i] = k.simplify(resolve)
	}
	switch m.Op {
	case '+':
		var terms []*Math
		at := map[string]int{}
		var add func(k *Math)
		add = func(k *Math) {
			if k.Op == '+' {
				for _, c := range k.Kids {
					add(c)
				}
				return
			}
			if k.Op == 'v' {
				if i, ok := at[k.Unit]; ok {
					terms[i] = leaf(terms[i].Num+k.Num, k.Unit)
					return
				}
				at[k.Unit] = len(terms)
			}
			terms = append(terms, k)
		}
		for _, k := range kids {
			add(k)
		}
		if len(terms) == 1 {
			return terms[0]
		}
		// Numbers first, then percentages, then units in name order.
		rank := func(m *Math) string {
			switch {
			case m.Op != 'v':
				return "~"
			case m.Unit == "%":
				return "!"
			}
			return m.Unit
		}
		slices.SortStableFunc(terms, func(a, b *Math) int { return strings.Compare(rank(a), rank(b)) })
		return &Math{Op: '+', Kids: terms}
	case '*':
		f := 1.0
		var rest []*Math
		var add func(k *Math)
		add = func(k *Math) {
			switch {
			case k.Op == '*':
				for _, c := range k.Kids {
					add(c)
				}
			case k.Op == 'v' && k.Unit == "":
				f *= k.Num
			case k.Op == '/' && k.Kids[0].Op == 'v' && k.Kids[0].Unit == "":
				f /= k.Kids[0].Num
			default:
				rest = append(rest, k)
			}
		}
		for _, k := range kids {
			add(k)
		}
		switch {
		case len(rest) == 0:
			return leaf(f, "")
		case len(rest) == 1:
			if f == 1 {
				return rest[0]
			}
			return rest[0].scale(f)
		}
		if f != 1 {
			rest = append([]*Math{leaf(f, "")}, rest...)
		}
		return &Math{Op: '*', Kids: rest}
	case '/':
		return &Math{Op: '/', Kids: kids}
	}
	out := &Math{Op: 'f', Name: m.Name, Unit: m.Unit, Kids: kids}
	if r := out.eval(); r != nil {
		return r
	}
	return out
}

// eval computes a function whose arguments share one resolved unit.
func (m *Math) eval() *Math {
	unit := ""
	var a []float64
	for i, k := range m.Kids {
		if k.Name == "none" {
			a = append(a, math.Inf(2*i-1))
			continue
		}
		if k.Op != 'v' {
			return nil
		}
		if len(a) > 0 && i > 0 && unit != k.Unit && !(m.Name == "clamp" && m.Kids[0].Name == "none" && i == 1) {
			return nil
		}
		unit = k.Unit
		a = append(a, k.Num)
	}
	// Percentages and font relative units cannot be compared yet.
	if t := units[unit]; t == tLength && unit != "px" {
		return nil
	}
	if unit == "%" && m.Name != "abs" {
		return nil
	}
	rad := func() float64 {
		if unit == "deg" {
			return a[0] * math.Pi / 180
		}
		return a[0]
	}
	switch m.Name {
	case "min":
		return leaf(slices.Min(a), unit)
	case "max":
		return leaf(slices.Max(a), unit)
	case "clamp":
		return leaf(max(a[0], min(a[1], a[2])), unit)
	case "abs":
		return leaf(math.Abs(a[0]), unit)
	case "sign":
		s := a[0]
		if s > 0 {
			s = 1
		} else if s < 0 {
			s = -1
		}
		return leaf(s, "")
	case "round":
		v, step := a[0], math.Abs(a[1])
		lo, hi := math.Floor(v/step)*step, math.Ceil(v/step)*step
		r := lo
		switch m.Unit {
		case "up":
			r = hi
		case "down":
		case "to-zero":
			if v < 0 {
				r = hi
			}
		default:
			if v-lo >= hi-v {
				r = hi
			}
		}
		return leaf(r, unit)
	case "mod":
		r := math.Mod(a[0], a[1])
		if r != 0 && (r < 0) != (a[1] < 0) {
			r += a[1]
		}
		return leaf(r, unit)
	case "rem":
		return leaf(math.Mod(a[0], a[1]), unit)
	case "sin":
		return leaf(math.Sin(rad()), "")
	case "cos":
		return leaf(math.Cos(rad()), "")
	case "tan":
		return leaf(math.Tan(rad()), "")
	case "asin":
		return leaf(math.Asin(a[0])*180/math.Pi, "deg")
	case "acos":
		return leaf(math.Acos(a[0])*180/math.Pi, "deg")
	case "atan":
		return leaf(math.Atan(a[0])*180/math.Pi, "deg")
	case "atan2":
		return leaf(math.Atan2(a[0], a[1])*180/math.Pi, "deg")
	case "pow":
		return leaf(math.Pow(a[0], a[1]), "")
	case "sqrt":
		return leaf(math.Sqrt(a[0]), "")
	case "exp":
		return leaf(math.Exp(a[0]), "")
	case "log":
		if len(a) == 2 {
			return leaf(math.Log(a[0])/math.Log(a[1]), "")
		}
		return leaf(math.Log(a[0]), "")
	case "hypot":
		r := 0.0
		for _, x := range a {
			r = math.Hypot(r, x)
		}
		return leaf(r, unit)
	}
	return nil
}

// String writes m as a math function.
func (m *Math) String() string {
	var b strings.Builder
	if m.Op != 'f' {
		b.WriteString("calc(")
		m.write(&b, false)
		b.WriteByte(')')
	} else {
		m.write(&b, false)
	}
	return b.String()
}

func (m *Math) write(b *strings.Builder, paren bool) {
	switch m.Op {
	case 'v':
		switch {
		case m.Name != "":
			b.WriteString(m.Name)
		case math.IsInf(m.Num, 0) || math.IsNaN(m.Num):
			s := "infinity"
			if math.IsNaN(m.Num) {
				s = "NaN"
			} else if m.Num < 0 {
				s = "-infinity"
			}
			b.WriteString(s)
			if m.Unit != "" {
				b.WriteString(" * 1" + m.Unit)
			}
		default:
			b.WriteString(syntax.FormatNumber(m.Num) + m.Unit)
		}
	case 'f':
		b.WriteString(m.Name + "(")
		if m.Name == "round" && m.Unit != "" && m.Unit != "nearest" {
			b.WriteString(m.Unit + ", ")
		}
		for i, k := range m.Kids {
			if i > 0 {
				b.WriteString(", ")
			}
			k.write(b, false)
		}
		b.WriteByte(')')
	case '+', '*':
		if paren {
			b.WriteByte('(')
		}
		kids := m.Kids
		if m.Op == '*' && len(kids) == 2 && kids[0].Op == 'v' && kids[0].Unit == "" {
			kids = []*Math{kids[1], kids[0]}
		}
		for i, k := range kids {
			switch {
			case i == 0:
			case m.Op == '*' && k.Op == '/':
				b.WriteString(" / ")
				k.Kids[0].write(b, true)
				continue
			case m.Op == '*':
				b.WriteString(" * ")
			case k.Op == 'v' && k.Num < 0:
				b.WriteString(" - ")
				k = leaf(-k.Num, k.Unit)
			default:
				b.WriteString(" + ")
			}
			k.write(b, true)
		}
		if paren {
			b.WriteByte(')')
		}
	case '/':
		b.WriteString("1 / ")
		m.Kids[0].write(b, true)
	}
}
