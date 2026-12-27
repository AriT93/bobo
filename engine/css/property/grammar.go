package property

// A small matcher for the value definition syntax of the specifications.

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AriT93/bobo/engine/css/syntax"
)

type nodeKind uint8

const (
	nKeyword nodeKind = iota
	nComma
	nSlash
	nType
	nRef  // <'property'>
	nName // <name>, defined in definitions
	nFunc
	nSeq
	nAll  // &&
	nSome // ||
	nOne  // |
	nRepeat
)

type node struct {
	kind     nodeKind
	name     string
	kids     []*node
	min, max int  // repetitions
	commas   bool // #
	lo, hi   float64
}

const unbounded = 1 << 20

type grammarParser struct {
	toks []string
	i    int
}

func lexGrammar(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		c := s[i]
		j := i + 1
		switch {
		case c == ' ':
			i++
			continue
		case c == '<':
			j = i + strings.IndexByte(s[i:], '>') + 1
		case c == '{' || c == '|' && j < len(s) && s[j] == '|' || c == '&':
			if c == '{' {
				j = i + strings.IndexByte(s[i:], '}') + 1
			} else {
				j++
			}
		case strings.IndexByte("[]|?*+#,/()", c) >= 0:
		default:
			for j < len(s) && strings.IndexByte(" []|?*+#,/()<{&", s[j]) < 0 {
				j++
			}
			if j < len(s) && s[j] == '(' {
				j++
			}
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

func (p *grammarParser) peek() string {
	if p.i < len(p.toks) {
		return p.toks[p.i]
	}
	return ""
}

func parseGrammar(s string) *node {
	p := &grammarParser{toks: lexGrammar(s)}
	n := p.one()
	if p.i != len(p.toks) {
		panic("bad grammar: " + s)
	}
	return n
}

func (p *grammarParser) level(kind nodeKind, sep string, next func() *node) *node {
	n := next()
	if p.peek() != sep {
		return n
	}
	out := &node{kind: kind, kids: []*node{n}}
	for p.peek() == sep {
		p.i++
		out.kids = append(out.kids, next())
	}
	return out
}

func (p *grammarParser) one() *node  { return p.level(nOne, "|", p.some) }
func (p *grammarParser) some() *node { return p.level(nSome, "||", p.all) }
func (p *grammarParser) all() *node  { return p.level(nAll, "&&", p.seq) }

func (p *grammarParser) seq() *node {
	var kids []*node
	for {
		switch p.peek() {
		case "", "]", "|", "||", "&&", ")":
			if len(kids) == 1 {
				return kids[0]
			}
			return &node{kind: nSeq, kids: kids}
		}
		kids = append(kids, p.term())
	}
}

func (p *grammarParser) term() *node {
	t := p.toks[p.i]
	p.i++
	var n *node
	switch {
	case t == "[":
		n = p.one()
		p.i++
	case t == ",":
		n = &node{kind: nComma}
	case t == "/":
		n = &node{kind: nSlash}
	case t[0] == '<':
		n = typeNode(t[1 : len(t)-1])
	case t[len(t)-1] == '(':
		n = &node{kind: nFunc, name: t[:len(t)-1], kids: []*node{p.one()}}
		p.i++
	default:
		n = &node{kind: nKeyword, name: t}
	}
	for {
		lo, hi, commas := 0, 0, false
		switch m := p.peek(); {
		case m == "?":
			hi = 1
		case m == "*":
			hi = unbounded
		case m == "+":
			lo, hi = 1, unbounded
		case m == "#":
			lo, hi, commas = 1, unbounded, true
		case m != "" && m[0] == '{':
			a, b, found := strings.Cut(m[1:len(m)-1], ",")
			lo, _ = strconv.Atoi(a)
			hi = lo
			if found {
				if hi, _ = strconv.Atoi(b); b == "" {
					hi = unbounded
				}
			}
		default:
			return n
		}
		p.i++
		if commas && p.peek() != "" && p.peek()[0] == '{' {
			m := p.toks[p.i]
			a, b, found := strings.Cut(m[1:len(m)-1], ",")
			p.i++
			lo, _ = strconv.Atoi(a)
			hi = lo
			if found {
				if hi, _ = strconv.Atoi(b); b == "" {
					hi = unbounded
				}
			}
		}
		n = &node{kind: nRepeat, kids: []*node{n}, min: lo, max: hi, commas: commas}
	}
}

func typeNode(s string) *node {
	if strings.HasPrefix(s, "'") {
		return &node{kind: nRef, name: strings.Trim(s, "'")}
	}
	name, rng, _ := strings.Cut(s, " ")
	n := &node{kind: nType, name: name, lo: math.Inf(-1), hi: math.Inf(1)}
	if rng != "" {
		a, b, _ := strings.Cut(strings.Trim(rng, "[]"), ",")
		if a != "" {
			n.lo, _ = strconv.ParseFloat(a, 64)
		}
		if b != "" {
			n.hi, _ = strconv.ParseFloat(b, 64)
		}
	}
	if definitions[name] != "" {
		n.kind = nName
	}
	return n
}

var (
	grammarMu sync.Mutex
	grammars  = map[string]*node{}
)

func compile(s string) *node {
	grammarMu.Lock()
	defer grammarMu.Unlock()
	n := grammars[s]
	if n == nil {
		n = parseGrammar(s)
		grammars[s] = n
	}
	return n
}

// Backtracking on one value is bounded by a budget that grows with its size,
// so that the work for a whole sheet stays linear.
const (
	maxSteps      = 200000
	stepsPerToken = 400
)

// maxTokens bounds the length of one value.
const maxTokens = 20000

type matcher struct {
	in           []*syntax.Value
	out          Value
	steps, limit int
	depth        int
	// quirks allows unitless lengths and hashless colors.
	quirks bool
	// base is the index in out where the current function began.
	base int
	// mixes remembers nested color-mix() calls, which backtracking would
	// otherwise read over and over.
	mixes   map[*syntax.Value]*Item
	nesting int
}

func tokenCount(v []syntax.Value, depth int) int {
	n := len(v)
	for i := range v {
		if depth < syntax.MaxDepth && n <= maxTokens {
			n += tokenCount(v[i].Args, depth+1)
		}
	}
	return n
}

func significant(v []syntax.Value) []*syntax.Value {
	out := make([]*syntax.Value, 0, len(v))
	for i := range v {
		if v[i].Type != syntax.Whitespace {
			out = append(out, &v[i])
		}
	}
	return out
}

// matchGrammar matches all of v against g.
func matchGrammar(g *node, v []syntax.Value, quirks bool) (Value, bool) {
	m := &matcher{in: significant(v), quirks: quirks}
	size := tokenCount(v, 0)
	if len(m.in) > maxTokens || size > maxTokens {
		return nil, false
	}
	m.limit = min(maxSteps, 4000+stepsPerToken*size)
	ok := m.match(g, 0, func(i int) bool { return i == len(m.in) })
	return m.out, ok
}

// try appends it, continues at i and takes it back on failure.
func (m *matcher) try(it Item, i int, k func(int) bool) bool {
	n := len(m.out)
	m.out = append(m.out, it)
	if k(i) {
		return true
	}
	m.out = m.out[:n]
	return false
}

func (m *matcher) match(g *node, i int, k func(int) bool) bool {
	m.steps++
	m.depth++
	defer func() { m.depth-- }()
	if m.steps > m.limit || m.depth > 8*maxTokens {
		return false
	}
	var v *syntax.Value
	if i < len(m.in) {
		v = m.in[i]
	}
	switch g.kind {
	case nKeyword:
		if v != nil && v.Type == syntax.Ident && syntax.EqualFold(v.Text, g.name) {
			return m.try(Item{Kind: Keyword, Str: g.name}, i+1, k)
		}
	case nComma:
		if v != nil && v.Type == syntax.Comma {
			return m.try(Item{Kind: Comma}, i+1, k)
		}
		// A comma next to an omitted part is omitted too.
		if len(m.out) == m.base || m.out[len(m.out)-1].Kind == Comma || v == nil {
			return k(i)
		}
	case nSlash:
		if v != nil && v.IsDelim("/") {
			return m.try(Item{Kind: Slash}, i+1, k)
		}
	case nType:
		if v == nil {
			return false
		}
		if it, ok := m.leafType(g, v); ok {
			return m.try(it, i+1, k)
		}
	case nName:
		d := define(g.name)
		if d.normalize == nil {
			return m.match(d.node, i, k)
		}
		start := len(m.out)
		return m.match(d.node, i, func(j int) bool {
			saved := slices.Clone(m.out[start:])
			m.out = append(m.out[:start], d.normalize(saved)...)
			if k(j) {
				return true
			}
			m.out = append(m.out[:start], saved...)
			return false
		})
	case nRef:
		p := Lookup(g.name)
		start := len(m.out)
		return m.match(p.node(), i, func(j int) bool {
			saved := slices.Clone(m.out[start:])
			m.out = append(m.out[:start], Item{Kind: capture, Str: g.name, Args: saved})
			if k(j) {
				return true
			}
			m.out = append(m.out[:start], saved...)
			return false
		})
	case nFunc:
		if v == nil || v.Type != syntax.Function || !syntax.EqualFold(v.Text, g.name) {
			return false
		}
		in, out, base := m.in, m.out, m.base
		m.in, m.out, m.base = significant(v.Args), nil, 0
		ok := m.match(g.kids[0], 0, func(j int) bool { return j == len(m.in) })
		args := m.out
		m.in, m.out, m.base = in, out, base
		if ok {
			return m.try(Item{Kind: Function, Str: g.name, Args: args}, i+1, k)
		}
	case nSeq:
		var step func(n, i int) bool
		step = func(n, i int) bool {
			if n == len(g.kids) {
				return k(i)
			}
			return m.match(g.kids[n], i, func(j int) bool { return step(n+1, j) })
		}
		return step(0, i)
	case nOne:
		for _, c := range g.kids {
			if m.match(c, i, k) {
				return true
			}
		}
	case nAll, nSome:
		return m.unordered(g, i, k)
	case nRepeat:
		var step func(n, i int) bool
		step = func(n, i int) bool {
			if n < g.max {
				j := i
				comma := n > 0 && g.commas
				if comma {
					if j >= len(m.in) || m.in[j].Type != syntax.Comma {
						return n >= g.min && k(i)
					}
					j++
				}
				mark := len(m.out)
				if comma {
					m.out = append(m.out, Item{Kind: Comma})
				}
				if m.match(g.kids[0], j, func(next int) bool { return next > j && step(n+1, next) }) {
					return true
				}
				m.out = m.out[:mark]
			}
			return n >= g.min && k(i)
		}
		return step(0, i)
	}
	return false
}

// unordered matches && and ||. The output follows the order of the grammar,
// which is the order CSSOM serializes in.
func (m *matcher) unordered(g *node, i int, k func(int) bool) bool {
	start := len(m.out)
	spans := make([][2]int, len(g.kids))
	used := make([]bool, len(g.kids))
	count := 0
	finish := func(i int) bool {
		saved := slices.Clone(m.out[start:])
		m.out = m.out[:start]
		for n := range g.kids {
			if used[n] {
				m.out = append(m.out, saved[spans[n][0]:spans[n][1]]...)
			}
		}
		if k(i) {
			return true
		}
		m.out = append(m.out[:start], saved...)
		return false
	}
	var step func(i int) bool
	step = func(i int) bool {
		for n, c := range g.kids {
			if used[n] {
				continue
			}
			used[n] = true
			count++
			from := len(m.out)
			ok := m.match(c, i, func(j int) bool {
				if j == i {
					return false
				}
				spans[n] = [2]int{from - start, len(m.out) - start}
				return step(j)
			})
			used[n] = false
			count--
			if ok {
				return true
			}
		}
		if g.kind == nSome {
			return count > 0 && finish(i)
		}
		// Optional members of && may match nothing.
		var rest func(n, i int) bool
		rest = func(n, i int) bool {
			for n < len(g.kids) && used[n] {
				n++
			}
			if n == len(g.kids) {
				return finish(i)
			}
			used[n] = true
			from := len(m.out)
			ok := m.match(g.kids[n], i, func(j int) bool {
				if j != i {
					return false
				}
				spans[n] = [2]int{from - start, len(m.out) - start}
				return rest(n+1, j)
			})
			used[n] = false
			return ok
		}
		return rest(0, i)
	}
	return step(i)
}

var wideKeywords = map[string]bool{"inherit": true, "initial": true, "unset": true, "revert": true, "revert-layer": true}

// IsWide reports whether s is a CSS-wide keyword.
func IsWide(s string) bool { return wideKeywords[syntax.Lower(s)] }

// maxMixDepth bounds color-mix() inside color-mix().
const maxMixDepth = 16

func (m *matcher) colorMix(v *syntax.Value) (Item, bool) {
	if it, ok := m.mixes[v]; ok {
		if it == nil {
			return Item{}, false
		}
		return *it, true
	}
	if m.mixes == nil {
		m.mixes = map[*syntax.Value]*Item{}
	}
	var out *Item
	m.mixes[v] = nil
	if m.nesting < maxMixDepth {
		s := &matcher{in: significant(v.Args), steps: m.steps, limit: m.limit, mixes: m.mixes, nesting: m.nesting + 1}
		if s.match(define("color-mix-args").node, 0, func(i int) bool { return i == len(s.in) }) {
			out = &Item{Kind: Function, Str: "color-mix", Args: flat(s.out)}
		}
		m.steps = s.steps
	}
	m.mixes[v] = out
	if out == nil {
		return Item{}, false
	}
	return *out, true
}

func (m *matcher) leafType(g *node, v *syntax.Value) (Item, bool) {
	in := func(n float64) bool { return n >= g.lo && n <= g.hi }
	isMath := v.Type == syntax.Function && mathFunctions[syntax.Lower(v.Text)]
	math_ := func(percent baseType, types ...baseType) (Item, bool) {
		t, typ, ok := parseMath(v, percent)
		if !ok || !slices.Contains(types, typ) {
			return Item{}, false
		}
		return Item{Kind: MathValue, Math: t}, true
	}
	dimension := func(t baseType) (Item, bool) {
		if v.Type != syntax.Dimension {
			return Item{}, false
		}
		u := syntax.Lower(v.Text)
		if units[u] != t || !in(v.Num) {
			return Item{}, false
		}
		return Item{Kind: Dimension, Num: v.Num, Str: u}, true
	}
	switch g.name {
	case "length", "length-percentage":
		lp := g.name == "length-percentage"
		if isMath {
			if lp {
				return math_(tLength, tLength, tPercent, tLengthPercent)
			}
			return math_(0, tLength)
		}
		if v.Type == syntax.Number && (v.Num == 0 || m.quirks && in(v.Num)) {
			return Item{Kind: Dimension, Num: v.Num, Str: "px"}, true
		}
		if lp && v.Type == syntax.Percentage && in(v.Num) {
			return Item{Kind: Percentage, Num: v.Num}, true
		}
		return dimension(tLength)
	case "percentage":
		if isMath {
			return math_(0, tPercent)
		}
		if v.Type == syntax.Percentage && in(v.Num) {
			return Item{Kind: Percentage, Num: v.Num}, true
		}
	case "number", "integer":
		if isMath {
			return math_(0, tNumber)
		}
		if v.Type == syntax.Number && in(v.Num) && (g.name == "number" || v.Integer) {
			return Item{Kind: Number, Num: v.Num}, true
		}
	case "angle", "angle-zero", "angle-percentage":
		if isMath {
			if g.name == "angle-percentage" {
				return math_(0, tAngle, tPercent)
			}
			return math_(0, tAngle)
		}
		if g.name != "angle" && v.Type == syntax.Number && v.Num == 0 {
			return Item{Kind: Dimension, Str: "deg"}, true
		}
		if g.name == "angle-percentage" && v.Type == syntax.Percentage {
			return Item{Kind: Percentage, Num: v.Num}, true
		}
		return dimension(tAngle)
	case "time":
		if isMath {
			return math_(0, tTime)
		}
		return dimension(tTime)
	case "resolution":
		if isMath {
			return math_(0, tResolution)
		}
		return dimension(tResolution)
	case "flex":
		return dimension(tFlex)
	case "line-names":
		if v.Type == syntax.OpenSquare {
			var names Value
			for _, a := range significant(v.Args) {
				if a.Type != syntax.Ident || wideKeywords[syntax.Lower(a.Text)] || a.Is("auto") || a.Is("span") {
					return Item{}, false
				}
				names = append(names, Item{Kind: Ident, Str: a.Text})
			}
			return Item{Kind: Brackets, Args: names}, true
		}
	case "custom-ident", "ident", "line-ident":
		if v.Type == syntax.Ident {
			l := syntax.Lower(v.Text)
			if g.name == "line-ident" && (l == "auto" || l == "span") {
				return Item{}, false
			}
			if g.name == "ident" || !wideKeywords[l] && l != "default" {
				return Item{Kind: Ident, Str: v.Text}, true
			}
		}
	case "dashed-ident":
		if v.Type == syntax.Ident && strings.HasPrefix(v.Text, "--") {
			return Item{Kind: Ident, Str: v.Text}, true
		}
	case "string":
		if v.Type == syntax.String {
			return Item{Kind: String, Str: v.Text}, true
		}
	case "url":
		if v.Type == syntax.URL {
			return Item{Kind: URL, Str: v.Text}, true
		}
		if v.Type == syntax.Function && (syntax.EqualFold(v.Text, "url") || syntax.EqualFold(v.Text, "src")) {
			if a := significant(v.Args); len(a) == 1 && a[0].Type == syntax.String {
				return Item{Kind: URL, Str: a[0].Text}, true
			}
		}
	case "color":
		if v.Type == syntax.Function && syntax.EqualFold(v.Text, "light-dark") {
			a := syntax.Split(v.Args)
			if len(a) != 2 || len(a[0]) != 1 || len(a[1]) != 1 {
				return Item{}, false
			}
			x, ok1 := m.leafType(g, &a[0][0])
			y, ok2 := m.leafType(g, &a[1][0])
			return Item{Kind: Function, Str: "light-dark", Args: Value{x, {Kind: Comma}, y}}, ok1 && ok2
		}
		if isColorMix(v) {
			return m.colorMix(v)
		}
		if c, ok := parseColor(v); ok {
			return Item{Kind: ColorValue, Color: c}, true
		}
		if m.quirks && (v.Type == syntax.Dimension || v.Type == syntax.Number && v.Integer || v.Type == syntax.Ident) {
			s := v.Raw
			if v.Type != syntax.Ident && len(s) < 6 {
				s = strings.Repeat("0", 6-len(s)) + s
			}
			if len(s) == 3 || len(s) == 6 {
				if c, ok := hexColor(s); ok {
					return Item{Kind: ColorValue, Color: c}, true
				}
			}
		}
	default:
		panic("unknown type " + g.name)
	}
	return Item{}, false
}
