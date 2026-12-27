package selector_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/syntax"
)

func ids(els []selector.Element) string {
	var out []string
	for _, el := range els {
		id, _ := el.Attr("", "id")
		out = append(out, id)
	}
	return strings.Join(out, " ")
}

const page = `<html id=html lang=en><body id=body><div id=a class="x y"><p id=p1 class=One>t</p><p id=p2><b id=b1></b></p><span id=s1></span><p id=p3 lang=fr-CA></p></div>` +
	`<ul id=ul><li id=l1><li id=l2 class=x><li id=l3><li id=l4 class=x><li id=l5></ul>` +
	`<form id=f dir=rtl><input id=i1 type=TEXT required><input id=i2 type=checkbox checked disabled><a id=k href=#>k</a></form><svg id=svg><g id=g></g></svg></body></html>`

func TestQuery(t *testing.T) {
	doc := csstest.Parse(page)
	for sel, want := range map[string]string{
		"p": "p1 p2 p3", "P": "p1 p2 p3", "#a > p": "p1 p2 p3", "#a p + *": "p2 s1",
		"p ~ p": "p2 p3", ".x": "a l2 l4", ".one": "", ".One": "p1", "[type=text]": "i1", "[id=A]": "", "[id=A i]": "a",
		"[type=text s]": "", "[class~=y]": "a", "[lang|=fr]": "p3", "[id^=l]": "l1 l2 l3 l4 l5", "[id^='']": "",
		"li:nth-child(odd)": "l1 l3 l5", "li:nth-last-child(2)": "l4", "li:nth-child(-n+2)": "l1 l2",
		"li:nth-child(2 of .x)": "l4", "li:nth-last-child(2 of .x)": "l2", "p:nth-of-type(3)": "p3", "p:last-of-type": "p3", "span:only-of-type": "s1",
		"b:empty": "b1", "div:has(> span)": "a", "p:has(b)": "p2", "p:has(+ span)": "p2", "p:has(~ span)": "p1 p2",
		"li:has(~ .x + li)": "l1 l2 l3", ":has(> p > b)": "a", "div:has(p ~ p)": "a", "p:has(~ p > b)": "p1", "html:has(ul > .x ~ .x)": "html", "ul:has(.x + .x)": "", "body:has(form input:checked)": "body", "body:has(form p)": "",
		":is(#a, ul) > :not(p, li)": "s1", ":where(p, ::before, 1)": "p1 p2 p3", ":root": "html", ":scope > body": "body",
		":lang(fr)": "p3", ":lang('*-CA')": "p3", "p:lang(en)": "p1 p2", "input:dir(rtl)": "i1 i2", "ul:dir(ltr)": "ul",
		":checked": "i2", ":disabled": "i2", "input:enabled": "i1", ":required": "i1", ":any-link": "k", ":visited": "",
		":read-write": "i1", "html > body > div > p > b": "b1", "p::before": "", "&": "html", "g": "g", "body div b": "b1",
		"*|b": "b1", "|b": "", "[*|lang]": "html p3", "ul :not(:has(*)):not(.x)": "l1 l3 l5",
	} {
		l, err := selector.Parse(sel)
		if err != nil {
			t.Errorf("%s: %v", sel, err)
			continue
		}
		m := selector.Matcher{}
		if got := ids(m.QueryAll(doc, l)); got != want {
			t.Errorf("%s got %q want %q", sel, got, want)
		}
		first, _, _ := strings.Cut(want, " ")
		if el := m.Query(doc, l); (el == nil) != (want == "") || el != nil && ids([]selector.Element{el}) != first {
			t.Errorf("%s Query got %v", sel, el)
		}
		// The ancestor filter may never reject a match.
		for _, el := range m.QueryAll(doc, l) {
			m.Enter(el)
			if !slices.ContainsFunc(l, func(c *selector.Complex) bool { return m.MatchesComplex(c, el) && m.MayMatch(c) }) {
				t.Errorf("%s: filter rejected %v", sel, ids([]selector.Element{el}))
			}
		}
	}
	m := selector.Matcher{Quirks: true}
	l, _ := selector.Parse(".one, #P2")
	if got := ids(m.QueryAll(doc, l)); got != "p1 p2" {
		t.Error("quirks", got)
	}
	l, _ = selector.Parse("div, body")
	if el := m.Closest(l, doc.Find("b1")); ids([]selector.Element{el}) != "a" {
		t.Error("closest", el)
	}
}

func TestSpecificityAndSerialize(t *testing.T) {
	for _, c := range []struct {
		in, out string
		a, b, c int
	}{
		{"*", "*", 0, 0, 0},
		{"A.b#c[d]:hover::BEFORE", "A.b#c[d]:hover::before", 1, 3, 2},
		{":is(#a, b c)", ":is(#a, b c)", 1, 0, 0},
		{":where(#a)", ":where(#a)", 0, 0, 0},
		{":not(.a, #b) d", ":not(.a, #b) d", 1, 0, 1},
		{"a:nth-child( 2N + 1 of .x, #y )", "a:nth-child(2n+1 of .x, #y)", 1, 1, 1},
		{"a:has( > .b )", "a:has(> .b)", 0, 1, 1},
		{"a>b+c~d e", "a > b + c ~ d e", 0, 0, 5},
		{"*.a", ".a", 0, 1, 0},
		{":before", "::before", 0, 0, 1},
		{`[a="b" I]`, `[a="b" i]`, 0, 1, 0},
		{"::slotted(.a)", "::slotted(.a)", 0, 1, 1},
		{"x::part( a  b )::after", "x::part(a b)::after", 0, 0, 3},
		{":host(.a) b", ":host(.a) b", 0, 2, 1},
	} {
		l, err := selector.Parse(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if l.String() != c.out {
			t.Errorf("%s serialized to %s", c.in, l)
		}
		if a, b, d := l.Specificity().Parts(); a != c.a || b != c.b || d != c.c {
			t.Errorf("%s specificity %d,%d,%d", c.in, a, b, d)
		}
	}
}

func TestNesting(t *testing.T) {
	doc := csstest.Parse(page)
	parent, _ := selector.Parse("#a, ul")
	parse := func(s string, mode selector.Mode) selector.List {
		l, err := selector.ParseValues(syntax.ParseValues(s), nil, mode)
		if err != nil {
			t.Fatal(s, err)
		}
		return l
	}
	for in, want := range map[string][2]string{
		"p":                 {"& p", "p1 p2 p3"},
		"> p":               {"& > p", "p1 p2 p3"},
		"&.x":               {"&.x", "a"},
		"body &":            {"body &", "a ul"},
		":is(&, b)":         {":is(&, b)", "a b1 ul"},
		"+ ul, li:has(+ &)": {"& + ul, & li:has(+ &)", "ul"},
	} {
		l := parse(in, selector.Nested)
		if in[0] != '+' && l.String() != want[0] {
			t.Errorf("%s got %s", in, l)
		}
		m := selector.Matcher{}
		if got := ids(m.QueryAll(doc, l.Bind(parent))); got != want[1] {
			t.Errorf("%s matched %q want %q", in, got, want[1])
		}
	}
	if s := parse("p", selector.Nested).Bind(parent).Specificity(); s != selector.NewSpecificity(1, 0, 1) {
		t.Error("nested specificity", s)
	}
}

func TestShadow(t *testing.T) {
	doc := csstest.Parse(`<body id=body class=dark><x-a id=h class=c exportparts="lab: outer"><template shadowrootmode=open>` +
		`<div id=in part="lab other"><slot id=slot name=s></slot></div></template><i id=light slot=s></i></x-a>`)
	host, in, light := doc.Find("h"), doc.Find("in"), doc.Find("light")
	for _, c := range []struct {
		sel  string
		host *csstest.Node
		el   *csstest.Node
		want bool
	}{
		{":host", host, host, true}, {":host", nil, host, false}, {":host(.c)", host, host, true}, {":host(.d)", host, host, false},
		{":host-context(.dark)", host, host, true}, {":host-context(.light) div", host, in, false}, {":host-context(.dark) div", host, in, true},
		{":host > div", host, in, true}, {".c > div", host, in, false}, {"x-a", host, host, false}, {"*", host, host, false}, {"x-a", nil, host, true},
		{"::slotted(i)", host, light, true}, {"div ::slotted(i)", host, light, true}, {"::slotted(b)", host, light, false},
		{"slot[name=s]::slotted(*)", host, light, true}, {"x-a::part(lab)", nil, in, true}, {"x-a::part(lab other)", nil, in, true},
		{"x-a::part(nope)", nil, in, false}, {".dark > x-a::part(lab)", nil, in, true}, {":host::part(lab)", host, in, true},
		{":not(:host)", host, host, false}, {":not(.z)", host, host, false}, {":is(:host)", host, host, true},
	} {
		l, err := selector.Parse(c.sel)
		if err != nil {
			t.Errorf("%s: %v", c.sel, err)
			continue
		}
		m := selector.Matcher{}
		if c.host != nil {
			m.Host = c.host
		}
		if got := m.MatchesComplex(l[0], c.el); got != c.want {
			t.Errorf("%s on %s got %v", c.sel, c.el.Name, got)
		}
	}
}

func TestHostile(t *testing.T) {
	// A deep tree and a wide one.
	doc := csstest.Parse("<body id=body></body>")
	n := doc.Find("body")
	for range 400 {
		c := csstest.New("b", "class", "x")
		n.Append(c)
		n = c
	}
	wide := csstest.New("ul")
	doc.Find("body").Append(wide)
	for range 3000 {
		wide.Append(csstest.New("li", "class", "x"))
	}
	nested, _ := selector.Parse(".x")
	for range 40 {
		l, err := selector.ParseValues(syntax.ParseValues("& &, & > &"), nil, selector.Nested)
		if err != nil {
			t.Fatal(err)
		}
		nested = l.Bind(nested)
	}
	run := func(name string, l selector.List) {
		start := time.Now()
		m := selector.Matcher{}
		m.QueryAll(doc, l)
		if d := time.Since(start); d > time.Minute { // a second or two on a machine that is not busy
			t.Errorf("%s took %v", name, d)
		} else {
			t.Log(name, d)
		}
	}
	run("nested &", nested)
	for name, s := range map[string]string{
		"mixed combinators":  ".y > " + strings.Repeat(".x > .x ", 20) + ".x",
		"nested not":         strings.Repeat(":not(.y ", 100) + ".y" + strings.Repeat(")", 100),
		"wide not":           ":not(" + strings.Repeat(":not(.x > .x, .y .x), ", 200) + ".z)",
		"has descendant":     ".x:has(.y > .x .x > .x .x)",
		"has chain":          ".x:has(.y) .x:has(.y) .x:has(.y)",
		"has mixed":          ".x:has(~ .y > .x ~ .x)",
		"has sibling":        ".x:has(~ .y)",
		"nth":                "li:nth-child(2n+1 of .x):nth-last-child(3n of .x)",
		"siblings":           ".y + " + strings.Repeat(".x + .x ~ ", 20) + ".x",
		"is in is":           strings.Repeat(":is(.x .x, ", 60) + ".y" + strings.Repeat(")", 60),
		"deep then no match": strings.Repeat(".x ", 500) + ".x",
	} {
		l, err := selector.Parse(s)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		run(name, l)
	}
}

// TestMemo checks that remembered results equal computed ones, with random
// selectors and trees.
func TestMemo(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	names := []string{"a", "b", "i"}
	simple := func() string { return []string{"a", "b", "i", ".x", ".y", "*", "a.x"}[rnd.IntN(7)] }
	var complexSel func(depth int) string
	complexSel = func(depth int) string {
		s := ""
		for i := range 1 + rnd.IntN(5) {
			if i > 0 {
				s += []string{" ", " > ", " + ", " ~ "}[rnd.IntN(4)]
			}
			s += simple()
			if depth > 0 && rnd.IntN(4) == 0 {
				s += []string{":is(", ":not(", ":has(", ":has(> ", ":has(~ ", ":has(+ "}[rnd.IntN(6)] + complexSel(0) + ")"
			}
		}
		return s
	}
	defer selector.SetMemoAfter(selector.SetMemoAfter(0))
	hits := 0
	for range 300 {
		doc := csstest.Parse("<body></body>")
		body := doc.FirstElement().FirstElement().NextElement().(*csstest.Node)
		nodes := []*csstest.Node{body}
		for i := range 25 {
			n := csstest.New(names[rnd.IntN(3)], "class", []string{"", "x", "y", "x y"}[rnd.IntN(4)], "id", fmt.Sprint(i))
			nodes[rnd.IntN(len(nodes))].Append(n)
			nodes = append(nodes, n)
		}
		shared := &selector.Matcher{}
		for range 20 {
			s := complexSel(1)
			l, err := selector.Parse(s)
			if err != nil {
				t.Fatal(s, err)
			}
			selector.SetMemoAfter(0)
			got := ids(shared.QueryAll(doc, l))
			selector.SetMemoAfter(1 << 30)
			want := ids((&selector.Matcher{}).QueryAll(doc, l))
			if got != want {
				t.Fatalf("%s got %q want %q", s, got, want)
			}
			if got != "" {
				hits++
			}
			// :has() against a direct search with :scope.
			rel := complexSel(0)
			h, _ := selector.Parse(":has(" + rel + ")")
			direct, _ := selector.Parse(":scope " + rel)
			for _, n := range nodes {
				a := (&selector.Matcher{}).Matches(h, n)
				if b := (&selector.Matcher{Scope: n}).Query(n, direct) != nil; a != b {
					t.Fatalf(":has(%s) got %v want %v", rel, a, b)
				}
			}
		}
	}
	if hits < 500 {
		t.Error("too few matches to mean much:", hits)
	}
}

func TestWPTParsing(t *testing.T) {
	total, failed := 0, 0
	for name, src := range csstest.Files(t, "css/selectors/parsing/*.html", "css/css-shadow/parsing/*.html", "css/css-pseudo/parsing/*.html", "css/css-scoping/parsing/*.html") {
		if strings.Contains(name, "tentative") {
			continue
		}
		check := func(args []any, valid bool) {
			in, ok := args[0].(string)
			if !ok {
				return
			}
			total++
			l, err := selector.Parse(in)
			if (err == nil) != valid {
				failed++
				t.Logf("%s: %s valid=%v, want %v", name, in, err == nil, valid)
				return
			}
			if !valid {
				return
			}
			want := []string{in}
			if len(args) > 1 {
				switch w := args[1].(type) {
				case string:
					want = []string{w}
				case []string:
					want = w
				}
			}
			if !slices.Contains(want, l.String()) {
				failed++
				t.Logf("%s: %s serialized to %s, want %q", name, in, l, want)
			}
		}
		for _, fn := range []string{"test_valid_selector", "test_valid_forgiving_selector"} {
			for _, args := range csstest.Calls(src, fn) {
				check(args, true)
			}
		}
		for _, args := range csstest.Calls(src, "test_invalid_selector") {
			check(args, false)
		}
	}
	t.Logf("%d of %d failed", failed, total)
	if failed > maxParsingFailures {
		t.Errorf("%d failures, expected at most %d", failed, maxParsingFailures)
	}
}

// maxParsingFailures counts cases for features that this package leaves out.
const maxParsingFailures = 0

func TestWPTQuery(t *testing.T) {
	dir := filepath.Join(csstest.WPT(t), "dom/nodes")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	doc := csstest.Parse(read("ParentNode-querySelector-All-content.html"))
	doc.Find("target").Extra |= selector.StateTarget
	table := read("selectors.js")
	field := regexp.MustCompile(`(?m)^\s*\{name:.*?selector: *(.*)$`)
	expect := regexp.MustCompile(`expect: *(.*)`)
	exclude := regexp.MustCompile(`exclude: *\[[^\]]*"(document|html)"`)
	total := 0
	for _, m := range field.FindAllStringSubmatch(table, -1) {
		sel, ok := csstest.Literal(m[1]).(string)
		if !ok {
			t.Log("skipped", m[0])
			continue
		}
		total++
		l, err := selector.Parse(sel)
		e := expect.FindStringSubmatch(m[0])
		if e == nil {
			if err == nil {
				t.Errorf("%q parsed", sel)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", sel, err)
			continue
		}
		want, ok := csstest.Literal(e[1]).([]string)
		if !ok || exclude.MatchString(m[0]) || strings.Contains(m[0], "TEST_FIND") || sel == "*" {
			continue
		}
		// A script adds the namespaced nodes these look for.
		if strings.Contains(sel, "|TiTlE") || strings.Contains(sel, "|div") || strings.Contains(sel, "|*") {
			continue
		}
		if got := ids((&selector.Matcher{}).QueryAll(doc, l)); got != strings.Join(want, " ") {
			t.Errorf("%q got %q want %q", sel, got, want)
		}
	}
	t.Log(total, "selectors")
}

func FuzzSelector(f *testing.F) {
	for _, s := range []string{"a b>c+d~e", ":is(a,.b,#c):not([d=e i])", ":has(> a ~ b)", ":nth-child(2n+1 of a)", "::slotted(a)::before", "a::part(x):hover", "& > :host(.a)", "*|a|b", ":lang(en, '*-x')"} {
		f.Add(s)
	}
	doc := csstest.Parse(page)
	f.Fuzz(func(t *testing.T, s string) {
		l, err := selector.Parse(s)
		if err != nil {
			return
		}
		out := l.String()
		again, err := selector.Parse(out)
		if err != nil {
			t.Fatalf("%q serialized to %q, which does not parse", s, out)
		}
		if again.String() != out || again.Specificity() != l.Specificity() {
			t.Fatalf("%q serialized to %q then %q", s, out, again)
		}
		a := (&selector.Matcher{}).QueryAll(doc, l)
		b := (&selector.Matcher{}).QueryAll(doc, again)
		if fmt.Sprint(ids(a)) != fmt.Sprint(ids(b)) {
			t.Fatalf("%q and %q match different elements", s, out)
		}
	})
}

// Parsing takes time in proportion to the length of a selector.
func TestLongSelector(t *testing.T) {
	measure := func(n int) time.Duration {
		start := time.Now()
		if _, err := selector.Parse(strings.Repeat("a ", n)); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	for try := 0; ; try++ {
		small, large := measure(20_000), measure(160_000)
		if large < 24*small+200*time.Millisecond {
			return
		}
		if try == 3 {
			t.Fatalf("%v, then %v for 8 times the length", small, large)
		}
	}
}
