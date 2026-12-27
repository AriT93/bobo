package syntax

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// jsonCases reads a file of the css-parsing-tests project.
func jsonCases(t *testing.T, name string) (cases [][2]any) {
	t.Helper()
	dir := os.Getenv("BOBO_CSS_PARSING_TESTS_DIR")
	if dir == "" {
		t.Skip("BOBO_CSS_PARSING_TESTS_DIR unset")
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	var list []any
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(list); i += 2 {
		cases = append(cases, [2]any{list[i], list[i+1]})
	}
	return cases
}

func jsonValues(vals []Value) []any {
	out := []any{}
	for i := range vals {
		v := &vals[i]
		num := func(name string, extra ...any) []any {
			kind := "number"
			if v.Integer {
				kind = "integer"
			}
			raw := strings.TrimSuffix(v.Raw, "%")
			if v.Type == Dimension {
				raw = numberText(raw)
			}
			return append([]any{name, raw, v.Num, kind}, extra...)
		}
		switch v.Type {
		case Ident:
			out = append(out, []any{"ident", v.Text})
		case AtKeyword:
			out = append(out, []any{"at-keyword", v.Text})
		case Hash:
			kind := "unrestricted"
			if v.ID {
				kind = "id"
			}
			out = append(out, []any{"hash", v.Text, kind})
		case String:
			out = append(out, []any{"string", v.Text})
		case URL:
			out = append(out, []any{"url", v.Text})
		case BadString:
			out = append(out, []any{"error", "bad-string"})
		case BadURL:
			out = append(out, []any{"error", "bad-url"})
		case Number:
			out = append(out, num("number"))
		case Percentage:
			out = append(out, num("percentage"))
		case Dimension:
			out = append(out, num("dimension", v.Text))
		case Whitespace:
			out = append(out, " ")
		case CloseCurly, CloseParen, CloseSquare:
			out = append(out, []any{"error", v.Raw})
		case Function:
			out = append(out, append([]any{"function", v.Text}, jsonValues(v.Args)...))
		case OpenParen:
			out = append(out, append([]any{"()"}, jsonValues(v.Args)...))
		case OpenSquare:
			out = append(out, append([]any{"[]"}, jsonValues(v.Args)...))
		case OpenCurly:
			out = append(out, append([]any{"{}"}, jsonValues(v.Args)...))
		case Delim:
			out = append(out, v.Text)
		default:
			out = append(out, v.Raw)
		}
	}
	return out
}

func numberText(s string) string {
	i := 0
	digits := func() {
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	digits()
	if i+1 < len(s) && s[i] == '.' && isDigit(s[i+1]) {
		i++
		digits()
	}
	if i+1 < len(s) && s[i]|0x20 == 'e' {
		j := i + 1
		if s[j] == '+' || s[j] == '-' {
			j++
		}
		if j < len(s) && isDigit(s[j]) {
			i = j
			digits()
		}
	}
	return s[:i]
}

func jsonRule(r *Rule) []any {
	var block any
	if r.HasBlock {
		block = jsonValues(ParseValues(r.BlockText))
	}
	if r.At != "" {
		return []any{"at-rule", r.At, jsonValues(r.Prelude), block}
	}
	return []any{"qualified rule", jsonValues(r.Prelude), block}
}

func jsonDecl(d *Declaration) []any {
	return []any{"declaration", d.Name, jsonValues(d.Value), d.Important}
}

// normalize drops details that this parser does not report: error entries
// for skipped constructs, eof markers, and whitespace around blocks and
// values. It also splits the old two-character match tokens.
func normalize(v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	out := []any{}
	for _, x := range list {
		if s, ok := x.(string); ok {
			switch s {
			case "~=", "|=", "^=", "$=", "*=", "||":
				out = append(out, s[:1], s[1:])
				continue
			}
		}
		if l, ok := x.([]any); ok && len(l) == 2 && l[0] == "error" {
			switch l[1] {
			case "eof-in-string", "eof-in-url", "invalid", "empty", "extra-input":
				continue
			}
		}
		out = append(out, normalize(x))
	}
	trim := func(i int) {
		if i >= len(out) {
			return
		}
		b, ok := out[i].([]any)
		if !ok {
			return
		}
		for len(b) > 0 && b[0] == " " {
			b = b[1:]
		}
		for len(b) > 0 && b[len(b)-1] == " " {
			b = b[:len(b)-1]
		}
		out[i] = b
	}
	if len(out) > 0 {
		switch out[0] {
		case "at-rule":
			trim(3)
			trim(2)
			out[1] = Lower(out[1].(string))
		case "qualified rule":
			trim(2)
			trim(1)
		case "declaration":
			trim(2)
			out[1] = Lower(out[1].(string))
		}
	}
	return out
}

func compare(t *testing.T, in any, got, want any) {
	t.Helper()
	got, want = normalize(got), normalize(want)
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("%q\n got %s\nwant %s", in, g, w)
	}
}

func TestJSONComponentValues(t *testing.T) {
	for _, c := range jsonCases(t, "component_value_list.json") {
		// These use the urange token, which only exists in a descriptor.
		if w, _ := json.Marshal(c[1]); strings.Contains(string(w), "unicode-range") {
			continue
		}
		// U+0080 stopped being an identifier code point in 2023.
		if strings.Contains(c[0].(string), "\u0080") {
			continue
		}
		compare(t, c[0], jsonValues(ParseValues(c[0].(string))), c[1])
	}
}

func jsonItems(items []Item) []any {
	out := []any{}
	for _, it := range items {
		if it.Decl != nil {
			out = append(out, jsonDecl(it.Decl))
		} else {
			out = append(out, jsonRule(it.Rule))
		}
	}
	return out
}

func jsonRules(rules []*Rule) []any {
	out := []any{}
	for _, r := range rules {
		out = append(out, jsonRule(r))
	}
	return out
}

func TestJSONBlocks(t *testing.T) {
	for _, c := range jsonCases(t, "blocks_contents.json") {
		compare(t, c[0], jsonItems(ParseBlockContents(c[0].(string))), c[1])
	}
}

func TestJSONStylesheet(t *testing.T) {
	for _, c := range jsonCases(t, "stylesheet.json") {
		compare(t, c[0], jsonRules(ParseStylesheet(c[0].(string))), c[1])
	}
	for _, c := range jsonCases(t, "stylesheet_bytes.json") {
		in := c[0].(map[string]any)
		var data []byte
		for _, r := range in["css_bytes"].(string) {
			data = append(data, byte(r))
		}
		str := func(k string) string { s, _ := in[k].(string); return s }
		src := Decode(data, str("protocol_encoding"), str("environment_encoding"), nil)
		compare(t, in, jsonRules(ParseStylesheet(src)), dropCharset(c[1].([]any)[0]))
	}
}

func dropCharset(v any) any {
	out := []any{}
	for _, r := range v.([]any) {
		if l := r.([]any); l[0] != "at-rule" || Lower(l[1].(string)) != "charset" {
			out = append(out, r)
		}
	}
	return out
}

func TestJSONSingle(t *testing.T) {
	isError := func(v any) bool { l, ok := v.([]any); return ok && l[0] == "error" }
	for _, c := range jsonCases(t, "one_declaration.json") {
		// A lone declaration may not contain a semicolon in the old tests.
		if strings.Contains(c[0].(string), ";") {
			continue
		}
		d, err := ParseDeclaration(c[0].(string))
		if isError(c[1]) != (err != nil) {
			t.Errorf("%q: %v want %v", c[0], err, c[1])
		} else if err == nil {
			compare(t, c[0], jsonDecl(d), c[1])
		}
	}
	for _, c := range jsonCases(t, "one_rule.json") {
		r, err := ParseRule(c[0].(string))
		if isError(c[1]) != (err != nil) {
			t.Errorf("%q: %v want %v", c[0], err, c[1])
		} else if err == nil {
			compare(t, c[0], jsonRule(r), c[1])
		}
	}
	for _, c := range jsonCases(t, "one_component_value.json") {
		v, err := ParseValue(c[0].(string))
		if l, ok := c[1].([]any); ok && l[0] == "error" && (l[1] == "empty" || l[1] == "extra-input") {
			if err == nil {
				t.Errorf("%q parsed", c[0])
			}
		} else if err != nil {
			t.Errorf("%q: %v", c[0], err)
		} else {
			compare(t, c[0], jsonValues([]Value{v}), []any{c[1]})
		}
	}
	for _, c := range jsonCases(t, "An+B.json") {
		n, ok := ParseAnB(ParseValues(c[0].(string)))
		w, valid := c[1].([]any)
		if ok != valid || ok && (float64(n.A) != w[0] || float64(n.B) != w[1]) {
			t.Errorf("%q got %v %v want %v", c[0], n, ok, c[1])
		}
	}
}

func TestDeclarations(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a: b; c: d !important", "a=b;c=d!"},
		{"--X:  a  B /* c */ ;", "--X=a  B"},
		{"--x:{a:b};--y: a {b} c", "--x={a:b};--y=a {b} c"},
		{"--x:", "--x="},
		{"a:hover{b:c} d:e", "[a:hover b=c];d=e"},
		{"a: x {y}; d:e", "[a: x y];d=e"},
		{"--a:hover { b:c } d:e", "--a=hover { b:c } d:e"},
		{"color: red; & b { x: y } z: w", "color=red;[& b x=y];z=w"},
		{"a:b}c:d", "a=b;c=d"},
		{`a:"x`, `a="x"`},
		{"a:f(1, [2", "a=f(1, [2])"},
		{"COLOR:Red", "color=Red"},
		{"color red; a:b", "a=b"},
	} {
		if got := dump(ParseBlockContents(c.in)); got != c.want {
			t.Errorf("%q got %q want %q", c.in, got, c.want)
		}
	}
}

func dump(items []Item) string {
	var parts []string
	for _, it := range items {
		if d := it.Decl; d != nil {
			s := d.Name + "=" + d.Text
			if d.Important {
				s += "!"
			}
			parts = append(parts, s)
			continue
		}
		inner := dump(it.Rule.Block)
		if inner == "" {
			inner = it.Rule.BlockText
		}
		parts = append(parts, "["+it.Rule.PreludeText+" "+inner+"]")
	}
	return strings.Join(parts, ";")
}

func TestSerialize(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"-", "\\-"}, {"0a", "\\30 a"}, {"-0a", "-\\30 a"}, {"a b", "a\\ b"}, {"--a", "--a"}, {"é", "é"}, {"\x01", "\\1 "}} {
		if got := SerializeIdent(c[0]); got != c[1] {
			t.Errorf("ident %q got %q want %q", c[0], got, c[1])
		}
	}
	if got := SerializeString("a\"\\\n"); got != `"a\"\\\a "` {
		t.Error(got)
	}
	for n, want := range map[float64]string{0: "0", 1.5: "1.5", 1.0 / 3: "0.333333", -1e-9: "0", 1e20: "100000000000000000000", -2: "-2"} {
		if got := FormatNumber(n); got != want {
			t.Errorf("%v got %s want %s", n, got, want)
		}
	}
	// Pairs from css/css-syntax/serialize-consecutive-tokens.html.
	pairs := map[string]string{"foo": "bar bar() url(bar) - 123 123% 123em --> ()", "@foo": "bar bar() url(bar) - 123 123% 123em -->", "#foo": "bar - 123 -->", "123foo": "bar - 1 -->", "#": "bar - 1", "-": "bar - 1", "123": "bar bar() 1 1% 1em %", "@": "bar bar() url(bar) -", ".": "1 1% 1em", "+": "1", "/": "*"}
	for a, list := range pairs {
		for _, b := range strings.Fields(list) {
			va, vb := ParseValues(a), ParseValues(b)
			if got := Serialize(append(va, vb...)); got != a+"/**/"+b {
				t.Errorf("%q %q got %q", a, b, got)
			}
		}
	}
}

func TestDeepNesting(t *testing.T) {
	for _, open := range []string{"(", "[", "{", "f(", "a{", "a:b{", "@a{", "a{b:"} {
		src := strings.Repeat(open, 200000)
		Serialize(ParseValues(src))
		ParseStylesheet(src)
		ParseBlockContents(src)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"a{b:c}", "@media x{a{b:url( x )}}", `a{b:"\`, "--a:{", "<!-- a{}-->", "a:b;c{d:e;&f{}}", "u+1?", "1e3px -.5% \\31 x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		vals := ParseValues(s)
		out := Serialize(vals)
		if again := Serialize(ParseValues(out)); again != out {
			t.Errorf("%q serialized to %q then %q", s, out, again)
		}
		ParseStylesheet(s)
		ParseBlockContents(s)
		if n, ok := ParseAnB(vals); ok {
			if m, ok := ParseAnB(ParseValues(n.String())); !ok || m != n {
				t.Errorf("%q: %v did not round trip", s, n)
			}
		}
	})
}
