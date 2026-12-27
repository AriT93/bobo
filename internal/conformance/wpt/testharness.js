// The part of WPT's testharness.js that the WebAssembly tests use.
(global => {
	"use strict"
	const tests = []
	const fail = (message, note) => { throw new Error(note ? `${note}: ${message}` : message) }
	const show = v => {
		try {
			return typeof v === "string" ? JSON.stringify(v) : Object.is(v, -0) ? "-0" : Array.isArray(v) ? `[${v.map(show)}]` : String(v)
		} catch {
			return Object.prototype.toString.call(v)
		}
	}
	const check = (ok, message, note) => { if (!ok) fail(message(), note) }
	const throwsJS = (type, e, note) => {
		check(Object(e) === e && e.constructor === type && e.name === type.name, () => `threw ${show(e)} and not a ${type.name}`, note)
	}
	const throws = (f, note) => {
		try {
			f()
		} catch (e) {
			return e
		}
		fail("did not throw", note)
	}
	const reason = (p, note) => Promise.resolve(p).then(() => fail("was not rejected", note), e => e)
	class Test {
		cleanups = []
		constructor(name) { this.name = name }
		add_cleanup(f) { this.cleanups.push(f) }
		unreached_func(note) { return () => fail("reached unreachable code", note) }
		step_func(f) { return (...args) => f.apply(this, args) }
		end(error) {
			for (const f of this.cleanups) f()
			this.result = error === undefined ? "" : String(error?.message ?? error) || "failed"
		}
	}
	let last = Promise.resolve()
	const start = name => {
		const t = new Test(String(name))
		tests.push(t)
		return t
	}
	Object.assign(global, {
		self: global,
		setup(f) { if (typeof f === "function") f() },
		done() {},
		format_value: show,
		test(f, name) {
			const t = start(name)
			try {
				f.call(t, t)
				t.end()
			} catch (e) {
				t.end(e ?? "threw nothing")
			}
		},
		promise_test(f, name) {
			const t = start(name)
			last = last.then(() => f.call(t, t)).then(() => t.end(), e => t.end(e ?? "rejected"))
		},
		assert_true: (v, note) => check(v === true, () => `${show(v)} is not true`, note),
		assert_false: (v, note) => check(v === false, () => `${show(v)} is not false`, note),
		assert_equals: (a, b, note) => check(Object.is(a, b), () => `${show(a)} is not ${show(b)}`, note),
		assert_not_equals: (a, b, note) => check(!Object.is(a, b), () => `got ${show(a)}`, note),
		assert_array_equals(a, b, note) {
			check(a.length === b.length, () => `length ${a.length} is not ${b.length}`, note)
			for (let i = 0; i < a.length; i++) check(Object.is(a[i], b[i]), () => `item ${i}: ${show(a[i])} is not ${show(b[i])}`, note)
		},
		assert_class_string: (o, name, note) => check(Object.prototype.toString.call(o) === `[object ${name}]`, () => `not a ${name}`, note),
		assert_own_property: (o, key, note) => check(Object.hasOwn(o, key), () => `no own ${show(key)}`, note),
		assert_not_own_property: (o, key, note) => check(!Object.hasOwn(o, key), () => `own ${show(key)}`, note),
		assert_implements: (v, note) => check(v, () => "not implemented", note),
		assert_unreached: note => fail("reached unreachable code", note),
		assert_throws_js: (type, f, note) => throwsJS(type, throws(f, note), note),
		assert_throws_exactly: (v, f, note) => global.assert_equals(throws(f, note), v, note),
		promise_rejects_js: (t, type, p, note) => reason(p, note).then(e => throwsJS(type, e, note)),
		promise_rejects_exactly: (t, v, p, note) => reason(p, note).then(e => global.assert_equals(e, v, note)),
	})
	return () => JSON.stringify(tests.map(t => [t.name, t.result ?? "did not end"]))
})(globalThis)
