package layout

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/dom"
)

type boxKind uint8

const (
	kBlock boxKind = iota // a block container
	kInline
	kText
	kBreak
	kReplaced
	kFlex
	kGrid
	kTable
	kRowGroup
	kRow
	kCell
	kCaption
	kColGroup
	kCol
)

// box is one box of the box tree (CSS Display 3 §2).
type box struct {
	kind   boxKind
	el     *dom.Node // the element, or the one that holds the text; nil if anonymous
	node   *dom.Node // the text node of a text box
	pseudo string
	s      *sty
	kids   []*box
	parent *box
	text   string
	// next is another box of the same node, and last the last of them, which the
	// first one knows.
	next, last *box
	// gen is the run of the generator that made the box. One that was kept by a
	// later run has the number after it.
	gen uint32
	// ifc is set on a block container that holds inline content.
	ifc bool
	// split marks the parts of an inline box cut by a block: they lack the
	// start or the end edge.
	noStart, noEnd bool
	// marker is set on a list item with an outside marker, which holds a line.
	marker bool
	// verticalSeen avoids converting repeated fragments of one box twice.
	verticalSeen bool

	place
	*geometry
}

// principal reports whether the box is one that an element itself made.
func (b *box) principal() bool {
	return b.el != nil && b.node == nil && b.pseudo == "" && b.kind != kText
}

// inlineLevel reports whether the box takes part in an inline formatting
// context.
func (b *box) inlineLevel() bool {
	switch b.kind {
	case kText, kBreak, kInline:
		return true
	}
	return b.s.inline
}

// atomic reports whether the box is one unit in a line.
func (b *box) atomic() bool {
	switch b.kind {
	case kText, kBreak, kInline:
		return false
	}
	return b.s.inline && !b.s.outOfFlow() && b.s.float == noFloat
}

func (b *box) inFlow() bool { return b.kind == kText || !b.s.outOfFlow() && b.s.float == noFloat }

func (b *box) blockLevel() bool { return !b.inlineLevel() && b.inFlow() }

// blank reports whether the box is white space that collapses away.
func (b *box) blank() bool {
	return b.kind == kText && !b.s.preserveSpace && !b.s.preserveBreaks && strings.Trim(b.text, " \t\n\r\f") == ""
}

// tree is the box tree of one state of a document.
type tree struct {
	root *box
	// boxes has the first box of each element and text node.
	boxes map[*dom.Node]*box
	// contents holds the elements with display: contents.
	contents map[*dom.Node]bool
	laid     bool
	gen      uint32
	// text is the geometry of all text boxes, which have none.
	text *geometry
	// numbered is set when text depends on the number of a list item, and
	// attrs has the attributes that text comes from.
	numbered bool
	attrs    map[string]bool
	// sequential is set when quotes depend on those before them.
	sequential bool
}

type generator struct {
	v    *View
	t    *tree
	work *work
	// assigned holds the nodes of each slot.
	assigned map[*dom.Node][]*dom.Node
	hosts    map[*dom.Node]bool // whose slots are in assigned
	ordinals map[*dom.Node]int
	quotes   int
	// anon holds the styles of anonymous boxes, which are many and alike.
	anon map[sty]*sty
	gen  uint32

	// partial is set when boxes that are not stale can be kept.
	partial bool
	stale   map[*dom.Node]bool
	// restart is set when that is not possible.
	restart bool
}

func (g *generator) anonymous(p *sty, display uint8, inline bool) *sty {
	a := anonymous(p, display, inline)
	if have := g.anon[*a]; have != nil {
		return have
	}
	g.anon[*a] = a
	return a
}

// build makes the box tree.
func (v *View) build(w *work) *tree {
	t := &tree{boxes: map[*dom.Node]*box{}, contents: map[*dom.Node]bool{}, attrs: map[string]bool{}, text: &geometry{}}
	g := v.generator(w, t)
	if el := v.root(); el != nil {
		// The root element makes one block box, whatever its display is.
		c := v.engine.Style(el)
		s := *v.styleOf(c)
		if s.display != dNone {
			s.inline = false
			if s.display == dContents {
				s.display = dFlow
			}
			root := &box{el: el, s: &s, kind: kBlock}
			switch s.display {
			case dGrid:
				root.kind = kGrid
			case dFlex:
				root.kind = kFlex
			case dTable:
				root.kind = kTable
			}
			g.add(root)
			g.finish(root, g.content(root, el, &s, 1))
			t.root = root
			t.sequential = t.sequential || g.quotes != 0
		}
	}
	if t.root != nil {
		g.adopt(t.root)
	}
	return t
}

func (v *View) generator(w *work, t *tree) *generator {
	t.gen += 2
	return &generator{v: v, t: t, work: w, gen: t.gen, assigned: map[*dom.Node][]*dom.Node{}, ordinals: map[*dom.Node]int{}, anon: map[sty]*sty{}}
}

func (g *generator) add(b *box) {
	g.work.step(1)
	b.gen = g.gen
	if b.kind == kText || b.kind == kBreak {
		b.geometry = g.t.text
	} else {
		b.geometry = &geometry{}
	}
	switch {
	case b.node != nil:
		g.index(b.node, b)
	case b.principal():
		g.index(b.el, b)
	}
}

func (g *generator) index(n *dom.Node, b *box) {
	first := g.t.boxes[n]
	if first == nil || first.gen < g.gen {
		if first != nil && first.s.float != b.s.float {
			// A float starts a formatting context. Descendant margin sets
			// computed under the old context cannot be reused.
			stack := []*box{first}
			for len(stack) > 0 {
				k := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				k.hasTop = false
				stack = append(stack, k.kids...)
			}
		}
		g.t.boxes[n], b.last = b, b
		return
	}
	first.last.next, first.last = b, b
}

// kept returns the box of an element that nothing changed, or nil.
func (g *generator) kept(el *dom.Node) *box {
	if !g.partial || g.stale[el] {
		return nil
	}
	b := g.t.boxes[el]
	if b == nil || b.next != nil || b.kind == kInline || b.kind == kText || b.kind == kBreak || b.s.inlineBox() {
		return nil
	}
	b.gen = g.gen + 1
	return b
}

// content returns the boxes of an element's pseudo-elements and children.
func (g *generator) content(b *box, el *dom.Node, s *sty, depth int) []*box {
	if s.contentHidden && b != nil {
		return nil
	}
	var out []*box
	if s.listItem {
		if s.kw("list-style-position") == "inside" {
			if m := g.markerText(el, s); m != "" {
				t := &box{kind: kText, el: el, pseudo: "::marker", s: anonymous(s, dFlow, true), text: m}
				t.s.preserveSpace = true
				g.add(t)
				out = append(out, t)
			}
		} else if b != nil && s.kw("list-style-type") != "none" {
			b.marker = true
		}
	}
	out = g.pseudo(el, "::before", depth, out)
	out = g.children(el, s, depth, out)
	return g.pseudo(el, "::after", depth, out)
}

func (g *generator) children(el *dom.Node, s *sty, depth int, out []*box) []*box {
	first := el.FirstChild
	if el.Shadow != nil {
		g.assign(el)
		first = el.Shadow.FirstChild
	}
	html := el.NamespaceURI == dom.HTML
	if html && el.Data == "slot" {
		if g.partial {
			if root := el.Root(); root.Type == dom.ShadowRootNode {
				g.assign(root.Host)
			}
		}
		if nodes := g.assigned[el]; len(nodes) > 0 {
			for c := el.FirstChild; c != nil; c = c.NextSibling {
				delete(g.t.contents, c) // it may have been shown before
			}
			for _, c := range nodes {
				out = g.node(el, c, s, depth, out)
			}
			return out
		}
	}
	closed := html && el.Data == "details" && !el.HasAttribute("open") && el.Shadow == nil
	for c := first; c != nil; c = c.NextSibling {
		// Text in a closed details is in its hidden content.
		if closed && c.Type != dom.ElementNode {
			continue
		}
		out = g.node(el, c, s, depth, out)
	}
	return out
}

func (g *generator) node(parent, c *dom.Node, s *sty, depth int, out []*box) []*box {
	switch c.Type {
	case dom.ElementNode:
		return g.element(c, depth+1, out)
	case dom.TextNode, dom.CDATASectionNode:
		if c.Data == "" {
			return out
		}
		// Text nodes in a row share a style.
		var ts *sty
		if n := len(out); n > 0 && out[n-1].kind == kText && out[n-1].el == parent {
			ts = out[n-1].s
		} else {
			ts = g.anonymous(s, dFlow, true)
		}
		t := &box{kind: kText, el: parent, node: c, s: ts, text: c.Data}
		g.add(t)
		out = append(out, t)
	}
	return out
}

// assign finds the nodes of each slot of a shadow host (HTML §4.12.4).
func (g *generator) assign(host *dom.Node) {
	if g.hosts[host] {
		return
	}
	if g.hosts == nil {
		g.hosts = map[*dom.Node]bool{}
	}
	g.hosts[host] = true
	slots := map[string]*dom.Node{}
	root := host.Shadow
	for c := root.FirstChild; c != nil; c = c.Next(root) {
		if c.Type == dom.ElementNode && c.NamespaceURI == dom.HTML && c.Data == "slot" {
			name, _ := c.GetAttribute("name")
			if slots[name] == nil {
				slots[name] = c
			}
		}
	}
	for c := host.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != dom.ElementNode && c.Type != dom.TextNode && c.Type != dom.CDATASectionNode {
			continue
		}
		name := ""
		if c.Type == dom.ElementNode {
			name, _ = c.GetAttribute("slot")
		}
		if s := slots[name]; s != nil {
			g.assigned[s] = append(g.assigned[s], c)
		} else {
			delete(g.t.contents, c)
		}
	}
}

// replaced reports whether the element is laid out from a size of its own.
func replaced(el *dom.Node) bool {
	if el.NamespaceURI == dom.SVG {
		return el.Data == "svg"
	}
	if el.NamespaceURI != dom.HTML {
		return false
	}
	switch el.Data {
	case "img", "video", "canvas", "iframe", "embed", "textarea", "select", "progress", "meter", "input", "audio":
		return true
	case "object":
		return el.HasAttribute("data")
	}
	return false
}

func suppressesContents(el *dom.Node) bool {
	return replaced(el) || el.NamespaceURI == dom.HTML && (el.Data == "br" || el.Data == "wbr")
}

// element appends the boxes of an element.
func (g *generator) element(el *dom.Node, depth int, out []*box) []*box {
	if depth > MaxDepth {
		return out
	}
	if b := g.kept(el); b != nil {
		return append(out, b)
	}
	g.work.step(4)
	delete(g.t.contents, el)
	s := g.v.styleOf(g.v.engine.Style(el))
	html := el.NamespaceURI == dom.HTML
	switch s.display {
	case dNone:
		return out
	case dContents:
		g.t.contents[el] = true
		if suppressesContents(el) {
			return out
		}
		return append(out, g.content(nil, el, s, depth)...)
	}
	if html && (el.Data == "br" || el.Data == "wbr") && !s.outOfFlow() && s.float == noFloat {
		b := &box{kind: kBreak, el: el, s: s}
		if el.Data == "wbr" {
			b.kind, b.node, b.text = kText, nil, "\u200b"
			b.s = g.anonymous(s, dFlow, true)
		}
		g.add(b)
		if b.kind == kText {
			g.index(el, b)
		}
		return append(out, b)
	}
	b := &box{el: el, s: s, kind: kBlock}
	if replaced(el) {
		b.kind = kReplaced
		g.add(b)
		return append(out, b)
	}
	switch s.display {
	case dGrid:
		b.kind = kGrid
	case dFlex:
		b.kind = kFlex
	case dTable:
		b.kind = kTable
	case dRowGroup, dHeaderGroup, dFooterGroup:
		b.kind = kRowGroup
	case dRow:
		b.kind = kRow
	case dCell:
		b.kind = kCell
	case dCaption:
		b.kind = kCaption
	case dColGroup:
		b.kind = kColGroup
	case dCol:
		b.kind = kCol
	case dFlow:
		if s.inlineBox() {
			b.kind = kInline
		}
	}
	g.add(b)
	raw := g.content(b, el, s, depth)
	if b.kind == kInline {
		return g.split(b, raw, out)
	}
	g.finish(b, raw)
	return append(out, b)
}

// split cuts an inline box around the blocks in it (CSS 2 §9.2.1.1).
func (g *generator) split(b *box, raw []*box, out []*box) []*box {
	raw = g.wrapTables(b, raw)
	if !slices.ContainsFunc(raw, (*box).blockLevel) {
		b.kids = raw
		return append(out, b)
	}
	part := b
	start := 0
	for i, k := range raw {
		if !k.blockLevel() {
			continue
		}
		part.kids = raw[start:i:i]
		part.noEnd = true
		out = append(out, part, k)
		start = i + 1
		part = &box{kind: kInline, el: b.el, pseudo: b.pseudo, s: b.s, noStart: true}
		g.add(part)
	}
	part.kids = raw[start:]
	return append(out, part)
}

// finish gives a box its children, with the anonymous boxes it needs.
func (g *generator) finish(b *box, raw []*box) {
	switch b.kind {
	case kTable:
		g.table(b, raw)
	case kRowGroup, kRow, kColGroup, kCol:
		// The table they end up in arranges them.
		b.kids = raw
	case kFlex, kGrid:
		g.flexItems(b, g.wrapTables(b, raw))
	default:
		g.blockContent(b, g.wrapTables(b, raw))
	}
}

func (g *generator) anonymousBlock(parent *box, kids []*box) *box {
	a := &box{kind: kBlock, s: g.anonymous(parent.s, dFlow, false), kids: kids, ifc: true}
	g.add(a)
	return a
}

// blockContent makes the children of a block container all blocks or all
// inline (CSS 2 §9.2.1.1).
func (g *generator) blockContent(b *box, raw []*box) {
	if !slices.ContainsFunc(raw, (*box).blockLevel) {
		b.kids, b.ifc = raw, true
		return
	}
	var out []*box
	start := 0
	flush := func(end int) {
		run := raw[start:end]
		if slices.ContainsFunc(run, func(k *box) bool { return k.inFlow() && !k.blank() }) {
			out = append(out, g.anonymousBlock(b, run[:len(run):len(run)]))
			return
		}
		for _, k := range run {
			if !k.inFlow() {
				out = append(out, k)
			}
		}
	}
	for i, k := range raw {
		if k.blockLevel() {
			flush(i)
			out = append(out, k)
			start = i + 1
		}
	}
	flush(len(raw))
	b.kids = out
}

// flexItems wraps text in anonymous items (CSS Flexbox §4, CSS Grid §6).
func (g *generator) flexItems(b *box, raw []*box) {
	var out, run []*box
	flush := func() {
		if slices.ContainsFunc(run, func(k *box) bool { return !k.blank() }) {
			out = append(out, g.anonymousBlock(b, run))
		}
		run = nil
	}
	for _, k := range raw {
		switch k.kind {
		case kText, kBreak:
			run = append(run, k)
		case kInline:
			// An inline box from display: contents or a split is an item.
			flush()
			g.blockContent(k, k.kids)
			k.kind = kBlock
			out = append(out, k)
		default:
			flush()
			out = append(out, k)
		}
	}
	flush()
	b.kids = out
}

func tablePart(b *box) bool {
	switch b.kind {
	case kRowGroup, kRow, kCell, kCaption, kColGroup, kCol:
		return !b.s.outOfFlow() && b.s.float == noFloat
	}
	return false
}

// wrapTables puts stray table parts in anonymous tables (CSS 2 §17.2.1).
func (g *generator) wrapTables(parent *box, raw []*box) []*box {
	if !slices.ContainsFunc(raw, tablePart) {
		return raw
	}
	var out []*box
	for i := 0; i < len(raw); {
		if !tablePart(raw[i]) {
			out = append(out, raw[i])
			i++
			continue
		}
		j, end := i, i
		for ; j < len(raw) && (tablePart(raw[j]) || raw[j].blank()); j++ {
			if tablePart(raw[j]) {
				end = j + 1
			}
		}
		t := &box{kind: kTable, s: g.anonymous(parent.s, dTable, parent.kind == kInline)}
		g.add(t)
		g.table(t, raw[i:end])
		out = append(out, t)
		i = end
	}
	return out
}

// group collects the boxes of list that want reports false for into anonymous
// parents of one kind.
func (g *generator) group(parent *box, list []*box, want func(*box) bool, kind boxKind, display uint8) []*box {
	var out []*box
	var anon *box
	for _, k := range list {
		switch {
		case want(k):
			anon = nil
			out = append(out, k)
		// White space between table parts goes, whatever white-space says.
		case k.kind == kText && strings.Trim(k.text, " \t\n\r\f") == "":
		case k.kind != kText && k.s.outOfFlow():
			if anon != nil {
				anon.kids = append(anon.kids, k)
			} else {
				out = append(out, k)
			}
		default:
			if anon == nil {
				anon = &box{kind: kind, s: g.anonymous(parent.s, display, false)}
				g.add(anon)
				out = append(out, anon)
			}
			anon.kids = append(anon.kids, k)
		}
	}
	return out
}

// table arranges the children of a table: captions, columns, then row groups
// of rows of cells (CSS 2 §17.2.1).
func (g *generator) table(t *box, raw []*box) {
	var rest []*box
	for _, k := range raw {
		if !((k.kind == kCaption || k.kind == kColGroup || k.kind == kCol) && k.inFlow()) {
			rest = append(rest, k)
		}
	}
	isGroup := func(k *box) bool { return k.kind == kRowGroup && k.inFlow() }
	groups := g.group(t, rest, isGroup, kRowGroup, dRowGroup)
	// The boxes stay in document order, which innerText follows.
	for _, grp := range groups {
		if grp.kind != kRowGroup {
			continue
		}
		rows := g.group(grp, grp.kids, func(k *box) bool { return k.kind == kRow && k.inFlow() }, kRow, dRow)
		for _, r := range rows {
			if r.kind != kRow {
				continue
			}
			cells := g.group(r, r.kids, func(k *box) bool { return k.kind == kCell && k.inFlow() }, kCell, dCell)
			for _, c := range cells {
				// Anonymous cells got their children just now.
				if c.kind == kCell && c.el == nil {
					g.blockContent(c, g.wrapTables(c, c.kids))
				}
			}
			r.kids = cells
		}
		grp.kids = rows
	}
	t.kids = nil
	for _, k := range raw {
		switch {
		case k.kind == kCaption && k.inFlow(), (k.kind == kColGroup || k.kind == kCol) && k.inFlow():
			t.kids = append(t.kids, k)
		}
	}
	t.kids = mergeOrder(raw, t.kids, groups)
}

// mergeOrder interleaves captions and columns with the row groups as they
// came.
func mergeOrder(raw, others, groups []*box) []*box {
	at := make(map[*box]int, len(raw))
	for i, k := range raw {
		at[k] = i
	}
	position := func(b *box) int {
		for b != nil {
			if i, ok := at[b]; ok {
				return i
			}
			if len(b.kids) == 0 {
				break
			}
			b = b.kids[0]
		}
		return len(raw)
	}
	out := make([]*box, 0, len(others)+len(groups))
	i := 0
	for _, grp := range groups {
		p := position(grp)
		for i < len(others) && at[others[i]] < p {
			out = append(out, others[i])
			i++
		}
		out = append(out, grp)
	}
	return append(out, others[i:]...)
}

// pseudo appends the box of ::before or ::after.
func (g *generator) pseudo(el *dom.Node, name string, depth int, out []*box) []*box {
	styles := g.v.engine.Styles(el)
	c := styles.Before
	if name == "::after" {
		c = styles.After
	}
	if c == nil {
		return out
	}
	content := c.Value(propertyIDs["content"])
	if k := content.Keyword(); k == "normal" || k == "none" {
		return out
	}
	s := g.v.styleOf(c)
	if s.display == dNone {
		return out
	}
	text := g.contentText(el, content)
	b := &box{el: el, pseudo: name, s: s, kind: kInline}
	var kids []*box
	if text != "" {
		t := &box{kind: kText, el: el, pseudo: name, s: g.anonymous(s, dFlow, true), text: text}
		g.add(t)
		kids = []*box{t}
	}
	switch {
	case s.display == dContents:
		return append(out, kids...)
	case s.display == dGrid:
		b.kind = kGrid
	case s.display == dFlex:
		b.kind = kFlex
	case s.display == dTable:
		b.kind = kTable
	case s.display == dCell:
		b.kind = kCell
	case s.display == dRow:
		b.kind = kRow
	case s.display == dFlow && s.inline && !s.outOfFlow() && s.float == noFloat:
		b.kids = kids
		g.add(b)
		return append(out, b)
	default:
		b.kind = kBlock
	}
	g.add(b)
	g.finish(b, kids)
	return append(out, b)
}

// maxGenerated bounds the text of one content property.
const maxGenerated = 1 << 16

// contentText evaluates a content property (CSS Content 3 §2). Counters other
// than the list item number are not tracked.
func (g *generator) contentText(el *dom.Node, v property.Value) string {
	var b strings.Builder
	for _, it := range v {
		if b.Len() > maxGenerated {
			break
		}
		switch it.Kind {
		case property.Slash:
			// Alternative text follows.
			return b.String()
		case property.String:
			b.WriteString(it.Str)
		case property.Function:
			arg := ""
			if len(it.Args) > 0 {
				arg = it.Args[0].Str
			}
			switch it.Str {
			case "attr":
				a, _ := el.GetAttribute(arg)
				g.t.attrs[strings.ToLower(arg)] = true
				b.WriteString(a[:min(len(a), maxGenerated)])
			case "counter", "counters":
				b.WriteString(strconv.Itoa(g.ordinal(el)))
			}
		case property.Keyword:
			if strings.HasSuffix(it.Str, "-quote") {
				g.restart = g.partial
				if (it.Str == "open-quote" || it.Str == "no-open-quote") != (g.quotes == 0) {
					g.t.sequential = true
				}
			}
			switch it.Str {
			case "open-quote":
				b.WriteString([]string{"\u201c", "\u2018"}[min(g.quotes, 1)])
				g.quotes++
			case "close-quote":
				g.quotes = max(g.quotes-1, 0)
				b.WriteString([]string{"\u201d", "\u2019"}[min(g.quotes, 1)])
			}
		}
	}
	return b.String()
}

// ordinal numbers an element among its li siblings (HTML §4.4.5).
func (g *generator) ordinal(el *dom.Node) int {
	g.t.numbered = true
	if n, ok := g.ordinals[el]; ok {
		return n
	}
	p := el.Parent
	if p == nil {
		return 1
	}
	number := func(n *dom.Node, name string, def int) int {
		if a, ok := n.GetAttribute(name); ok {
			if x, err := strconv.Atoi(strings.TrimSpace(a)); err == nil {
				return int(clamp(float64(x)))
			}
		}
		return def
	}
	step, next := 1, number(p, "start", 1)
	if p.HasAttribute("reversed") {
		step = -1
		if !p.HasAttribute("start") {
			next = 0
			for c := p.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == dom.ElementNode && c.Data == "li" {
					next++
				}
			}
		}
	}
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != dom.ElementNode {
			continue
		}
		if c.Data != "li" {
			g.ordinals[c] = next
			continue
		}
		next = number(c, "value", next)
		g.ordinals[c] = next
		next += step
	}
	return g.ordinals[el]
}

func (g *generator) markerText(el *dom.Node, s *sty) string {
	v := s.value("list-style-type")
	if len(v) != 1 {
		return ""
	}
	if v[0].Kind == property.String {
		return v[0].Str
	}
	kind := v[0].Str
	switch kind {
	case "none":
		return ""
	case "disc":
		return "\u2022 "
	case "circle":
		return "\u25e6 "
	case "square":
		return "\u25aa "
	case "disclosure-open":
		return "\u25be "
	case "disclosure-closed":
		return "\u25b8 "
	}
	n := g.ordinal(el)
	text := strconv.Itoa(n)
	switch kind {
	case "lower-alpha", "lower-latin":
		text = alphabetic(n, 'a')
	case "upper-alpha", "upper-latin":
		text = alphabetic(n, 'A')
	case "lower-roman":
		text = strings.ToLower(roman(n))
	case "upper-roman":
		text = roman(n)
	case "decimal-leading-zero":
		if n >= 0 && n < 10 {
			text = "0" + text
		}
	}
	return text + ". "
}

func alphabetic(n int, first rune) string {
	if n < 1 {
		return strconv.Itoa(n)
	}
	var out []rune
	for ; n > 0; n = (n - 1) / 26 {
		out = append(out, first+rune((n-1)%26))
	}
	slices.Reverse(out)
	return string(out)
}

func roman(n int) string {
	if n < 1 || n > 3999 {
		return strconv.Itoa(n)
	}
	var b strings.Builder
	for _, r := range []struct {
		v int
		s string
	}{{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"}, {100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"}, {10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"}} {
		for n >= r.v {
			b.WriteString(r.s)
			n -= r.v
		}
	}
	return b.String()
}
