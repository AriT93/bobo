// WindowProxy: what stands for the window of a frame while documents come and go.
// Where the document is in this process it is a way to the global object. For
// another one it has what HTML lets any origin use, and the host decides about
// each of those.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Map} = P
	const {defineProperty} = Object
	const refuse = () => { throw new DOMException("the window is of another origin", "SecurityError") }
	const quiet = new Set(["then", Symbol.toStringTag, Symbol.hasInstance, Symbol.isConcatSpreadable])

	// restricted makes an object that has a few properties and refuses the rest.
	const restricted = (own, extra = () => undefined, names = () => []) => {
		const find = key => {
			if (Object.hasOwn(own, key)) return own[key]
			const e = extra(key)
			if (e) return e
			if (quiet.has(key)) return {value: undefined, writable: false}
		}
		return {
			get(t, key) {
				const d = find(key)
				if (!d) refuse()
				if (d.get) return d.get()
				if ("value" in d) return d.value
				refuse()
			},
			set(t, key, v) {
				const d = find(key)
				if (!d?.set) refuse()
				d.set(v)
				return true
			},
			has(t, key) { return find(key) !== undefined || refuse() },
			getOwnPropertyDescriptor(t, key) {
				const d = find(key)
				if (!d) refuse()
				return "value" in d ? {value: d.value, writable: false, enumerable: false, configurable: true}
					: {get: d.get, set: d.set, enumerable: false, configurable: true}
			},
			ownKeys: () => [...names(), ...Object.keys(own), ...quiet],
			defineProperty: refuse, deleteProperty: refuse,
			getPrototypeOf: () => null, setPrototypeOf: (t, v) => v === null, preventExtensions: () => false,
		}
	}

	const location = id => {
		const go = function(v) { n.go(id, `${v}`, false) }
		const replace = function replace(url) {
			if (arguments.length === 0) throw new TypeError("replace needs a URL")
			n.go(id, `${url}`, true)
		}
		return new Proxy({}, restricted({href: {set: go}, replace: {value: replace}}))
	}

	const proxy = id => {
		let place
		const at = i => n.info(id)[i]
		const method = (name, f) => ({value: defineProperty(f, "name", {value: name})})
		const own = {
			window: {get: () => p}, self: {get: () => p}, frames: {get: () => p},
			location: {get: () => place ??= location(id), set: v => n.go(id, `${v}`, false)},
			closed: {get: () => at(0)}, length: {get: () => n.info(id).length - 4},
			parent: {get: () => at(1)}, top: {get: () => at(2)}, opener: {get: () => at(3)},
			close: method("close", () => n.closeWindow(id)), focus: method("focus", () => {}), blur: method("blur", () => {}),
			postMessage: method("postMessage", function(value, options, transfer) {
				if (arguments.length === 0) throw new TypeError("postMessage needs a message")
				load("messaging").send(id, value, options, transfer)
			}),
		}
		defineProperty(own.postMessage.value, "length", {value: 1})
		const child = key => {
			if (typeof key !== "string" || !/^(0|[1-9][0-9]{0,8})$/.test(key)) return
			const w = n.info(id)[4 + +key]
			if (w) return {value: w}
		}
		const far = restricted(own, child, () => Array.from({length: n.info(id).length - 4}, (_, i) => `${i}`))
		const loose = d => d && {...d, configurable: true}
		const near = {
			get: (t, key, g) => Reflect.get(g, key),
			set: (t, key, v, r, g) => Reflect.set(g, key, v),
			has: (t, key, g) => Reflect.has(g, key),
			getOwnPropertyDescriptor: (t, key, g) => loose(Reflect.getOwnPropertyDescriptor(g, key)),
			ownKeys: (t, g) => Reflect.ownKeys(g),
			defineProperty(t, key, d, g) { return Reflect.defineProperty(g, key, d) },
			deleteProperty: (t, key, g) => Reflect.deleteProperty(g, key),
			getPrototypeOf: (t, g) => Reflect.getPrototypeOf(g),
			setPrototypeOf: (t, v, g) => v === Reflect.getPrototypeOf(g),
			preventExtensions: () => false,
		}
		const handler = {__proto__: null}
		for (const trap of Object.keys(near)) handler[trap] = (...args) => {
			const g = n.inner(id)
			if (!g) return far[trap](...args)
			if (trap === "get") return Reflect.get(g, args[1])
			return near[trap](...args.slice(0, near[trap].length - 1), g)
		}
		const p = new Proxy({}, handler)
		return p
	}
	return {globals: {}, proxy}
})
