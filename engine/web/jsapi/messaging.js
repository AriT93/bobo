// structuredClone, message channels, broadcast channels within the page and
// postMessage of the window, from the HTML Standard. The windows of a process
// share the state of ports, and what goes to another process is written as JSON.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Uint8Array, ArrayBuffer, Map, Set, WeakMap, EventTarget, URL, of} = P
	const shared = n.shared()
	const ports = shared.ports ??= new WeakMap, wires = shared.wires ??= new Map, bridges = shared.bridges ??= new Map
	const channels = new WeakMap, broadcasts = new WeakMap, named = new Map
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

	// sort checks a transfer list and gives its buffers and ports.
	const sort = (transfer, peer) => {
		const moved = new Set, buffers = [], oldPorts = [], streams = new Map
		for (const t of transfer) {
			if (moved.has(t)) refuse("an object that is listed twice")
			moved.add(t)
			if (ports.has(t)) {
				if (ports.get(t).detached) refuse("a detached port")
				oldPorts.push(t)
			} else if (brand(bufferLength, t) && !t.detached) {
				buffers.push(t)
			} else if (peer !== undefined && load("streams").is(t) && !load("streams").locked(t)) {
				const channel = new MessageChannel()
				streams.set(t, channel)
				oldPorts.push(channel.port2)
			} else refuse("a value in the transfer list")
		}
		return [buffers, oldPorts, streams]
	}

	// clone copies a value. Objects in transfer move. There is no recursion, so
	// that deep values work.
	const clone = (value, transfer = []) => {
		const memo = new Map, [buffers, oldPorts] = sort(transfer)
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
		const e = new P.MessageEvent(type, {data, origin, source})
		defineProperty(e, "ports", {value: Object.freeze(ports), configurable: true})
		n.fire(target, e)
	}

	class MessagePort extends EventTarget {
		constructor(key) {
			if (key !== secret) throw new TypeError("Illegal constructor")
			super()
			ports.set(this, {other: null, queue: [], started: false, closed: false, detached: false, wake, open: unpack, wire: 0})
		}
		postMessage(value, options) {
			const s = of(ports, this)
			if (arguments.length === 0) throw new TypeError("postMessage needs a message")
			const transfer = transferList(options)
			if (transfer.includes(this)) refuse("the port that sends")
			if (s.wire) {
				const [text, list] = pack(value, transfer, n.portPeer(s.wire))
				if (s.wire) n.postPort(s.wire, text, list)
				return
			}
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
			for (let i = 0; i < s.queue.length; i++) wake(this)
		}
		close() {
			const s = of(ports, this)
			s.closed = true
			if (s.other) ports.get(s.other).other = null
			if (s.wire) n.closePort(s.wire), wires.delete(s.wire)
			s.other = null, s.queue = [], s.wire = 0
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
	const wake = port => n.post(() => next(port))
	const deliver = (port, item) => {
		const s = ports.get(port)
		if (s.queue.length >= 2048) return
		s.queue.push(item)
		if (s.started) s.wake(port)
	}
	// move gives the queue and the peer of a port to another one.
	const move = (old, to) => {
		const a = ports.get(old), b = ports.get(to)
		b.queue = a.queue, b.other = a.other, b.wire = a.wire
		if (b.other) ports.get(b.other).other = to
		if (b.wire) wires.set(b.wire, to)
		a.detached = true, a.other = null, a.queue = [], a.wire = 0
	}

	// A transferred stream uses a private port. Each pull asks for one chunk.
	const pipeReadable = (stream, port) => {
		const reader = stream.getReader()
		port.onmessage = async ({data}) => {
			try {
				if (data.cancel) {
					await reader.cancel(data.reason)
					port.close()
					return
				}
				const result = await reader.read()
				port.postMessage(result)
				if (result.done) port.close()
			} catch (error) {
				port.postMessage({failed:true, error})
				port.close()
			}
		}
	}
	const receiveReadable = port => {
		let resolve
		return new (load("streams").globals.ReadableStream)({
			start(controller) {
				port.onmessage = ({data}) => {
					if (data.failed) controller.error(data.error)
					else if (data.done) controller.close()
					else controller.enqueue(data.value)
					resolve?.()
				}
			},
			pull() {
				return new P.Promise(done => {
					resolve = done
					port.postMessage({pull:true})
				})
			},
			cancel(reason) { port.postMessage({cancel:true, reason}) },
		})
	}

	// pack writes a value and moves what is in transfer. It gives the text and
	// the numbers of the channels in it. A value is itself if JSON has it, or a
	// list that starts with its kind. Objects are in a list by number, so there is
	// no recursion here either.
	const pack = (value, transfer, peer) => {
		const [buffers, oldPorts, streams] = sort(transfer, peer)
		if (oldPorts.length > 32) refuse("a message with that many ports")
		const memo = new Map, nodes = [], todo = []
		const put = v => {
			switch (typeof v) {
			case "string": case "boolean": return v
			case "undefined": return ["u"]
			case "number": return Number.isFinite(v) && !Object.is(v, -0) ? v : ["n", Object.is(v, -0) ? "-0" : `${v}`]
			case "bigint": return ["b", `${v}`]
			case "symbol": refuse("a symbol")
			case "function": refuse("a function")
			}
			if (v === null) return null
			let at = memo.get(v)
			if (at === undefined) {
				at = nodes.length
				memo.set(v, at)
				nodes.push(null)
				todo.push([v, at])
			}
			return ["o", at]
		}
		const field = (o, keys) => keys.filter(k => Object.prototype.hasOwnProperty.call(o, k)).map(k => [k, put(o[k])])
		const base64 = n.toBase64
		const node = v => {
			const tag = tagOf.call(v).slice(8, -1)
			if (streams.has(v)) return ["readable", oldPorts.indexOf(streams.get(v).port2)]
			const port = oldPorts.indexOf(v)
			if (port >= 0) return ["port", port]
			if (Array.isArray(v)) return ["array", v.length, field(v, Object.keys(v))]
			if (tag === "Map" && brand(sizes.Map, v)) {
				const items = []
				Map.prototype.forEach.call(v, (x, k) => items.push([k, x]))
				return ["map", items.map(([k, x]) => [put(k), put(x)])]
			}
			if (tag === "Set" && brand(sizes.Set, v)) {
				const items = []
				Set.prototype.forEach.call(v, x => items.push(x))
				return ["set", items.map(put)]
			}
			if (ArrayBuffer.isView(v)) {
				const typed = typedName.call(v)
				return ["view", typed ?? "DataView", put(v.buffer), v.byteOffset, typed === undefined ? v.byteLength : v.length]
			}
			if (tag === "ArrayBuffer" && brand(bufferLength, v)) {
				if (v.detached) refuse("a detached buffer")
				return ["buffer", base64(new Uint8Array(v))]
			}
			if (tag === "Date" && brand(Date.prototype.getTime, v)) return ["date", put(Date.prototype.getTime.call(v))]
			if (tag === "RegExp" && brand(getter(RegExp.prototype, "flags"), v)) return ["regexp", v.source, v.flags]
			for (const C of [Boolean, Number, String, BigInt])
				if (tag === C.name && brand(C.prototype.valueOf, v)) return ["box", put(C.prototype.valueOf.call(v))]
			if (brand(domName, v)) return ["domexception", domMessage.call(v), domName.call(v)]
			if (blob.isFile(v)) return ["file", base64(blob.bytes(v)), blob.type(v), v.name, v.lastModified]
			if (blob.is(v)) return ["blob", base64(blob.bytes(v)), blob.type(v)]
			if (tag === "Error") {
				const out = {}
				for (const name of ["message", "stack", "cause"]) {
					const d = getOwnPropertyDescriptor(v, name)
					if (d && "value" in d) out[name] = name === "cause" ? put(d.value) : `${d.value}`
				}
				return ["error", errors[v.name] ? `${v.name}` : "Error", out]
			}
			if (ports.has(v)) refuse("a port that is not transferred")
			if (tag !== "Object" || n.isHost(v)) refuse(`a ${tag}`)
			return ["object", field(v, Object.keys(v))]
		}
		const root = put(value)
		for (let i = 0; i < todo.length; i++) nodes[todo[i][1]] = node(todo[i][0])
		const text = P.pack([root, nodes])
		if (text.length > 4 << 20) refuse("a message of that size")
		// From here on nothing fails, so the ports may go.
		for (const [stream, channel] of streams) pipeReadable(stream, channel.port1)
		const numbers = oldPorts.map(p => {
			const s = ports.get(p)
			const number = peer === undefined ? n.channel() : n.workerPort(peer)
			const {queue, other, wire} = s
			s.detached = true, s.other = null, s.queue = [], s.wire = 0
			if (other) {
				const o = ports.get(other)
				o.other = null, o.wire = number
				wires.set(number, other)
			} else if (wire) {
				wires.delete(wire)
				bridges.set(wire, number), bridges.set(number, wire)
			}
			s.sent = [number, queue]
			return number
		})
		const waiting = oldPorts.map(p => ports.get(p).sent)
		// What a port had not delivered yet goes after it.
		if (waiting.some(([, q]) => q.length)) microtask(() => {
			for (const [number, queue] of waiting) for (const [data, moved] of queue) {
				try { n.postPort(number, ...pack(data, moved, n.portPeer(number))) } catch {}
			}
		})
		for (const b of buffers) b.transfer()
		return [text, numbers]
	}
	const microtask = P.microtask

	// unpack reads what pack wrote in another process.
	const unpack = (text, numbers) => {
		const [root, nodes] = JSON.parse(text)
		const newPorts = numbers.map(number => {
			const p = makePort()
			ports.get(p).wire = number
			wires.set(number, p)
			return p
		})
		const bytes = n.fromBase64
		const made = new Array(nodes.length)
		// Buffers come before their views.
		nodes.forEach((v, i) => { if (v[0] === "buffer") made[i] = bytes(v[1]).buffer })
		const get = v => {
			if (typeof v !== "object" || v === null) return v
			switch (v[0]) {
			case "u": return undefined
			case "n": return Number(v[1])
			case "b": return BigInt(v[1])
			}
			return made[v[1]]
		}
		nodes.forEach((v, i) => {
			switch (v[0]) {
			case "readable": made[i] = receiveReadable(newPorts[v[1]]); newPorts[v[1]] = null; break
			case "port": made[i] = newPorts[v[1]]; break
			case "array": made[i] = new Array(v[1]); break
			case "map": made[i] = new Map; break
			case "set": made[i] = new Set; break
			case "view": made[i] = new (v[1] === "DataView" ? DataView : views[v[1]])(get(v[2]), v[3], v[4]); break
			case "date": made[i] = new Date(get(v[1])); break
			case "regexp": made[i] = new RegExp(v[1], v[2]); break
			case "box": made[i] = Object(get(v[1])); break
			case "domexception": made[i] = new DOMException(v[1], v[2]); break
			case "file": made[i] = blob.file(bytes(v[1]), v[2], v[3], v[4]); break
			case "blob": made[i] = blob.make(bytes(v[1]), v[2]); break
			case "error": made[i] = new errors[v[1]](); break
			case "object": made[i] = {}
			}
		})
		const set = (o, key, value, enumerable = true) => defineProperty(o, key, {value, writable: true, enumerable, configurable: true})
		nodes.forEach((v, i) => {
			const o = made[i]
			switch (v[0]) {
			case "array": for (const [k, x] of v[2]) set(o, k, get(x)); break
			case "object": for (const [k, x] of v[1]) set(o, k, get(x)); break
			case "map": for (const [k, x] of v[1]) o.set(get(k), get(x)); break
			case "set": for (const x of v[1]) o.add(get(x)); break
			case "error":
				delete o.stack
				for (const k of Object.keys(v[2])) set(o, k, k === "cause" ? get(v[2][k]) : v[2][k], false)
			}
		})
		return [get(root), newPorts.filter(p=>p !== null)]
	}
	const views = {__proto__: null}
	for (const name of ["Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array",
		"Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"])
		if (globalThis[name]) views[name] = globalThis[name]

	// receive is a message from a document in another process, and through is one
	// that came by a channel.
	const receive = (text, numbers, origin, source, target = globalThis) => {
		let data, moved
		try { [data, moved] = unpack(text, numbers) } catch { return message(target, null, origin, source, [], "messageerror") }
		message(target, data, origin, source, moved)
	}
	const through = (text, numbers, number) => {
		const on = bridges.get(number)
		if (on !== undefined) {
			n.postPort(on, text, numbers.map(from => {
				const peer = n.portPeer(on)
				const to = peer === undefined ? n.channel() : n.workerPort(peer)
				bridges.set(from, to), bridges.set(to, from)
				return to
			}))
			return
		}
		const port = wires.get(number)
		if (!port) return
		try { deliver(port, ports.get(port).open(text, numbers)) } catch {}
	}
	const closed = number => {
		const on = bridges.get(number)
		if (on !== undefined) return n.closePort(on), bridges.delete(on), bridges.delete(number)
		const port = wires.get(number)
		wires.delete(number)
		if (port) ports.get(port).wire = 0
	}
	const targetOf = (options, transfer) => {
		let target = "/"
		if (typeof options === "object" && options !== null) {
			if (options.targetOrigin !== undefined) target = `${options.targetOrigin}`
			transfer = options.transfer
		} else if (options !== undefined) target = `${options}`
		if (target !== "*" && target !== "/") {
			try { target = new URL(target).origin } catch { throw new DOMException("a bad target origin", "SyntaxError") }
		}
		return [target, transfer === undefined ? [] : [...transfer]]
	}
	// send is postMessage of a window in another process. Its origin is known to
	// the host only.
	const send = (id, value, options, transfer) => {
		const [target, list] = targetOf(options, transfer)
		const [text, numbers] = pack(value, list)
		n.postTo(id, target === "/" ? n.sender()[1] : target, text, numbers)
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
			n.subscribe()
		}
		get name() { return of(broadcasts, this).name }
		postMessage(value) {
			const s = of(broadcasts, this)
			if (arguments.length === 0) throw new TypeError("postMessage needs a message")
			if (s.closed) throw new DOMException("the channel is closed", "InvalidStateError")
			const [first] = clone(value)
			if (n.broadcasting()) n.broadcast(s.name,pack(first,[])[0])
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
			if (!named.size) n.unsubscribe()
		}
	}
	P.handlers(BroadcastChannel, "message", "messageerror")
	const broadcast = (text, numbers, name) => {
		for (const to of named.get(name) ?? []) {
			try { message(to, unpack(text, numbers)[0], n.origin(), null, []) }
			catch { message(to, null, n.origin(), null, [], "messageerror") }
		}
	}

	const structuredClone = function structuredClone(value, options) {
		if (arguments.length === 0) throw new TypeError("structuredClone needs a value")
		if (options !== undefined && options !== null && typeof options !== "object") throw new TypeError("the options are not an object")
		return clone(value, options?.transfer === undefined ? [] : [...options.transfer])[0]
	}

	const postMessage = function postMessage(value, options = {}, transfer = []) {
		if (arguments.length === 0) throw new TypeError("postMessage needs a message")
		const [target, list] = targetOf(options, transfer)
		const own = n.origin(), [source, origin] = n.sender()
		const [data, moved] = clone(value, list)
		if (target === "*" || target === "/" || target === own && own !== "null")
			n.post(() => message(globalThis, data, origin, source, moved))
	}

	P.finish(MessagePort), P.finish(MessageChannel), P.finish(BroadcastChannel)
	return {globals: {structuredClone, MessageChannel, MessagePort, BroadcastChannel, postMessage}, clone, message, pack, transferList, broadcast, send, receive, through, closed}
})
