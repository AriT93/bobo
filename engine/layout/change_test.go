package layout

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/dom"
)

var (
	changeSeed     = flag.Uint64("change.seed", 0, "run only this seed of TestRandomChanges")
	changeStart    = flag.Uint64("change.start", 1, "first seed of TestRandomChanges")
	changeRuns     = flag.Uint64("change.runs", 300, "documents of TestRandomChanges")
	changeVertical = flag.Bool("change.vertical", false, "run random changes in vertical writing modes")
)

// changer makes random changes to a document.
type changer struct {
	r        *rand.Rand
	doc      *dom.Document
	sheet    *sheet.Sheet
	views    []*View
	log      []string
	n        int
	vertical bool
}

const changeSheet = `
body{margin:4px;font:10px/1.2 sans-serif}
.a{color:red;width:80px} .b{display:inline-block;padding:2px} .c{float:left;width:30%} .d{display:flex;flex-wrap:wrap}
.e{display:none} .f{position:absolute;left:5px;top:5px} .g{position:relative;top:3px;margin:auto} .h{display:contents}
.a .b{color:blue;font-size:2em} .a>.c{margin:5px} .b+.c{clear:both} .c~.d{padding:3px} :first-child.g{border:1px solid} li:last-child{margin:7px}
.k:empty{height:9px} .l:nth-child(odd){padding-left:4px} .a::before{content:"[" attr(data-x) "]"} .b.d::after{content:counter(x) "]"}
.m{border-collapse:collapse} .n{display:table-cell;vertical-align:middle} .o{display:table-row} .p{display:inline} .q{overflow:auto;height:20px;width:40px}
.r{margin:-6px 0 12%} .s{width:min-content} .t{white-space:pre} .u{height:50%} .v{all:inherit} .w{padding:inherit;border:inherit}
#i1{font-size:14px} #i2 p{margin:0} [data-x="1"]{letter-spacing:1px} [data-x] + *{text-indent:4px} .x:not(.a){min-height:12px}
.y{writing-mode:horizontal-tb;direction:rtl} .z{float:right;clear:left} .aa{--v:3px} .bb{margin:var(--v,1px)} :is(.a,.b) > :is(.x,.y){outline:1px solid;display:block}
.cc{list-style-position:inside} .dd{transform:translate(3px,2px)} .ee{aspect-ratio:2} .ff{column-gap:3px;flex:1 1 20px} .gg{content-visibility:hidden}
::slotted(.a){margin:3px} .hh{position:sticky;top:0} .ii{overflow-wrap:anywhere;width:12px} .jj{position:fixed;right:0} .kk{visibility:hidden}
:disabled + *{padding:2px} :checked{width:9px} .a:lang(de){margin:1px} .b:dir(rtl) .c{width:11px}
.ll{display:grid;grid-template-columns:repeat(2,minmax(12px,1fr));gap:3px;grid-auto-flow:dense}
.mm{display:inline-grid;grid:20px auto / 40% auto;justify-items:center}
.nn{order:-1;grid-column:span 2;grid-row:2;align-self:end}
.oo{display:grid;grid-template-columns:subgrid;grid-column:span 2;gap:5px}
.pp{display:grid;grid-template-rows:subgrid [a] [b] [c];grid-row:span 2}
.qq{display:grid;grid-template:subgrid / subgrid}
.rr{writing-mode:vertical-rl}
.k + *{color:teal} .l ~ * *{font-size:7px}
`

var (
	changeTags    = []string{"div", "div", "p", "span", "span", "b", "ul", "ol", "li", "table", "tbody", "tr", "td", "td", "img", "br", "input", "select", "button", "details", "summary", "q", "a", "h2", "textarea", "slot"}
	changeClasses = strings.Fields("a b c d e f g h k l m n o p q r s t u v w x y z aa bb cc dd ee ff gg hh ii jj kk ll mm nn oo pp qq rr")
	changeWords   = []string{"one", " two ", "three four", "", " ", "a longer piece of text that wraps", "x\ny", "\t", "שלום"}
	changeRules   = []string{".a{width:60px}", ".l{color:green}", "li{padding:1px}", "@media (min-width:10px){.b{margin:2px}}", ".c .d{float:none}", "*{box-sizing:border-box}", "@layer x{.x{width:10px}}", ".x:has(.a){padding:2px}"}
)

func pick[T any](r *rand.Rand, l []T) T { return l[r.IntN(len(l))] }

func (c *changer) note(format string, a ...any) { c.log = append(c.log, fmt.Sprintf(format, a...)) }

func (c *changer) elements() (all []*dom.Node) {
	each(c.doc, func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.Data != "html" && n.Data != "head" && n.Data != "style" {
			all = append(all, n)
		}
	})
	return all
}

func (c *changer) create(name string) *dom.Node {
	n, err := c.doc.CreateElement(name)
	if err != nil {
		panic(err)
	}
	return n
}

func (c *changer) element() *dom.Node {
	c.n++
	n := c.create(pick(c.r, changeTags))
	n.SetAttribute("n", fmt.Sprint(c.n))
	for range c.r.IntN(3) {
		n.SetAttribute("class", strings.TrimSpace(attr(n, "class")+" "+pick(c.r, changeClasses)))
	}
	if c.r.IntN(2) == 0 {
		n.AppendChild(c.doc.CreateTextNode(pick(c.r, changeWords)))
	}
	return n
}

func attr(n *dom.Node, name string) string { v, _ := n.GetAttribute(name); return v }

func (c *changer) change() {
	r := c.r
	all := c.elements()
	n := pick(r, all)
	if c.vertical && n.Data == "body" && len(all) > 1 {
		n = pick(r, all[1:])
	}
	id := n.Data + attr(n, "n")
	switch k := r.IntN(20); {
	case k < 5:
		x := pick(r, changeClasses)
		list := strings.Fields(attr(n, "class"))
		if i := slices.Index(list, x); i >= 0 {
			list = slices.Delete(list, i, i+1)
		} else {
			list = append(list, x)
		}
		c.note("%s class %v", id, list)
		n.SetAttribute("class", strings.Join(list, " "))
	case k < 9:
		p := n
		if r.IntN(8) == 0 && n.Shadow != nil {
			p = n.Shadow
		}
		x := c.element()
		if r.IntN(3) == 0 {
			x.AppendChild(c.element())
		}
		var before *dom.Node
		if r.IntN(2) == 0 {
			before = p.FirstChild
		}
		c.note("%s insert %s%s class %q first %v", id, x.Data, attr(x, "n"), attr(x, "class"), before != nil)
		p.InsertBefore(x, before)
	case k < 11:
		x := pick(r, changeWords)
		c.note("%s text %q", id, x)
		n.AppendChild(c.doc.CreateTextNode(x))
	case k < 13:
		if n.Data != "body" {
			c.note("%s remove", id)
			n.Parent.RemoveChild(n)
		}
	case k < 14:
		p := pick(r, all)
		if n.Data != "body" {
			c.note("%s move to %s%s", id, p.Data, attr(p, "n"))
			p.AppendChild(n) // fails for a descendant
		}
	case k < 15:
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if x.Type == dom.TextNode {
				w := pick(r, changeWords)
				c.note("%s set text %q", id, w)
				x.Data = w
				x.Changed()
				break
			}
		}
	case k < 17:
		a := pick(r, [][2]string{{"style", "width:33px"}, {"style", ""}, {"style", "margin:3px;color:lime"}, {"data-x", "1"}, {"data-x", "2"}, {"id", "i1"}, {"id", "i2"}, {"colspan", "2"},
			{"open", ""}, {"value", "3"}, {"start", "4"}, {"width", "20"}, {"dir", "rtl"}, {"slot", "s"}, {"name", "s"}, {"hidden", ""}, {"border", "2"}, {"type", "submit"}, {"cellpadding", "3"}, {"disabled", ""}, {"checked", ""}, {"lang", "de"}})
		if r.IntN(3) == 0 {
			c.note("%s remove %s", id, a[0])
			n.RemoveAttribute(a[0])
		} else {
			c.note("%s set %v", id, a)
			n.SetAttribute(a[0], a[1])
		}
	case k < 18:
		if n.Shadow == nil && (n.Data == "div" || n.Data == "span" || n.Data == "p") {
			c.note("%s shadow", id)
			root, err := n.AttachShadow("open")
			if err == nil {
				root.AppendChild(c.element())
				root.AppendChild(c.create("slot"))
				if r.IntN(2) == 0 {
					s := c.create("slot")
					s.SetAttribute("name", "s")
					root.AppendChild(s)
				}
			}
		}
	case k < 19:
		if r.IntN(4) == 0 {
			src := pick(r, changeRules)
			rule, err := c.sheet.ParseRule(src, nil)
			if err != nil {
				panic(err)
			}
			c.note("rule %s", src)
			c.sheet.Rules = append(c.sheet.Rules, rule)
			for _, v := range c.views {
				v.RuleAdded(c.sheet, rule)
			}
		}
	default:
		c.note("scroll")
		y := float64(r.IntN(50))
		for _, v := range c.views {
			v.ScrollTo(0, y)
		}
	}
}

// describe asks a view about everything.
func describe(t *testing.T, v *View, all []*dom.Node) []string {
	var out []string
	say := func(n *dom.Node, what string, x any, err error) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s%s %s: %v", n.Data, attr(n, "n"), what, x))
	}
	near := func(l []Rect) (s [][4]float64) {
		for _, r := range l {
			s = append(s, [4]float64{math.Round(r.X*20) / 20, math.Round(r.Y*20) / 20, math.Round(r.W*20) / 20, math.Round(r.H*20) / 20})
		}
		return s
	}
	for _, n := range all {
		for _, p := range []string{"color", "display", "width", "margin-left", "font-size", "padding-top", "--v"} {
			x, err := v.ResolvedValue(n, "", p)
			say(n, p, x, err)
		}
		x, err := v.ResolvedValue(n, "::before", "content")
		say(n, "before", x, err)
		r, err := v.ClientRects(n)
		say(n, "rects", near(r), err)
		w, h, err := v.ScrollSize(n)
		say(n, "scroll", near([]Rect{{0, 0, w, h}}), err)
		s, err := v.InnerText(n)
		say(n, "text", fmt.Sprintf("%q", s), err)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == dom.TextNode {
				r, err := v.ClientRects(c)
				say(n, fmt.Sprintf("node %q", c.Data), near(r), err)
			}
		}
	}
	for y := 3.3; y < 100; y += 17 {
		l, err := v.ElementsFromPoint(21.7, y)
		s := ""
		for _, n := range l {
			s += " " + n.Data + attr(n, "n")
		}
		say(v.doc, fmt.Sprint("point ", y), s, err)
	}
	return out
}

// runRandomChanges compares a view that lives through changes with a new one.
func runRandomChanges(t *testing.T, seed uint64, vertical bool) {
	doc := parse(t, `<!DOCTYPE html><body n=0><div n=1><p n=2>text <b n=3>bold</b> more</p></div><table n=4><tr n=5><td n=6>cell<td n=7>cell</table><ul n=8><li n=9>x<li n=10>y</ul>`)
	css := changeSheet
	if vertical {
		mode := []string{"vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr"}[seed%4]
		css = "html{writing-mode:" + mode + "}\n" + css
	}
	c := &changer{r: rand.New(rand.NewPCG(seed, 1)), doc: doc, n: 10, vertical: vertical, sheet: sheet.Parse(css, sheet.Options{})}
	o := Options{Width: 200, Height: 100, Measurer: fixed{}, Sheets: func() []Sheet { return []Sheet{{Sheet: c.sheet}} }}
	v := NewView(doc, o)
	// few is asked for some styles only, so that it does not have the others.
	few := NewView(doc, o)
	c.views = []*View{v, few}
	for range 12 {
		c.log = append(c.log, "--")
		for range 1 + c.r.IntN(4) {
			c.change()
		}
		all := c.elements()
		if c.r.IntN(3) == 0 {
			// Not all of the styles or the layout is known then.
			v.InnerText(pick(c.r, all))
			continue
		}
		fresh := NewView(doc, o)
		fresh.ScrollTo(v.Scroll())
		got, want := describe(t, v, all), describe(t, fresh, all)
		for range 3 {
			some := pick(c.r, all)
			for _, p := range []string{"color", "font-size", "--v"} { // which need no layout
				x, _ := few.ResolvedValue(some, "", p)
				y, _ := fresh.ResolvedValue(some, "", p)
				got, want = append(got, "few: "+p+" "+x), append(want, "few: "+p+" "+y)
			}
		}
		var bad []string
		for i := range want {
			if got[i] != want[i] && len(bad) < 8 {
				bad = append(bad, "got  "+got[i], "want "+want[i])
			}
		}
		if bad != nil {
			var b strings.Builder
			dump(&b, doc.LastChild)
			t.Fatalf("seed %d:\n%s\n%s\n%s", seed, strings.Join(bad, "\n"), strings.Join(c.log, "\n"), b.String())
		}
	}
}

func TestVerticalReusedMarginCache(t *testing.T) {
	runRandomChanges(t, 590, true)
}

func TestVerticalReusedPlacement(t *testing.T) {
	for _, seed := range []uint64{3768, 10103, 17337, 21031, 50825, 62031, 66489, 82389} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			runRandomChanges(t, seed, true)
		})
	}
}

func TestRandomChanges(t *testing.T) {
	run := func(t *testing.T, seed uint64) { runRandomChanges(t, seed, *changeVertical) }
	if *changeSeed != 0 {
		run(t, *changeSeed)
		return
	}
	// A break hiding display: contents descendants and a collapsed table
	// changing size inside a flex container.
	for _, seed := range []uint64{41439, 45332} {
		if *changeStart == 1 && *changeRuns == 300 {
			run(t, seed)
		}
	}
	// Vertical blocks in horizontal ones: measuring them must not depend on an
	// earlier layout, and their limits come from all ancestors.
	for _, seed := range []uint64{731, 911, 1181, 1408, 1777, 3456, 3759} {
		runRandomChanges(t, seed, false)
	}
	for _, seed := range []uint64{7, 81, 838, 1456, 4744, 12729} {
		runRandomChanges(t, seed, true)
	}
	runs := *changeRuns
	if testing.Short() || raceEnabled {
		runs = min(runs, 20)
	}
	// Large runs can check independent documents in parallel.
	shards := uint64(1)
	if runs >= 10000 {
		shards = 8
	}
	for shard := range shards {
		t.Run(fmt.Sprint(shard), func(t *testing.T) {
			if shards > 1 {
				t.Parallel()
			}
			for seed := *changeStart + shard; seed < *changeStart+runs; seed += shards {
				run(t, seed)
			}
		})
	}
}

func dump(b *strings.Builder, n *dom.Node) {
	switch n.Type {
	case dom.TextNode:
		fmt.Fprintf(b, "%q", n.Data)
		return
	case dom.ElementNode:
		b.WriteString("<" + n.Data)
		n.EachAttr(func(_, name, value string) bool {
			fmt.Fprintf(b, " %s=%q", name, value)
			return true
		})
		b.WriteString(">")
	default:
		b.WriteString("#shadow(")
		defer b.WriteString(")")
	}
	if n.Shadow != nil {
		dump(b, n.Shadow)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		dump(b, c)
	}
	if n.Type == dom.ElementNode {
		b.WriteString("</" + n.Data + ">")
	}
}

// TestChangeAborted stops the work in the middle of a change.
func TestChangeAborted(t *testing.T) {
	doc := parse(t, page(20<<10))
	left := math.MaxInt
	v := NewView(doc, Options{Check: func() error {
		if left--; left < 0 {
			return errStop
		}
		return nil
	}})
	body := byTag(doc, "body")
	for i := range 40 {
		left = math.MaxInt
		body.SetAttribute("style", fmt.Sprintf("font-size:%dpx", 10+i%7))
		left = i
		v.BoundingClientRect(body)
		left = math.MaxInt
		got, err := v.BoundingClientRect(body)
		want, _ := NewView(doc, Options{}).BoundingClientRect(body)
		if err != nil || got != want {
			t.Fatalf("after %d checks: got %v, %v, want %v", i, got, err, want)
		}
	}
}

var errStop = errors.New("stop")
