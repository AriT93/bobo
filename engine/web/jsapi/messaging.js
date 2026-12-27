// structuredClone, message channels, broadcast channels within the page and
// postMessage of the window, from the HTML Standard.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Uint8Array, ArrayBuffer, Map, Set, WeakMap, EventTarget, URL, of} = P
	const ports = new WeakMap, channels = new WeakMap, broadcasts = new WeakMap, named = new Map
	const blob = load("blob")
	const {defineProperty, getOwnPropertyDescriptor, getPrototypeOf} = Object
	const getter = (o, name) => getOwnPropertyDescriptor(o, name).get
	const tagOf = Object.prototype.toString
	const bufferLength = getter(ArrayBuffer.prototype, "byteLength")
	const domName = getter(DOMException.prototype, "name"), domMessage = getter(DOMException.prototype, "message")
	const TypedArray = getPrototypeOf(Uint8Array.prototype)
	const typedName = getter(TypedArray, Symbol.toStringTag)
	const sizes = {Map: getter(Map.prototype, "size"), Set: getter(Set.prototype, "size")}
	const errors = {Error, EvalError, RangeError, ReferenceError, SyntaxError, TypeError, URIError}
	const refuse = what => { throw new DOMException(`${what} cannot be cloned`, "DataCloneError") }
	const brand = (f, v) => { try { f.call(v); return true } catch { return false } }

	// clone copies a value. Objects in transfer move. There is no recursion, so
	// that deep values work.
	const clone = (value, transfer = []) => {
		const memo = new Map, moved = new Set, buffers = [], oldPorts = []
		for (const t of transfer) {
			if (moved.has(t)) refuse("an object that is listed twice")
			moved.add(t)
			if (ports.has(t)) {
				if (ports.get(t).detached) refuse("a detached port")
				oldPorts.push(t)
			} else if (brand(bufferLength, t) && !t.detached) {
				buffers.push(t)
			} else refuse("a value in the transfer list")
		}
		const stack = []
		const copy = v => {
			if (typeof v === "symbol") refuse("a symbol")
			if (typeof v === "function") refuse("a function")
			if (typeof v !== "object" || v === null) return v
			let out = memo.get(v)
			if (out !== undefined) return out
			const tag = tagOf.call(v).slice(8, -1)
			if (Array.isArray(v)) {
				out = new Array(v.length)
				stack.push({from: v, to: out, keys: Object.keys(v), at: 0})
			} else if ((tag === "Map" || tag === "Set") && brand(sizes[tag], v)) {
				out = tag === "Map" ? new Map : new Set
				const items = []
				if (tag === "Map") Map.prototype.forEach.call(v, (x, k) => items.push(k, x))
				else Set.prototype.forEach.call(v, x => items.push(x))
				stack.push({to: out, items, at: 0, pairs: tag === "Map"})
			} else if (ArrayBuffer.isView(v)) {
				const typed = typedName.call(v)
				const buffer = copy(v.buffer)
				const C = typed === undefined ? DataView : globalThis[typed]
				try { out = new C(buffer, v.byteOffset, typed === undefined ? v.byteLength : v.length) }
				catch { refuse("a view that is out of bounds") }
			} else if (tag === "ArrayBuffer" && brand(bufferLength, v)) {
				if (v.detached) refuse("a detached buffer")
				out = ArrayBuffer.prototype.slice.call(v, 0)
			} else if (tag === "Date" && brand(Date.prototype.getTime, v)) out = new Date(Date.prototype.getTime.call(v))
			else if (tag === "RegExp" && brand(getter(RegExp.prototype, "flags"), v)) out = new RegExp(v.source, v.flags)
			else if (tag === "Boolean" && brand(Boolean.prototype.valueOf, v)) out = Object(Boolean.prototype.valueOf.call(v))
			else if (tag === "Number" && brand(Number.prototype.valueOf, v)) out = Object(Number.prototype.valueOf.call(v))
			else if (tag === "String" && brand(String.prototype.valueOf, v)) out = Object(String.prototype.valueOf.call(v))
			else if (tag === "BigInt" && brand(BigInt.prototype.valueOf, v)) out = Object(BigInt.prototype.valueOf.call(v))
			else if (brand(domName, v)) out = new DOMException(domMessage.call(v), domName.call(v))
			else if (blob.isFile(v)) out = blob.file(blob.bytes(v), blob.type(v), v.name, v.lastModified)
			else if (blob.is(v)) out = blob.make(blob.bytes(v), blob.type(v))
			else if (tag === "Error") {
				const C = errors[v.name] ?? errors.Error
				out = new C()
				delete out.stack
				for (const name of ["message", "stack", "cause"]) {
					const d = getOwnPropertyDescriptor(v, name)
					if (!d || !("value" in d)) continue
					const x = name === "cause" ? copy(d.value) : `${d.value}`
					defineProperty(out, name, {value: x, writable: true, configurable: true})
				}
			} else if (ports.has(v)) refuse("a port that is not transferred")
			else if (tag !== "Object" || n.isHost(v)) refuse(`a ${tag}`)
			else {
				out = {}
				stack.push({from: v, to: out, keys: Object.keys(v), at: 0})
			}
			memo.set(v, out)
			return out
		}
		for (const p of oldPorts) memo.set(p, makePort())
		const out = copy(value)
		while (stack.length) {
			const f = stack[stack.length - 1]
			if (f.at >= (f.items ?? f.keys).length) { stack.pop(); continue }
			if (f.items) {
				if (f.pairs) {
					const k = copy(f.items[f.at]), v = copy(f.items[f.at + 1])
					f.to.set(k, v)
					f.at += 2
				} else f.to.add(copy(f.items[f.at++]))
				continue
			}
			const key = f.keys[f.at++]
			if (!Object.prototype.hasOwnProperty.call(f.from, key)) continue
			defineProperty(f.to, key, {value: copy(f.from[key]), writable: true, enumerable: true, configurable: true})
		}
		// Nothing is moved if a part of the value could not be copied.
		const newPorts = oldPorts.map(old => {
			const to = memo.get(old)
			move(old, to)
			return to
		})
		for (const b of buffers) b.transfer()
		return [out, newPorts]
	}

	const transferList = options => {
		if (options === undefined || options === null) return []
		if (typeof options !== "object" && typeof options !== "function") throw new TypeError("the options are not an object")
		if (options[Symbol.iterator] !== undefined) return [...options]
		return options.transfer === undefined ? [] : [...options.transfer]
	}

	// message delivers data as a MessageEvent.
	const message = (target, data, origin, source, ports, type = "message") => {
		const e = new MessageEvent(type, {data, origin, source})
		defineProperty(e, "ports", {value: Object.freeze(ports), configurable: true})
		n.fire(target, e)
	}

	class MessagePort extends EventTarget {
		constructor(key) {
			if (key !== secret) throw new TypeError("Illegal constructor")
			super()
			ports.set(this, {other: null, queue: [], started: false, closed: false, detached: false})
		}
		postMessage(value, options) {
			const s = of(ports, this)
			if (arguments.length === 0) throw new TypeError("postMessage needs a message")
			const transfer = transferList(options)
			if (transfer.includes(this)) refuse("the port that sends")
			let other = s.other
			const lost = other !== null && transfer.includes(other)
			const [data, moved] = clone(value, transfer)
			other = s.other
			if (other === null || lost) return
			deliver(other, [data, moved])
		}
		start() {
			const s = of(ports, this)
			if (s.started) return
			s.started = true
			for (let i = 0; i < s.queue.length; i++) n.post(() => next(this))
		}
		close() {
			const s = of(ports, this)
			s.closed = true
			if (s.other) ports.get(s.other).other = null
			s.other = null, s.queue = []
		}
	}
	const secret = {}
	const makePort = () => new MessagePort(secret)
	const next = port => {
		const s = ports.get(port)
		if (s.closed || s.detached || !s.queue.length) return
		const [data, moved] = s.queue.shift()
		message(port, data, "", null, moved)
	}
	const deliver = (port, item) => {
		const s = ports.get(port)
		s.queue.push(item)
		if (s.started) n.post(() => next(port))
	}
	// move gives the queue and the peer of a port to another one.
	const move = (old, to) => {
		const a = ports.get(old), b = ports.get(to)
		b.queue = a.queue, b.other = a.other
		if (b.other) ports.get(b.other).other = to
		a.detached = true, a.other = null, a.queue = []
	}
	P.handlers(MessagePort, "message", "messageerror", "close")
	// Setting onmessage starts a port.
	const onmessage = getOwnPropertyDescriptor(MessagePort.prototype, "onmessage")
	defineProperty(MessagePort.prototype, "onmessage", {...onmessage, set(v) { onmessage.set.call(this, v); this.start() }})

	class MessageChannel {
		constructor() {
			const port1 = makePort(), port2 = makePort()
			ports.get(port1).other = port2
			ports.get(port2).other = port1
			channels.set(this, {port1, port2})
		}
		get port1() { return of(channels, this).port1 }
		get port2() { return of(channels, this).port2 }
	}

	class BroadcastChannel extends EventTarget {
		constructor(name) {
			if (arguments.length === 0) throw new TypeError("a BroadcastChannel needs a name")
			name = `${name}`
			super()
			broadcasts.set(this, {name, closed: false})
			if (!named.has(name)) named.set(name, new Set)
			named.get(name).add(this)
		}
		get name() { return of(broadcasts, this).name }
		postMessage(value) {
			const s = of(broadcasts, this)
			if (arguments.length === 0) throw new TypeError("postMessage needs a message")
			if (s.closed) throw new DOMException("the channel is closed", "InvalidStateError")
			const [first] = clone(value)
			for (const to of named.get(s.name)) {
				if (to === this) continue
				const [data] = clone(first)
				n.post(() => { if (!broadcasts.get(to).closed) message(to, data, n.origin(), null, []) })
			}
		}
		close() {
			const s = of(broadcasts, this)
			s.closed = true
			const set = named.get(s.name)
			set?.delete(this)
			if (set && !set.size) named.delete(s.name)
		}
	}
	P.handlers(BroadcastChannel, "message", "messageerror")

	const structuredClone = function structuredClone(value, options) {
		if (arguments.length === 0) throw new TypeError("structuredClone needs a value")
		if (options !== undefined && options !== null && typeof options !== "object") throw new TypeError("the options are not an object")
		return clone(value, options?.transfer === undefined ? [] : [...options.transfer])[0]
	}

	const postMessage = function postMessage(value, options = {}, transfer = []) {
		if (arguments.length === 0) throw new TypeError("postMessage needs a message")
		let target = "/"
		if (typeof options === "object" && options !== null) {
			if (options.targetOrigin !== undefined) target = `${options.targetOrigin}`
			transfer = options.transfer ?? []
		} else target = `${options}`
		const own = n.origin()
		if (target !== "*" && target !== "/") {
			try { target = new URL(target).origin } catch { throw new DOMException("a bad target origin", "SyntaxError") }
		}
		const [data, moved] = clone(value, [...transfer])
		if (target === "*" || target === "/" || target === own && own !== "null")
			n.post(() => message(globalThis, data, own, globalThis, moved))
	}

	P.finish(MessagePort), P.finish(MessageChannel), P.finish(BroadcastChannel)
	return {globals: {structuredClone, MessageChannel, MessagePort, BroadcastChannel, postMessage}, clone, message}
})
