package selector

import (
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// memoAfter is the number of compound tests in one call after which results
// are remembered. Ordinary selectors stay well below it. Hostile ones become
// polynomial instead of exponential.
var memoAfter = 2048

// Matcher matches selectors against elements. It caches results that depend
// on the tree, so call Reset after any DOM or state change. It is not safe
// for concurrent use.
type Matcher struct {
	// Scope is what :scope matches. When nil, :scope matches the root.
	Scope Element
	// Host is the shadow host of the tree the selectors come from. It is nil
	// for document sheets.
	Host Element
	// Quirks makes class and id names match without case.
	Quirks bool
	// Lang is the document language, used when no lang attribute applies.
	Lang string
	// Check is called after every CheckEvery compounds. It may panic to stop
	// a long match. Call Reset then.
	Check func()

	tests uint
	steps int
	memo  map[memoKey]bool
	// memoScope and memoHost are the settings the memo is valid for.
	memoScope, memoHost Element

	has    map[hasKey]bool
	nth    map[nthKey]int
	filter filter
}

type memoKey struct {
	c  *Complex
	i  int
	el Element
	// chain is set for "some ancestor or earlier sibling of el matches".
	chain bool
}

// memoLimit bounds the memory used by the memo.
const memoLimit = 1 << 20

// CheckEvery is the number of compounds tested between calls of Check.
const CheckEvery = 1024

type hasKey struct {
	c     *Complex
	i     int
	el    Element
	scope Element
	mode  uint8 // 0 forward, 1 below, 2 later
}

type nthKey struct {
	s    *simple // the selector for "of S", else nil
	el   Element
	mode uint8 // bit 0 from the end, bit 1 of the same type
}

// Reset drops every cached result.
func (m *Matcher) Reset() {
	m.memo, m.has, m.nth = nil, nil, nil
	m.filter = filter{}
}

func (m *Matcher) begin() {
	m.steps = 0
	if len(m.memo) > 0 && (m.memoScope != m.Scope || m.memoHost != m.Host) {
		m.memo = nil
	}
	m.memoScope, m.memoHost = m.Scope, m.Host
}

// Matches reports whether el matches any selector in l. Selectors for
// pseudo-elements never match.
func (m *Matcher) Matches(l List, el Element) bool {
	m.begin()
	return m.list(l, el)
}

// MatchesComplex reports whether el, or its pseudo-element c.Pseudo(),
// matches c.
func (m *Matcher) MatchesComplex(c *Complex, el Element) bool {
	if c.never || c.isBad || len(c.comps) == 0 {
		return false
	}
	m.begin()
	return m.match(c, len(c.comps)-1, el)
}

// Closest returns the nearest inclusive ancestor of el that matches l.
func (m *Matcher) Closest(l List, el Element) Element {
	for ; el != nil; el = el.ParentElement() {
		if m.Matches(l, el) {
			return el
		}
	}
	return nil
}

// Query returns the first descendant of root in tree order that matches l.
func (m *Matcher) Query(root Container, l List) Element {
	var found Element
	m.walk(root, l, func(el Element) bool {
		found = el
		return false
	})
	return found
}

// QueryAll returns every descendant of root that matches l, in tree order.
func (m *Matcher) QueryAll(root Container, l List) []Element {
	var out []Element
	m.walk(root, l, func(el Element) bool {
		out = append(out, el)
		return true
	})
	return out
}

func (m *Matcher) walk(root Container, l List, f func(Element) bool) {
	each(root, func(el Element) bool { return !m.Matches(l, el) || f(el) })
}

// each visits the descendants of root in tree order until f returns false.
func each(root Container, f func(Element) bool) bool {
	el := root.FirstElement()
	depth := 0
	for el != nil {
		if !f(el) {
			return false
		}
		if c := el.FirstElement(); c != nil {
			el = c
			depth++
			continue
		}
		for {
			if n := el.NextElement(); n != nil {
				el = n
				break
			}
			if depth == 0 {
				return true
			}
			el = el.ParentElement()
			depth--
		}
	}
	return true
}

func (m *Matcher) list(l List, el Element) bool {
	for _, c := range l {
		if c.pseudo == "" && !c.isBad && len(c.comps) > 0 && m.match(c, len(c.comps)-1, el) {
			return true
		}
	}
	return false
}

// parent returns the next element up for the > and descendant combinators.
// The shadow host counts as the parent of the top of its shadow tree.
func (m *Matcher) parent(el Element) Element {
	if m.Host != nil && el == m.Host {
		return nil
	}
	if p := el.ParentElement(); p != nil {
		return p
	}
	if m.Host != nil && el.ShadowHost() == m.Host {
		return m.Host
	}
	return nil
}

// match tests compounds 0 to i of c, with compound i at el.
func (m *Matcher) match(c *Complex, i int, el Element) bool {
	m.steps++
	if m.steps <= memoAfter {
		return m.compoundAt(c, i, el) && m.left(c, i, el)
	}
	key := memoKey{c, i, el, false}
	if r, ok := m.memo[key]; ok {
		return r
	}
	return m.remember(key, m.compoundAt(c, i, el) && m.left(c, i, el))
}

func (m *Matcher) remember(key memoKey, r bool) bool {
	if m.memo == nil || len(m.memo) >= memoLimit {
		m.memo = map[memoKey]bool{}
	}
	m.memo[key] = r
	return r
}

// chain reports whether compounds 0 to i match at an element reached from el
// by one or more steps.
func (m *Matcher) chain(c *Complex, i int, el Element, step func(Element) Element) bool {
	// When the next step is of the same kind, the nearest match leaves the
	// most room, so a failure beyond it is final.
	greedy := i == 0 || c.comps[i].comb == c.comps[i+1].comb
	r := false
	e := el
	for {
		if m.steps > memoAfter {
			if known, ok := m.memo[memoKey{c, i, e, true}]; ok {
				r = known
				break
			}
		}
		n := step(e)
		if n == nil {
			break
		}
		if greedy {
			m.steps++
			if m.compoundAt(c, i, n) {
				r = m.left(c, i, n)
				break
			}
		} else if m.match(c, i, n) {
			r = true
			break
		}
		e = n
	}
	if m.steps > memoAfter {
		for s := el; s != nil; s = step(s) {
			m.remember(memoKey{c, i, s, true}, r)
			if s == e {
				break
			}
		}
	}
	return r
}

// left matches the rest of c after compound i matched at el.
func (m *Matcher) left(c *Complex, i int, el Element) bool {
	if i == 0 {
		return true
	}
	switch c.comps[i].comb {
	case child:
		p := m.parent(el)
		return p != nil && m.match(c, i-1, p)
	case descendant:
		return m.chain(c, i-1, el, m.parent)
	case nextSibling:
		s := el.PreviousElement()
		return s != nil && (m.Host == nil || el != m.Host) && m.match(c, i-1, s)
	case laterSibling:
		return (m.Host == nil || el != m.Host) && m.chain(c, i-1, el, Element.PreviousElement)
	case toSlot:
		// A slot can itself be assigned to a slot in a deeper tree.
		for s := el.AssignedSlot(); s != nil; s = s.AssignedSlot() {
			if s.ShadowHost() == m.Host && m.match(c, i-1, s) {
				return true
			}
		}
	case toHost:
		return m.part(c, i, el)
	}
	return false
}

// part matches ::part(): it follows the part and exportparts attributes from
// el to a host in the tree of the sheet.
func (m *Matcher) part(c *Complex, i int, el Element) bool {
	names := strings.Fields(attr(el, "part"))
	want := c.comps[i].simples[0].args
	for host := el.ShadowHost(); host != nil && len(names) > 0; host = host.ShadowHost() {
		if host.ShadowHost() == m.Host || host == m.Host {
			all := true
			for _, w := range want {
				found := false
				for _, n := range names {
					found = found || n == w
				}
				all = all && found
			}
			if all && m.match(c, i-1, host) {
				return true
			}
		}
		var next []string
		for item := range strings.SplitSeq(attr(host, "exportparts"), ",") {
			inner, outer, ok := strings.Cut(item, ":")
			inner, outer = strings.TrimSpace(inner), strings.TrimSpace(outer)
			if !ok {
				outer = inner
			}
			for _, n := range names {
				if n == inner {
					next = append(next, outer)
				}
			}
		}
		names = next
	}
	return false
}

func (m *Matcher) compoundAt(c *Complex, i int, el Element) bool {
	if m.tests++; m.tests%CheckEvery == 0 && m.Check != nil {
		m.Check()
	}
	cp := &c.comps[i]
	if cp.useNS && el.Namespace() != cp.ns {
		return false
	}
	featureless := m.Host != nil && el == m.Host && cp.comb != toSlot && cp.comb != toHost && !(i+1 < len(c.comps) && c.comps[i+1].comb == toHost)
	for j := range cp.simples {
		if !m.simple(&cp.simples[j], el, featureless) {
			return false
		}
	}
	return true
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// hasToken reports whether the space-separated list has the token.
func hasToken(list, token string, fold bool) bool {
	for i := 0; i < len(list); {
		for i < len(list) && isSpace(list[i]) {
			i++
		}
		start := i
		for i < len(list) && !isSpace(list[i]) {
			i++
		}
		if i-start == len(token) && i > start && (list[start:i] == token || fold && syntax.EqualFold(list[start:i], token)) {
			return true
		}
	}
	return false
}

func (m *Matcher) simple(s *simple, el Element, featureless bool) bool {
	if featureless {
		// The host has no features of its own inside its shadow tree.
		switch s.kind {
		case kindNesting, kindPseudoElement, kindAnchor:
		case kindPseudoClass:
			switch s.lower {
			case "host", "host-context", "is", "where", "has", "scope":
			case "not":
				if !s.list.usesHost() {
					return false
				}
			default:
				return false
			}
		default:
			return false
		}
	}
	switch s.kind {
	case kindType:
		if name := el.LocalName(); name != s.name && !(el.IsHTML() && name == s.lower) {
			return false
		}
		return s.namespace(el)
	case kindUniversal:
		return s.namespace(el)
	case kindID:
		id, ok := el.Attr("", "id")
		return ok && (id == s.name || m.Quirks && syntax.EqualFold(id, s.name))
	case kindClass:
		list, ok := el.Attr("", "class")
		return ok && hasToken(list, s.name, m.Quirks)
	case kindAttr:
		return s.attribute(el)
	case kindState:
		return el.States()&s.state != 0
	case kindNesting:
		if s.list == nil {
			return m.isScope(el)
		}
		return m.list(s.list, el)
	case kindSlotted:
		return m.list(s.list, el)
	case kindPart, kindPseudoElement, kindAnchor:
		return true
	}
	return m.pseudo(s, el)
}

func (l List) usesHost() bool {
	for _, c := range l {
		for i := range c.comps {
			for j := range c.comps[i].simples {
				s := &c.comps[i].simples[j]
				if s.lower == "host" || s.lower == "host-context" || s.kind != kindNesting && s.list.usesHost() {
					return true
				}
			}
		}
	}
	return false
}

func (s *simple) namespace(el Element) bool {
	return s.ns == nsAny || !s.useURI || el.Namespace() == s.uri
}

func (m *Matcher) isScope(el Element) bool {
	if m.Scope != nil {
		return el == m.Scope
	}
	return m.isRoot(el)
}

func (m *Matcher) isRoot(el Element) bool {
	if el.ParentElement() != nil || el.ShadowHost() != nil {
		return false
	}
	if r, ok := el.(Rooter); ok {
		return r.IsRoot()
	}
	return true
}

// HTML attributes whose values compare without case, from the HTML standard.
var foldedValues = map[string]bool{}

func init() {
	for name := range strings.FieldsSeq("accept accept-charset align alink axis bgcolor charset checked clear codetype color compact declare defer dir direction disabled enctype face frame hreflang http-equiv lang language link media method multiple nohref noresize noshade nowrap readonly rel rev rules scope scrolling selected shape target text type valign valuetype vlink") {
		foldedValues[name] = true
	}
}

func (s *simple) attribute(el Element) bool {
	if s.ns == nsAny {
		found := false
		el.EachAttr(func(_, name, value string) bool {
			found = (name == s.name || el.IsHTML() && name == s.lower) && s.value1(el, value)
			return !found
		})
		return found
	}
	name := s.name
	if el.IsHTML() {
		name = s.lower
	}
	v, ok := el.Attr(s.uri, name)
	return ok && s.value1(el, v)
}

func (s *simple) value1(el Element, v string) bool {
	want := s.value
	if s.op == 0 {
		return true
	}
	if s.flag == 'i' || s.flag == 0 && s.ns == nsUnset && el.IsHTML() && foldedValues[s.lower] {
		v, want = syntax.Lower(v), syntax.Lower(want)
	}
	switch s.op {
	case '=':
		return v == want
	case '~':
		return want != "" && !strings.ContainsAny(want, " \t\n\r\f") && hasToken(v, want, false)
	case '|':
		return v == want || len(v) > len(want) && v[len(want)] == '-' && v[:len(want)] == want
	case '^':
		return want != "" && strings.HasPrefix(v, want)
	case '$':
		return want != "" && strings.HasSuffix(v, want)
	}
	return want != "" && strings.Contains(v, want)
}

func (m *Matcher) pseudo(s *simple, el Element) bool {
	switch s.lower {
	case "is", "where":
		return m.list(s.list, el)
	case "not":
		return !m.list(s.list, el)
	case "has":
		for _, c := range s.list {
			if m.relative(c, el) {
				return true
			}
		}
		return false
	case "root":
		return m.isRoot(el)
	case "scope":
		return m.isScope(el)
	case "empty":
		return el.IsEmpty()
	case "read-only":
		return el.States()&StateReadWrite == 0
	case "host":
		return m.Host != nil && el == m.Host && (s.list == nil || m.onHost(s.list, el))
	case "host-context":
		if m.Host == nil || el != m.Host {
			return false
		}
		for ; el != nil; el = up(el) {
			if m.onHost(s.list, el) {
				return true
			}
		}
		return false
	case "first-child":
		return el.PreviousElement() == nil
	case "last-child":
		return el.NextElement() == nil
	case "only-child":
		return el.PreviousElement() == nil && el.NextElement() == nil
	case "first-of-type":
		return m.index(s, el, 2) == 1
	case "last-of-type":
		return m.index(s, el, 3) == 1
	case "only-of-type":
		return m.index(s, el, 2) == 1 && m.index(s, el, 3) == 1
	case "nth-child", "nth-last-child":
		if s.list != nil && !m.list(s.list, el) {
			return false
		}
		if s.lower == "nth-child" {
			return s.anb.Matches(m.index(s, el, 0))
		}
		return s.anb.Matches(m.index(s, el, 1))
	case "nth-of-type":
		return s.anb.Matches(m.index(s, el, 2))
	case "nth-last-of-type":
		return s.anb.Matches(m.index(s, el, 3))
	case "lang":
		lang := m.language(el)
		for _, r := range s.args {
			if langMatches(r, lang) {
				return true
			}
		}
		return false
	case "dir":
		return direction(el) == s.args[0]
	case "heading":
		name := el.LocalName()
		if el.Namespace() != HTMLNamespace || len(name) != 2 || name[0] != 'h' || name[1] < '1' || name[1] > '6' {
			return false
		}
		return s.args == nil || slices.Contains(s.args, name[1:])
	case "state":
		c, ok := el.(CustomStater)
		return ok && c.HasCustomState(s.args[0])
	}
	return false
}

// onHost matches a selector against the host as seen from outside its tree.
func (m *Matcher) onHost(l List, el Element) bool {
	host := m.Host
	m.Host = nil
	r := m.list(l, el)
	m.Host = host
	return r
}

// up returns the parent of el, crossing shadow boundaries.
func up(el Element) Element {
	if p := el.ParentElement(); p != nil {
		return p
	}
	return el.ShadowHost()
}

// index returns the 1-based position of el among its siblings. Runs of
// siblings share one walk through the cache.
func (m *Matcher) index(s *simple, el Element, mode uint8) int {
	if s.list == nil {
		s = nil
	}
	step := Element.PreviousElement
	if mode&1 != 0 {
		step = Element.NextElement
	}
	counts := func(e Element) bool {
		if s != nil {
			return m.list(s.list, e)
		}
		return mode&2 == 0 || e.LocalName() == el.LocalName() && e.Namespace() == el.Namespace()
	}
	n, walked := 1, 0
	for e := step(el); e != nil; e = step(e) {
		if !counts(e) {
			walked++
			continue
		}
		if known, ok := m.nth[nthKey{s, e, mode}]; ok {
			n += known
			break
		}
		n++
		walked++
	}
	if walked < 8 {
		return n
	}
	if m.nth == nil {
		m.nth = map[nthKey]int{}
	}
	// Every element passed on the way has a known position now too.
	at := n
	m.nth[nthKey{s, el, mode}] = at
	for e := step(el); e != nil && at > 1; e = step(e) {
		if !counts(e) {
			continue
		}
		at--
		key := nthKey{s, e, mode}
		if _, ok := m.nth[key]; ok {
			break
		}
		m.nth[key] = at
	}
	return n
}

// relative evaluates one argument of :has() for el. It works forward from el,
// so what it learns about an element holds for every anchor. Each compound is
// tested about once per element until Reset.
func (m *Matcher) relative(c *Complex, el Element) bool {
	return !c.isBad && len(c.comps) > 1 && m.rest(c, 0, el)
}

// rest reports whether compounds i+1 and up can be matched starting from el.
func (m *Matcher) rest(c *Complex, i int, el Element) bool {
	i++
	if i == len(c.comps) {
		return true
	}
	switch c.comps[i].comb {
	case child:
		for e := el.FirstElement(); e != nil; e = e.NextElement() {
			if m.forward(c, i, e) {
				return true
			}
		}
	case descendant:
		return m.below(c, i, el)
	case nextSibling:
		e := el.NextElement()
		return e != nil && m.forward(c, i, e)
	case laterSibling:
		return m.later(c, i, el)
	}
	return false
}

func (m *Matcher) known(key hasKey, r bool) bool {
	if m.has == nil || len(m.has) >= memoLimit {
		m.has = map[hasKey]bool{}
	}
	m.has[key] = r
	return r
}

// forward reports whether compound i matches el and the rest follows.
func (m *Matcher) forward(c *Complex, i int, el Element) bool {
	if i == len(c.comps)-1 {
		return m.compoundAt(c, i, el)
	}
	key := hasKey{c, i, el, m.Scope, 0}
	if r, ok := m.has[key]; ok {
		return r
	}
	return m.known(key, m.compoundAt(c, i, el) && m.rest(c, i, el))
}

// below reports whether forward holds for a descendant of el.
func (m *Matcher) below(c *Complex, i int, el Element) bool {
	first := el.FirstElement()
	if first == nil {
		return false
	}
	key := hasKey{c, i, el, m.Scope, 1}
	if r, ok := m.has[key]; ok {
		return r
	}
	r := false
	for e := first; e != nil && !r; e = e.NextElement() {
		r = m.forward(c, i, e) || m.below(c, i, e)
	}
	return m.known(key, r)
}

// later reports whether forward holds for a following sibling of el.
func (m *Matcher) later(c *Complex, i int, el Element) bool {
	r := false
	e := el
	for ; e != nil; e = e.NextElement() {
		if known, ok := m.has[hasKey{c, i, e, m.Scope, 2}]; ok {
			r = known
			break
		}
		if n := e.NextElement(); n != nil && m.forward(c, i, n) {
			m.known(hasKey{c, i, e, m.Scope, 2}, true)
			r = true
			break
		}
	}
	for s := el; s != nil && s != e; s = s.NextElement() {
		m.known(hasKey{c, i, s, m.Scope, 2}, r)
	}
	return r
}

// language returns the content language of el.
func (m *Matcher) language(el Element) string {
	for ; el != nil; el = up(el) {
		if v, ok := el.Attr(XMLNamespace, "lang"); ok {
			return v
		}
		if v, ok := el.Attr("", "lang"); ok && el.Namespace() == HTMLNamespace {
			return v
		}
	}
	return m.Lang
}

// langMatches is extended filtering from RFC 4647, with the CSS rule that an
// empty range only matches an unknown language.
func langMatches(rng, lang string) bool {
	if rng == "" || lang == "" {
		return rng == lang
	}
	r := strings.Split(syntax.Lower(rng), "-")
	l := strings.Split(syntax.Lower(lang), "-")
	if r[0] != "*" && r[0] != l[0] {
		return false
	}
	j := 1
	for _, want := range r[1:] {
		if want == "*" {
			continue
		}
		for ; ; j++ {
			if j >= len(l) || len(l[j]) == 1 && l[j] != want {
				return false
			}
			if l[j] == want {
				j++
				break
			}
		}
	}
	return true
}

func direction(el Element) string {
	for ; el != nil; el = up(el) {
		if d, ok := el.(Directioner); ok {
			return d.Direction()
		}
		if el.Namespace() != HTMLNamespace {
			continue
		}
		switch d := syntax.Lower(attr(el, "dir")); d {
		case "ltr", "rtl":
			return d
		case "auto":
			return "ltr"
		}
		if el.LocalName() == "bdi" {
			return "ltr"
		}
	}
	return "ltr"
}

// filter is a counting Bloom filter over the ids, classes and names of the
// ancestors of the element being matched.
type filter struct {
	counts [4096]uint8
	stack  []filterFrame
}

type filterFrame struct {
	el     Element
	hashes []uint32
}

func hash(kind byte, s string) uint32 {
	h := (uint32(2166136261) ^ uint32(kind)) * 16777619
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return h
}

func (f *filter) push(el Element) {
	fr := filterFrame{el: el, hashes: []uint32{hash('t', syntax.Lower(el.LocalName()))}}
	if id, ok := el.Attr("", "id"); ok && id != "" {
		fr.hashes = append(fr.hashes, hash('#', syntax.Lower(id)))
	}
	if list, ok := el.Attr("", "class"); ok {
		for c := range strings.FieldsSeq(list) {
			fr.hashes = append(fr.hashes, hash('.', syntax.Lower(c)))
		}
	}
	for _, h := range fr.hashes {
		for _, slot := range [2]uint32{h & 4095, h >> 16 & 4095} {
			if f.counts[slot] < 255 {
				f.counts[slot]++
			}
		}
	}
	f.stack = append(f.stack, fr)
}

func (f *filter) pop() {
	fr := f.stack[len(f.stack)-1]
	f.stack = f.stack[:len(f.stack)-1]
	for _, h := range fr.hashes {
		for _, slot := range [2]uint32{h & 4095, h >> 16 & 4095} {
			// A saturated counter has lost track, so it stays set.
			if f.counts[slot] < 255 {
				f.counts[slot]--
			}
		}
	}
}

// Enter prepares the ancestor filter for matching el. Visiting elements in
// tree order keeps this cheap.
func (m *Matcher) Enter(el Element) {
	f := &m.filter
	parent := el.ParentElement()
	var missing []Element
	for p := parent; p != nil; p = p.ParentElement() {
		for i := len(f.stack) - 1; i >= 0; i-- {
			if f.stack[i].el == p {
				for len(f.stack) > i+1 {
					f.pop()
				}
				goto fill
			}
			if len(f.stack)-i > 8 {
				break
			}
		}
		missing = append(missing, p)
	}
	for len(f.stack) > 0 {
		f.pop()
	}
fill:
	for i := len(missing) - 1; i >= 0; i-- {
		f.push(missing[i])
	}
}

// MayMatch is a quick test that rejects selectors whose ancestor parts cannot
// match. It is only valid for the element last passed to Enter.
func (m *Matcher) MayMatch(c *Complex) bool {
	for _, h := range c.hashes {
		if m.filter.counts[h&4095] == 0 || m.filter.counts[h>>16&4095] == 0 {
			return false
		}
	}
	return true
}
