package webidl

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	defs, err := Parse("t", `
// comment
[Exposed=(Window,Worker), LegacyFactoryFunction=Image(optional unsigned long w)]
interface A : B { /* two
lines */
  const unsigned long long BIG = 0xFFFFFFFF;
  constructor(optional A? _interface = null, (DOMString or sequence<long?>)... rest);
  [SameObject] readonly attribute FrozenArray<A> attribute;
  static undefined f(optional double x = -1.5e-3);
  getter any (unsigned long i);
  readonly maplike<DOMString, record<USVString, unrestricted float>>;
};
A includes M;
enum E { "", "a b", };
callback C = Promise<undefined> ([Clamp] octet x);
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 4 || defs[0].Parent != "B" || len(defs[0].Members) != 6 {
		t.Fatalf("%+v", defs)
	}
	m := defs[0].Members
	if m[0].Pos.Line != 6 || m[0].Type.Name != "unsigned long long" || m[1].Args[0].Name != "interface" ||
		!m[1].Args[1].Variadic || m[2].Name != "attribute" || m[3].Args[0].Default.Text != "-1.5e-3" ||
		m[4].Special != "getter" || m[5].Key.Name != "DOMString" || len(defs[2].Values) != 2 {
		t.Errorf("wrong tree: %+v", m)
	}
}

func TestParseErrors(t *testing.T) {
	for src, want := range map[string]string{
		"interface A {}":                                          `t:1: expected ";"`,
		"\ninterface { };":                                        `t:2: expected a name, got "{"`,
		"interface A { attribute any; };":                         "expected a name",
		"interface A { undefined (); };":                          "no name",
		"interface A { undefined f(optional any a, any b); };":    "argument b",
		"interface A { undefined f(any... a, any b); };":          "argument b",
		"interface A { maplike<any>; };":                          "two types",
		"enum E { };":                                             "no values",
		`enum E { "a" "b" };`:                                     `expected ","`,
		"partial enum E { \"a\" };":                               "cannot be partial",
		"typedef (long) X;":                                       "two types",
		"typedef unsigned double X;":                              "integer type",
		"/* x":                                                    "does not end",
		"interface A { const long X = 08x; };":                    "bad number",
		"interface A { readonly undefined f(); };":                "expected an attribute",
		"callback constructor X = any ();":                        "not supported",
		"typedef " + strings.Repeat("sequence<", 1000) + "any X;": "too deeply",
		"dictionary D { required long x = 1; };":                  "default",
		"é":                                                       "unexpected character",
	} {
		_, err := Parse("t", src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.60s: got %v, want %s", src, err, want)
		}
	}
}

// FuzzGenerate checks that nothing panics and that what is accepted gives
// valid Go syntax, which Generate checks itself.
func FuzzGenerate(f *testing.F) {
	if b, err := os.ReadFile("testdata/zoo/zoo.idl"); err == nil {
		f.Add(string(b))
	}
	for _, s := range []string{
		"[Exposed=*] interface A : A {};", "interface mixin M {}; [Exposed=*] interface A {}; A includes M;",
		"typedef T T;", "typedef sequence<T> T;", "dictionary D { D d; };", `enum E { "", "-", "a-b" };`,
		"[Exposed=*] interface A { getter any (DOMString n); iterable<long, any>; undefined f(long a); undefined f(A a); };",
		"callback interface C { const short X = -0x1; any f((long or C) x); };",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		defer time.AfterFunc(5*time.Second, func() { panic("no end: " + src) }).Stop()
		defs, err := Parse("t", src)
		if err != nil {
			return
		}
		_, err = Generate(defs, Config{Package: "x", Types: "example.org/api"})
		if err != nil && strings.Contains(err.Error(), "generated code") {
			t.Error(err)
		}
	})
}
