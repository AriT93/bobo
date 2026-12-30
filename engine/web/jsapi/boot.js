// Names the globals of the modules and loads a module when one of them is used.
// A module is a function of (natives, load, P) that returns what it shares with
// the others, with its globals in "globals". P has what a page may replace.
(n => {
	"use strict"
	const g = globalThis
	const worker = n.worker()
	const {defineProperty, setPrototypeOf, keys, prototype: anyObject} = Object
	const {isArray, prototype: anyArray} = Array
	const {parse, stringify} = JSON
	const {get, set, has, delete: remove} = WeakMap.prototype
	// PrivateMap is a WeakMap whose methods a page cannot replace. The modules
	// keep the state of their objects in them, such as the bytes of keys.
	const PrivateMap = function () {
		const m = new Weak()
		for (let i = 0; i < own.length; i++) defineProperty(m, own[i][0], {__proto__: null, value: own[i][1]})
		return m
	}
	const Weak = WeakMap, own = [["get", get], ["set", set], ["has", has], ["delete", remove]]
	const P = {
		Promise, TypeError, RangeError, Error, DOMException, Uint8Array, ArrayBuffer, Map, Set, WeakMap: PrivateMap, Symbol, JSON: {parse, stringify},
		Event, EventTarget, AbortSignal, AbortController, URL, URLSearchParams, ErrorEvent, MessageEvent,
		setTimeout: g.setTimeout.bind(g), clearTimeout: g.clearTimeout.bind(g), microtask: g.queueMicrotask.bind(g),
		add: EventTarget.prototype.addEventListener, remove: EventTarget.prototype.removeEventListener,
	}
	// pack writes what the modules send to the host as JSON. A page may give all
	// objects a toJSON, as old libraries do, which must not change it.
	P.pack = v => "toJSON" in anyObject || "toJSON" in anyArray ? packed(v) : stringify(v)
	const packed = v => {
		if (typeof v !== "object" || v === null) return stringify(v)
		let out = ""
		if (isArray(v)) {
			for (let i = 0; i < v.length; i++) out += (i ? "," : "") + (packed(v[i]) ?? "null")
			return "[" + out + "]"
		}
		for (const k of keys(v)) {
			const x = packed(v[k])
			if (x !== undefined) out += (out ? "," : "") + stringify(k) + ":" + x
		}
		return "{" + out + "}"
	}
	// bare takes the prototype off an object with secrets: a getter that a page
	// puts on Object.prototype would run for each field that is missing.
	// put sets an index of an array whatever Array.prototype has.
	P.put = (o, k, value) => defineProperty(o, k, {__proto__: null, value, writable: true, enumerable: true, configurable: true})
	P.bare = o => setPrototypeOf(o, null)
	// finish gives a class what Web IDL says about an interface.
	P.finish = (C, tag = C.name) => {
		defineProperty(C.prototype, Symbol.toStringTag, {value: tag, configurable: true})
		for (const [o, skip] of [[C.prototype, ["constructor"]], [C, ["prototype", "name", "length"]]])
			for (const name of Object.getOwnPropertyNames(o))
				if (!skip.includes(name)) defineProperty(o, name, {enumerable: true})
		return C
	}
	// handlers adds event handler attributes to a class of targets.
	P.handlers = (C, ...names) => {
		for (const name of names) {
			const slots = new PrivateMap()
			defineProperty(C.prototype, "on" + name, {
				enumerable: true, configurable: true,
				get() { return slots.get(this)?.fn ?? null },
				set(fn) {
					let h = slots.get(this)
					if (typeof fn !== "function" && (typeof fn !== "object" || fn === null)) {
						if (h) P.remove.call(this, name, h.listen), slots.delete(this)
						return
					}
					if (!h) {
						h = {listen: e => { if (typeof h.fn === "function" && h.fn.call(e.currentTarget, e) === false) e.preventDefault() }}
						slots.set(this, h)
						P.add.call(this, name, h.listen)
					}
					h.fn = fn
				},
			})
		}
	}
	// of gives the state of an object, and throws for a foreign one.
	P.of = (map, o) => {
		const s = map.get(o)
		if (s === undefined) throw new TypeError("Illegal invocation")
		return s
	}
	const modules = {__proto__: null}
	const load = name => modules[name] ??= n.module(name)(n, load, P)
	const lazy = (target, module, names, enumerable = false) => {
		for (const name of names.split(" ")) {
			const set = (o, value) => defineProperty(o, name, {value, writable: true, enumerable, configurable: true})
			defineProperty(target, name, {
				enumerable, configurable: true,
				get() {
					const value = load(module).globals[name]
					set(target, value)
					return value
				},
				set(value) { set(this ?? target, value) },
			})
		}
	}
	lazy(g, "streams", "ReadableStream ReadableStreamDefaultReader ReadableStreamBYOBReader ReadableStreamDefaultController " +
		"ReadableByteStreamController ReadableStreamBYOBRequest WritableStream WritableStreamDefaultWriter WritableStreamDefaultController " +
		"TransformStream TransformStreamDefaultController ByteLengthQueuingStrategy CountQueuingStrategy")
	lazy(g, "blob", "Blob File FileReader ProgressEvent")
	if (!worker) lazy(g, "blob", "DataTransfer DataTransferItem DataTransferItemList")
	lazy(g, "blob", worker ? "FileReaderSync" : "FileList")
	lazy(URL, "blob", "createObjectURL revokeObjectURL", true)
	lazy(g, "formdata", "FormData")
	if (!worker) lazy(g, "formdata", "FormDataEvent")
	lazy(g, "fetch", "fetch Headers Request Response")
	if (!worker) lazy(Navigator.prototype, "fetch", "sendBeacon", true)
	lazy(g, "xhr", "XMLHttpRequest XMLHttpRequestUpload XMLHttpRequestEventTarget")
	lazy(g, "messaging", "structuredClone MessageChannel MessagePort BroadcastChannel")
	lazy(g, "workers", "Worker")
	lazy(g, worker ? "workers" : "messaging", "postMessage", true)
 lazy(g, "idb", "IDBFactory IDBDatabase IDBTransaction IDBObjectStore IDBIndex IDBCursor IDBCursorWithValue IDBKeyRange IDBRequest IDBOpenDBRequest IDBVersionChangeEvent")
 lazy(g, "idb", "indexedDB", true)
	lazy(g, "perf", "PerformanceEntry PerformanceMark PerformanceMeasure")
	if (!worker) lazy(g, "perf", "IdleDeadline requestIdleCallback cancelIdleCallback")
	lazy(Performance.prototype, "perf", "mark measure clearMarks clearMeasures getEntries getEntriesByType getEntriesByName toJSON", true)
	lazy(g, "crypto", "crypto Crypto")
	// The globals of secure contexts only follow the document.
	load.secure = on => {
		if (on) lazy(g, "crypto", "SubtleCrypto CryptoKey")
		else delete g.SubtleCrypto, delete g.CryptoKey
	}
	load.secure(true)
	lazy(g, "encoding", "TextEncoder TextDecoder TextEncoderStream TextDecoderStream")
	lazy(g, "compression", "CompressionStream DecompressionStream")
	lazy(g, "websocket", "WebSocket CloseEvent")
	lazy(g, "eventsource", "EventSource")
	lazy(g, "intl", "Intl")
	// The toLocale methods of the language do not know of locales by themselves.
	for (const [C, name, kind] of [[Number, "toLocaleString", "Number"], [BigInt, "toLocaleString", "BigInt"],
		[Date, "toLocaleString", "String"], [Date, "toLocaleDateString", "Date"], [Date, "toLocaleTimeString", "Time"]])
		defineProperty(C.prototype, name, {writable: true, configurable: true,
			value: {[name](...args) { return load("intl").locale[kind](this, ...args) }}[name]})
	// Sorting calls localeCompare often, so it is native but for its options.
	defineProperty(String.prototype, "localeCompare", {writable: true, configurable: true,
		value: n.localeCompare((x, that, locales, options) => load("intl").locale.Compare(x, that, locales, options))})
	return load
})
