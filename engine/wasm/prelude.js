(() => {
	"use strict"
	const {apply, construct, defineProperty, setPrototypeOf} = Reflect, {freeze} = Object, {iterator} = Symbol, E = Error, T = TypeError
	const make = name => {
		const C = {
			[name]: function (message, options) {
				const args = message === undefined ? [] : [message]
				if (options !== undefined) args[0] = message, args[1] = options
				return construct(E, args, new.target ?? C)
			},
		}[name]
		const hidden = (o, key, value, writable) => defineProperty(o, key, {value, writable, configurable: writable, enumerable: false})
		defineProperty(C, "length", {value: 1})
		setPrototypeOf(C, E)
		hidden(C, "prototype", {__proto__: E.prototype}, false)
		hidden(C.prototype, "constructor", C, true)
		hidden(C.prototype, "name", name, true)
		hidden(C.prototype, "message", "", true)
		return C
	}
	return {
		CompileError: make("CompileError"),
		LinkError: make("LinkError"),
		RuntimeError: make("RuntimeError"),
		freeze: o => freeze(o),
		// QuickJS reads the value of the last result when it spreads an iterable,
		// which the standard does not.
		list: o => {
			const it = apply(o[iterator], o, []), next = it.next, out = []
			for (let n = 0; ; n++) {
				const r = apply(next, it, [])
				if (typeof r !== "function" && (typeof r !== "object" || r === null)) throw new T("the result of next is not an object")
				if (r.done) return out
				defineProperty(out, n, {__proto__: null, value: r.value, writable: true, enumerable: true, configurable: true})
			}
		},
	}
})()
