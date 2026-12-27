package main

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/conformance"
)

func newRealm(t *testing.T, printed *[]string, modules map[string]string) conformance.JSRealm {
	t.Helper()
	realm, err := engine{}.NewRealm(conformance.JSHost{
		Print: func(s string) { *printed = append(*printed, s) },
		Load: func(name string) (string, error) {
			if s, ok := modules[name]; ok {
				return s, nil
			}
			return "", errors.New("no such module")
		},
		CanBlock: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(realm.Close)
	return realm
}

func TestHost(t *testing.T) {
	var printed []string
	realm := newRealm(t, &printed, map[string]string{"test/d.js": "export default 'dynamic'"})
	err := realm.Run("test/t.js", `
		function check(ok, what) { if (!ok) throw new Error(what) }
		Promise.resolve().then(() => print("job"));
		import("./d.js").then(m => print(m.default));
		$262.evalScript("var x = 1");
		check($262.global.x === 1, "evalScript");
		var other = $262.createRealm();
		other.evalScript("var y = 2");
		check(other.global.y === 2 && globalThis.y === undefined, "createRealm");
		check(other.global.Array !== Array, "distinct intrinsics");
		var b = new ArrayBuffer(4); $262.detachArrayBuffer(b);
		check(b.byteLength === 0, "detach");
		check(typeof $262.IsHTMLDDA === "undefined", "IsHTMLDDA");
		$262.gc();
	`)
	if err != nil || !slices.Equal(printed, []string{"job", "dynamic"}) {
		t.Fatalf("err %v, printed %q", err, printed)
	}
}

func TestErrors(t *testing.T) {
	var printed []string
	for source, want := range map[string]conformance.JSError{
		"var = 1":                    {Phase: conformance.PhaseParse, Type: "SyntaxError"},
		"throw new RangeError('x')":  {Phase: conformance.PhaseRuntime, Type: "RangeError"},
		"$262.evalScript('var = 1')": {Phase: conformance.PhaseRuntime, Type: "SyntaxError"},
		"(function f() { f() })()":   {Phase: conformance.PhaseRuntime, Type: "InternalError"},
		"class E {}; throw new E()":  {Phase: conformance.PhaseRuntime, Type: "E"},
		"throw 1":                    {Phase: conformance.PhaseRuntime},
		"let a = []; for (;;) a.push('x'.repeat(1 << 20) + a.length)": {Phase: conformance.PhaseRuntime, Type: "InternalError"},
	} {
		err := newRealm(t, &printed, nil).Run("t.js", source)
		var js *conformance.JSError
		if !errors.As(err, &js) || js.Phase != want.Phase || js.Type != want.Type {
			t.Errorf("%s: got %v", source, err)
		}
	}
}

func TestModules(t *testing.T) {
	var printed []string
	modules := map[string]string{
		"test/dep.js":    "export const a = 1",
		"test/data.json": `{"b": 2}`,
		"test/bad.js":    "var = 1",
	}
	realm := newRealm(t, &printed, modules)
	err := realm.RunModule("test/main.js", `
		import {a} from "./dep.js";
		import data from "./data.json" with {type: "json"};
		await null;
		print(a + data.b);
	`)
	if err != nil || !slices.Equal(printed, []string{"3"}) {
		t.Fatalf("err %v, printed %q", err, printed)
	}
	for source, phase := range map[string]string{
		"var = 1":                                      conformance.PhaseParse,
		`import "./bad.js"`:                            conformance.PhaseResolution,
		`import {nope} from "./dep.js"`:                conformance.PhaseResolution,
		`import "./missing.js"`:                        conformance.PhaseResolution,
		`throw new TypeError()`:                        conformance.PhaseRuntime,
		`await new Promise(() => {})`:                  conformance.PhaseRuntime,
		`import d from "./dep.js" with {type: "nope"}`: conformance.PhaseParse,
	} {
		err := newRealm(t, &printed, modules).RunModule("test/main.js", source)
		var js *conformance.JSError
		if !errors.As(err, &js) || js.Phase != phase {
			t.Errorf("%s: got %v, want phase %s", source, err, phase)
		}
	}
}

func TestAgents(t *testing.T) {
	var printed []string
	realm := newRealm(t, &printed, nil)
	err := realm.Run("t.js", `
		const i32 = new Int32Array(new SharedArrayBuffer(16));
		for (let n = 0; n < 2; n++) {
			$262.agent.start(`+"`"+`
				$262.agent.receiveBroadcast(function (sab, num) {
					const a = new Int32Array(sab);
					Atomics.add(a, 1, 1);
					const woke = Atomics.wait(a, 0, 0);
					$262.agent.report(woke + " " + num);
					$262.agent.leaving();
				});
			`+"`"+`);
		}
		$262.agent.broadcast(i32.buffer, 7);
		while (Atomics.load(i32, 1) < 2) $262.agent.sleep(1);
		let woken = 0;
		while (woken < 2) { woken += Atomics.notify(i32, 0); $262.agent.sleep(1); }
		for (let got = 0; got < 2; ) {
			const r = $262.agent.getReport();
			if (r === null) { $262.agent.sleep(1); continue; }
			print(r); got++;
		}
	`)
	if err != nil || !slices.Equal(printed, []string{"ok 7", "ok 7"}) {
		t.Fatalf("err %v, printed %q", err, printed)
	}
}

func TestInterrupt(t *testing.T) {
	var printed []string
	for _, source := range []string{
		"for (;;) {}",
		"$262.agent.start('for (;;) {}'); $262.agent.broadcast(new SharedArrayBuffer(4)); for (;;) {}",
		"for (;;) { try { $262.agent.sleep(5) } catch {} }",
	} {
		realm := newRealm(t, &printed, nil)
		timer := time.AfterFunc(50*time.Millisecond, realm.Interrupt)
		if err := realm.Run("t.js", source); err == nil {
			t.Errorf("%s: not interrupted", source)
		}
		timer.Stop()
	}
}
