package main

import (
	"errors"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestRealm(t *testing.T) {
	var printed string
	realm, err := (&engine{}).NewRealm(func(s string) { printed += s })
	if err != nil {
		t.Fatal(err)
	}
	err = realm.Run("t.js", `
		Promise.resolve().then(() => print("done"));
		$262.evalScript("var x = 1");
		var b = new ArrayBuffer(4); $262.detachArrayBuffer(b);
		if ($262.global.x !== 1 || b.byteLength !== 0) throw new Error("host");
	`)
	if err != nil || printed != "done" {
		t.Fatalf("err %v, printed %q", err, printed)
	}
	for source, want := range map[string]conformance.JSError{
		"var = 1":                    {Phase: conformance.PhaseParse, Type: "SyntaxError"},
		"throw new RangeError('x')":  {Phase: conformance.PhaseRuntime, Type: "RangeError"},
		"$262.evalScript('var = 1')": {Phase: conformance.PhaseRuntime, Type: "SyntaxError"},
		"(function f() { f() })()":   {},
		"class E {}; throw new E()":  {Phase: conformance.PhaseRuntime, Type: "E"},
		"throw 1":                    {Phase: conformance.PhaseRuntime},
	} {
		err := realm.Run("t.js", source)
		var js *conformance.JSError
		if want == (conformance.JSError{}) {
			if err == nil {
				t.Errorf("%s: no error", source)
			}
		} else if !errors.As(err, &js) || js.Phase != want.Phase || js.Type != want.Type {
			t.Errorf("%s: got %v", source, err)
		}
	}
	timer := time.AfterFunc(50*time.Millisecond, realm.Interrupt)
	defer timer.Stop()
	if err := realm.Run("t.js", "for (;;) {}"); err == nil {
		t.Error("not interrupted")
	}
}
