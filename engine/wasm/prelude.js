(() => {
	"use strict"
	const {construct, defineProperty, setPrototypeOf} = Reflect, {freeze} = Object, E = Error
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
		list: o => [...o],
	}
})()
