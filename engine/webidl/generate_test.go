package webidl

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

//go:generate go run ./webidlgen -package binding -o testdata/zoo/binding/binding.go -types github.com/AriT93/bobo/engine/webidl/testdata/zoo/api -types-o testdata/zoo/api/api.go testdata/zoo/zoo.idl

// TestCurrent checks that the generated files are those of go generate.
func TestCurrent(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/zoo/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	}
	src := string(read("zoo.idl"))
	for range 5 { // also in the same order each time
		defs, err := Parse("zoo.idl", src)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Generate(defs, Config{Package: "binding", Types: "github.com/AriT93/bobo/engine/webidl/testdata/zoo/api"})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Types, read("api/api.go")) || !bytes.Equal(out.Bindings, read("binding/binding.go")) {
			t.Fatal("run go generate ./engine/webidl")
		}
	}
}

func TestUnsupported(t *testing.T) {
	const e = "[Exposed=*] "
	for src, want := range map[string]string{
		"interface A {};": "needs [Exposed]",
		e + "interface A {}; " + e + "interface A {};":                                                                    "already defined",
		e + "interface Uint8Array {};":                                                                                    "already defined",
		e + "interface A : B {};":                                                                                         "no interface B",
		e + "interface A : B {}; " + e + "interface B : A {};":                                                            "inherits from itself",
		"partial interface A {};":                                                                                         "no interface A",
		"[Exposed=*] interface A {}; A includes M;":                                                                       "no mixin M",
		"[Exposed=*, SecureContext] interface A {};":                                                                      "[SecureContext] is not supported",
		"[Exposed=*, LegacyFactoryFunction=B()] interface A {};":                                                          "[LegacyFactoryFunction] is not supported",
		e + "interface A { [Foo] attribute long x; };":                                                                    "[Foo] is not supported",
		e + "interface A { undefined f([Foo] long x); };":                                                                 "[Foo] is not supported",
		"namespace N {};":                                                                                                 "namespaces",
		e + "interface A { async_iterable<long>; };":                                                                      "async iterables",
		e + "interface A { inherit attribute long x; };":                                                                  "inherited attributes",
		e + "interface A { attribute Foo x; };":                                                                           "unknown type Foo",
		e + "interface A { attribute bigint x; };":                                                                        "bigint is not supported",
		e + "interface A { attribute symbol x; };":                                                                        "symbol is not supported",
		e + "interface A { attribute ObservableArray<long> x; };":                                                         "ObservableArray is not supported",
		e + "interface A { attribute sequence<long> x; };":                                                                "cannot have this type",
		e + "interface A { attribute any? x; };":                                                                          "any cannot be nullable",
		e + "interface A { [Clamp] attribute DOMString x; };":                                                             "[Clamp] does not fit",
		e + "interface A { [SameObject] attribute A x; };":                                                                "must be readonly",
		e + "interface A { [PutForwards=y] readonly attribute A x; };":                                                    "unknown attribute",
		e + "interface A { attribute long x; attribute long x; };":                                                        "declared twice",
		e + "interface A { attribute long x; undefined setX(long y); };":                                                  "needed twice",
		e + "interface A { undefined f(long a); undefined f(double b); };":                                                "cannot be told apart",
		e + "interface A { undefined f(long a); undefined f(optional DOMString b); undefined f(); };":                     "cannot be told apart",
		e + "interface A { undefined f((long or double) a); };":                                                           "cannot be told apart",
		e + "interface A { undefined f((A? or DOMString?) a); };":                                                         "only one member",
		e + "interface A { undefined f((any or long) a); };":                                                              "cannot contain any",
		e + "interface A { undefined f(optional octet x = 256); };":                                                       "256 is not a value",
		e + "interface A { const long X = 1.5; };":                                                                        "1.5 is not a value",
		e + "interface A { iterable<long>; };":                                                                            "indexed getter",
		e + "interface A { getter long (unsigned long i); };":                                                             "length",
		e + "interface A { setter undefined (DOMString n, long v); };":                                                    "needs a getter",
		e + "interface A { getter long (long i); };":                                                                      "not supported",
		e + "interface A { maplike<long, long>; undefined get(); };":                                                      "cannot have a member get",
		e + "interface A { maplike<long, long>; setlike<long>; };":                                                        "already maplike",
		"[Exposed=*, Global=A] interface A { readonly attribute unsigned long length; getter any (unsigned long i); };":   "is global",
		"dictionary D { long a; }; dictionary E : D { long a; };":                                                         "appears twice",
		`enum E { "a" }; dictionary D { E e = "b"; };`:                                                                    "b is not a value",
		`enum E { "a-b", "a b" };`:                                                                                        "Go name EAB",
		"typedef sequence<T> T; dictionary D { T t; };":                                                                   "refers to itself",
		"typedef (T or T) T; dictionary D { T t; };":                                                                      "refers to itself",
		"dictionary D {}; " + e + "interface A { undefined f(optional D d); };":                                           "default, such as {}",
		"dictionary D { D d; };":                                                                                          "contains itself",
		"dictionary D { sequence<record<DOMString, (E or long)>> d; }; dictionary E { sequence<D>? d; };":                 "contains itself",
		"dictionary D { sequence<E> d; }; dictionary E : D {};":                                                           "contains itself",
		"dictionary D : E {}; dictionary E { sequence<D> d; };":                                                           "contains itself",
		"dictionary D { Promise<D> d; };":                                                                                 "",
		"dictionary D { E? e; }; dictionary E {};":                                                                        "nullable dictionary",
		"dictionary D {}; " + e + "interface A { undefined f(D d); };":                                                    "default, such as {}",
		"dictionary D {}; " + e + "interface A { undefined f((D or long) d, optional long x); };":                         "default, such as {}",
		"dictionary D {}; " + e + "interface A { undefined f(D d, long x); undefined g(optional (D or long) d = 1); };":   "",
		"dictionary D { required long x; }; " + e + "interface A { undefined f(D d); undefined g(optional D d); };":       "",
		e + "interface A { undefined f(long a, A b); undefined f(optional long a, optional boolean b); };":                "argument 1 must be the same",
		e + "interface A { undefined f(long a, A b); undefined f(double a, boolean b); };":                                "argument 1 must be the same",
		e + "interface A { undefined f(long a); undefined f(boolean a); undefined f(A a); undefined f(optional A? a); };": "cannot be told apart",
		e + "interface A { undefined f(); }; partial interface A { undefined f(long a); };":                               "in one definition",
		e + "interface A { undefined f(); }; interface mixin M { undefined f(long a); }; A includes M;":                   "in one definition",
		e + "interface A {}; partial interface A { constructor(); };":                                                     "main definition",
		e + "interface A { undefined f(optional (undefined or long) x = undefined); };":                                   "",
		"callback interface C { undefined f(); undefined g(); };":                                                         "exactly one operation",
		"callback interface C { const long X = 1; undefined f(); };":                                                      "needs [Exposed]",
	} {
		defs, err := Parse("t", src)
		if err == nil {
			_, err = Generate(defs, Config{Package: "x", Types: "example.org/api"})
		}
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "t:1: ")) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}
