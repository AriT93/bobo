// The Streams Standard: readable, writable and transform streams, byte streams,
// piping, tee and the queuing strategies. The names of the algorithms follow the
// standard. Chunks wait in arrays of the page, so they count toward its memory.
((n, load, P) => {
	"use strict"
	const {Promise, TypeError, RangeError, Uint8Array, ArrayBuffer, WeakMap, Symbol, AbortSignal, AbortController, of} = P
	const readables = new WeakMap, writables = new WeakMap, transforms = new WeakMap
	const defaultReaders = new WeakMap, byobReaders = new WeakMap, writers = new WeakMap
	const controllers = new WeakMap, byobRequests = new WeakMap

	// Promises, without the methods that a page may replace.
	const then = Promise.prototype.then
	const {apply} = Reflect
	const resolved = v => new Promise(r => r(v))
	const rejected = e => new Promise((_, r) => r(e))
	const upon = (p, ok, bad) => { apply(then, p, [ok, bad]) }
	const map = (p, f, bad) => apply(then, p, [f, bad])
	const quiet = p => (upon(p, undefined, () => {}), p)
	// deferred is a promise with its state.
	const deferred = () => {
		const d = {state: 0}
		d.promise = new Promise((a, b) => {
			d.resolve = v => { if (!d.state) d.state = 1, a(v) }
			d.reject = e => { if (!d.state) d.state = 2, quiet(d.promise), b(e) }
		})
		return d
	}
	const done = v => { const d = deferred(); d.resolve(v); return d }
	const failed = e => { const d = deferred(); d.reject(e); return d }

	// algorithm makes the method of a source or sink a function that gives a
	// promise.
	const algorithm = (self, f) => f === undefined ? () => resolved() : (...args) => {
		try { return resolved(apply(f, self, args)) } catch (e) { return rejected(e) }
	}
	const dictionary = (v, what) => {
		if (v === undefined || v === null) return {}
		if (typeof v !== "object" && typeof v !== "function") throw new TypeError(`${what} is not an object`)
		return v
	}
	const callable = (v, what) => {
		if (v !== undefined && typeof v !== "function") throw new TypeError(`${what} is not a function`)
		return v
	}
	const readHighWaterMark = v => {
		const x = Number(v)
		if (!(x >= 0)) throw new RangeError("a bad high water mark")
		return x
	}
	const strategyOf = v => {
		const s = dictionary(v, "the strategy")
		const h = s.highWaterMark
		const hwm = h === undefined ? undefined : Number(h)
		return {hwm, size: callable(s.size, "size")}
	}
	const highWaterMark = (s, or) => s.hwm === undefined ? or : readHighWaterMark(s.hwm)

	// A queue is an array with the index of its head.
	const resetQueue = c => { c.queue = [], c.head = 0, c.total = 0 }
	const length = c => c.queue.length - c.head
	const shift = c => {
		const v = c.queue[c.head]
		c.queue[c.head++] = undefined
		if (c.head === c.queue.length) c.queue = [], c.head = 0
		else if (c.head > 32 && c.head * 2 > c.queue.length) c.queue = c.queue.slice(c.head), c.head = 0
		return v
	}
	const enqueueSized = (c, value, size) => {
		if (typeof size !== "number" || !(size >= 0) || size === Infinity) throw new RangeError("a bad chunk size")
		c.queue.push({value, size})
		c.total += size
	}
	const dequeueSized = c => {
		const item = shift(c)
		c.total -= item.size
		if (c.total < 0) c.total = 0
		return item.value
	}

	// ---- Readable streams.

	const readableState = self => {
		const s = {state: "readable", reader: null, error: undefined, disturbed: false, controller: null, self}
		readables.set(self, s)
		return s
	}
	const createReadable = () => readableState(Object.create(ReadableStream.prototype))
	const locked = s => s.reader !== null

	const closeStream = s => {
		s.state = "closed"
		const r = s.reader
		if (!r) return
		r.closed.resolve()
		if (!r.byob) for (const req of r.requests.splice(0)) req.close()
	}
	const errorStream = (s, e) => {
		s.state = "errored", s.error = e
		const r = s.reader
		if (!r) return
		r.closed.reject(e)
		for (const req of r.requests.splice(0)) req.error(e)
	}
	const cancelStream = (s, reason) => {
		s.disturbed = true
		if (s.state === "closed") return resolved()
		if (s.state === "errored") return rejected(s.error)
		closeStream(s)
		const r = s.reader
		if (r?.byob) for (const req of r.requests.splice(0)) req.close(undefined)
		return map(s.controller.cancelSteps(reason), () => {})
	}
	const addRequest = (s, req) => { s.reader.requests.push(req) }
	const requestsOf = s => s.reader?.requests.length ?? 0
	const fulfill = (s, chunk, finished) => {
		const req = s.reader.requests.shift()
		if (finished) req.close()
		else req.chunk(chunk)
	}
	const hasDefaultReader = s => s.reader !== null && !s.reader.byob
	const hasByobReader = s => s.reader !== null && s.reader.byob

	// Readers.
	const initReader = (s, byob) => {
		if (locked(s)) throw new TypeError("the stream is locked")
		const r = {stream: s, byob, requests: [], closed: s.state === "closed" ? done() : s.state === "errored" ? failed(s.error) : deferred()}
		s.reader = r
		return r
	}
	const releaseReader = r => {
		const s = r.stream
		const e = new TypeError("the reader was released")
		if (s.state === "readable") r.closed.reject(e)
		else r.closed = failed(e)
		s.controller.releaseSteps()
		s.reader = null, r.stream = null
		for (const req of r.requests.splice(0)) req.error(e)
	}
	const readerRead = (r, req) => {
		const s = r.stream
		s.disturbed = true
		if (s.state === "closed") req.close()
		else if (s.state === "errored") req.error(s.error)
		else s.controller.pullSteps(req)
	}
	const byobRead = (r, view, min, req) => {
		const s = r.stream
		s.disturbed = true
		if (s.state === "errored") req.error(s.error)
		else pullInto(s.controller, view, min, req)
	}

	const readerMethods = (C, table) => {
		Object.defineProperties(C.prototype, Object.getOwnPropertyDescriptors({
			get closed() {
				const r = table.get(this)
				return r ? r.closed.promise : rejected(new TypeError("Illegal invocation"))
			},
			cancel(reason = undefined) {
				const r = table.get(this)
				if (!r) return rejected(new TypeError("Illegal invocation"))
				if (!r.stream) return rejected(new TypeError("the reader has no stream"))
				return cancelStream(r.stream, reason)
			},
			releaseLock() {
				const r = of(table, this)
				if (r.stream) releaseReader(r)
			},
		}))
		for (const name of ["closed", "cancel", "releaseLock"]) Object.defineProperty(C.prototype, name, {enumerable: true})
	}

	class ReadableStreamDefaultReader {
		constructor(stream) {
			defaultReaders.set(this, initReader(of(readables, stream), false))
		}
		read() {
			const r = defaultReaders.get(this)
			if (!r) return rejected(new TypeError("Illegal invocation"))
			if (!r.stream) return rejected(new TypeError("the reader has no stream"))
			const d = deferred()
			readerRead(r, {
				chunk: value => d.resolve({value, done: false}),
				close: () => d.resolve({value: undefined, done: true}),
				error: d.reject,
			})
			return d.promise
		}
	}
	readerMethods(ReadableStreamDefaultReader, defaultReaders)

	class ReadableStreamBYOBReader {
		constructor(stream) {
			const s = of(readables, stream)
			if (!s.controller.bytes) throw new TypeError("not a byte stream")
			byobReaders.set(this, initReader(s, true))
		}
		read(view, options = {}) {
			const r = byobReaders.get(this)
			if (!r) return rejected(new TypeError("Illegal invocation"))
			let min
			try {
				if (!ArrayBuffer.isView(view)) throw new TypeError("not a view")
				if (view.byteLength === 0 || view.buffer.byteLength === 0 || view.buffer.detached) throw new TypeError("an empty or detached view")
				min = dictionary(options, "the options").min
				min = min === undefined ? 1 : Number(min)
				if (!Number.isFinite(min) || min < 0 || min > Number.MAX_SAFE_INTEGER) throw new TypeError("a bad minimum")
				min = Math.trunc(min)
				if (min === 0) throw new TypeError("a minimum of zero")
				if (min > (view.length ?? view.byteLength)) throw new RangeError("a minimum beyond the view")
				if (!r.stream) throw new TypeError("the reader has no stream")
			} catch (e) { return rejected(e) }
			const d = deferred()
			byobRead(r, view, min, {
				chunk: value => d.resolve({value, done: false}),
				close: value => d.resolve({value, done: true}),
				error: d.reject,
			})
			return d.promise
		}
	}
	readerMethods(ReadableStreamBYOBReader, byobReaders)

	// The default controller.
	const desired = s => s.state === "errored" ? null : s.state === "closed" ? 0 : s.controller.hwm - s.controller.total
	const canClose = c => !c.closeRequested && c.stream.state === "readable"
	const shouldPull = c => {
		const s = c.stream
		if (!canClose(c) || !c.started) return false
		return locked(s) && requestsOf(s) > 0 || desired(s) > 0
	}
	const callPull = c => {
		if (!(c.bytes ? shouldPullBytes(c) : shouldPull(c))) return
		if (c.pulling) { c.pullAgain = true; return }
		c.pulling = true
		upon(c.pull(c.self), () => {
			c.pulling = false
			if (c.pullAgain) c.pullAgain = false, callPull(c)
		}, e => c.bytes ? byteError(c, e) : defaultError(c, e))
	}
	const clearAlgorithms = c => { c.pull = c.cancel = c.size = undefined }
	const defaultClose = c => {
		if (!canClose(c)) return
		c.closeRequested = true
		if (length(c) === 0) clearAlgorithms(c), closeStream(c.stream)
	}
	const defaultEnqueue = (c, chunk) => {
		if (!canClose(c)) return
		const s = c.stream
		if (locked(s) && requestsOf(s) > 0) fulfill(s, chunk, false)
		else {
			try { enqueueSized(c, chunk, c.size ? c.size(chunk) : 1) } catch (e) { defaultError(c, e); throw e }
		}
		callPull(c)
	}
	const defaultError = (c, e) => {
		if (c.stream.state !== "readable") return
		resetQueue(c), clearAlgorithms(c)
		errorStream(c.stream, e)
	}
	const defaultSteps = {
		cancelSteps(reason) {
			resetQueue(this)
			const p = this.cancel(reason)
			clearAlgorithms(this)
			return p
		},
		pullSteps(req) {
			const s = this.stream
			if (length(this) > 0) {
				const chunk = dequeueSized(this)
				if (this.closeRequested && length(this) === 0) clearAlgorithms(this), closeStream(s)
				else callPull(this)
				req.chunk(chunk)
			} else {
				addRequest(s, req)
				callPull(this)
			}
		},
		releaseSteps() {},
	}

	const controllerState = (prototype, steps, s, hwm) => {
		const self = Object.create(prototype)
		// Every field is here, so that no setter of Object.prototype runs.
		const c = {__proto__: steps, self, stream: s, queue: [], head: 0, total: 0, hwm, started: false, pulling: false,
			pullAgain: false, closeRequested: false, pull: undefined, cancel: undefined, size: undefined,
			autoAllocate: undefined, byobRequest: null, pullIntos: []}
		controllers.set(self, c)
		s.controller = c
		return c
	}
	const startController = (c, start, fail) => {
		upon(resolved(start(c.self)), () => {
			c.started = true
			callPull(c)
		}, e => fail(c, e))
	}
	const setupDefault = (s, start, pull, cancel, hwm, size) => {
		const c = controllerState(ReadableStreamDefaultController.prototype, defaultSteps, s, hwm)
		c.pull = pull, c.cancel = cancel, c.size = size
		startController(c, start, defaultError)
	}

	const controllerOf = (o, bytes) => {
		const c = controllers.get(o)
		if (!c || !!c.bytes !== bytes) throw new TypeError("Illegal invocation")
		return c
	}
	class ReadableStreamDefaultController {
		constructor() { throw new TypeError("Illegal constructor") }
		get desiredSize() { return desired(controllerOf(this, false).stream) }
		close() {
			const c = controllerOf(this, false)
			if (!canClose(c)) throw new TypeError("the stream cannot be closed")
			defaultClose(c)
		}
		enqueue(chunk = undefined) {
			const c = controllerOf(this, false)
			if (!canClose(c)) throw new TypeError("the stream takes no chunks")
			defaultEnqueue(c, chunk)
		}
		error(e = undefined) { defaultError(controllerOf(this, false), e) }
	}

	// ---- Byte streams.

	const transfer = buffer => buffer.transfer()
	const typedTag = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag).get
	const viewClass = view => {
		const tag = typedTag.call(view)
		return tag === undefined ? DataView : globalThis[tag]
	}
	const shouldPullBytes = c => {
		const s = c.stream
		if (s.state !== "readable" || c.closeRequested || !c.started) return false
		if (hasDefaultReader(s) && requestsOf(s) > 0) return true
		if (hasByobReader(s) && requestsOf(s) > 0) return true
		return desired(s) > 0
	}
	const invalidateByobRequest = c => {
		if (!c.byobRequest) return
		const r = byobRequests.get(c.byobRequest)
		r.controller = null, r.view = null
		c.byobRequest = null
	}
	const clearPullIntos = c => { invalidateByobRequest(c), c.pullIntos = [] }
	const byteError = (c, e) => {
		if (c.stream.state !== "readable") return
		clearPullIntos(c), resetQueue(c), clearAlgorithms(c)
		errorStream(c.stream, e)
	}
	const enqueueBytes = (c, buffer, byteOffset, byteLength) => {
		c.queue.push({buffer, byteOffset, byteLength})
		c.total += byteLength
	}
	const enqueueClonedBytes = (c, buffer, offset, size) => {
		let copy
		try { copy = buffer.slice(offset, offset + size) } catch (e) { byteError(c, e); throw e }
		enqueueBytes(c, copy, 0, size)
	}
	const fillHead = (c, size, d) => {
		if (c.pullIntos[0] === d) invalidateByobRequest(c)
		d.filled += size
	}
	// convertPullInto gives the view of what a read has filled.
	const convertPullInto = d => new d.view(transfer(d.buffer), d.byteOffset, d.filled / d.elementSize)
	const commitPullInto = (s, d) => {
		const finished = s.state === "closed"
		const view = convertPullInto(d)
		if (d.reader === "default") fulfill(s, view, finished)
		else {
			const req = s.reader.requests.shift()
			if (finished) req.close(view)
			else req.chunk(view)
		}
	}
	const fillFromQueue = (c, d) => {
		const most = Math.min(c.total, d.byteLength - d.filled)
		const filled = d.filled + most
		const aligned = filled - filled % d.elementSize
		let left = most, ready = false
		if (aligned >= d.minimum) left = aligned - d.filled, ready = true
		while (left > 0) {
			const head = c.queue[c.head]
			const size = Math.min(left, head.byteLength)
			new Uint8Array(d.buffer).set(new Uint8Array(head.buffer, head.byteOffset, size), d.byteOffset + d.filled)
			if (head.byteLength === size) shift(c)
			else head.byteOffset += size, head.byteLength -= size
			c.total -= size
			fillHead(c, size, d)
			left -= size
		}
		return ready
	}
	const processPullIntos = c => {
		const out = []
		while (c.pullIntos.length > 0 && c.total > 0) {
			const d = c.pullIntos[0]
			if (!fillFromQueue(c, d)) break
			c.pullIntos.shift()
			out.push(d)
		}
		return out
	}
	const drain = c => {
		if (c.total === 0 && c.closeRequested) clearAlgorithms(c), closeStream(c.stream)
		else callPull(c)
	}
	const chunkFromQueue = (c, req) => {
		const e = shift(c)
		c.total -= e.byteLength
		drain(c)
		req.chunk(new Uint8Array(e.buffer, e.byteOffset, e.byteLength))
	}
	const pullInto = (c, view, min, req) => {
		const s = c.stream
		const Ctor = viewClass(view)
		const size = Ctor === DataView ? 1 : Ctor.BYTES_PER_ELEMENT
		const {byteOffset, byteLength} = view
		let buffer
		try { buffer = transfer(view.buffer) } catch (e) { return req.error(e) }
		const d = {buffer, bufferByteLength: buffer.byteLength, byteOffset, byteLength, filled: 0, minimum: min * size,
			elementSize: size, view: Ctor, reader: "byob"}
		if (c.pullIntos.length > 0) {
			c.pullIntos.push(d)
			addRequest(s, req)
			return
		}
		if (s.state === "closed") return req.close(new Ctor(d.buffer, d.byteOffset, 0))
		if (c.total > 0) {
			if (fillFromQueue(c, d)) {
				const out = convertPullInto(d)
				drain(c)
				return req.chunk(out)
			}
			if (c.closeRequested) {
				const e = new TypeError("the stream closed in the middle of an element")
				byteError(c, e)
				return req.error(e)
			}
		}
		c.pullIntos.push(d)
		addRequest(s, req)
		callPull(c)
	}
	const enqueueDetached = (c, d) => {
		if (d.filled > 0) enqueueClonedBytes(c, d.buffer, d.byteOffset, d.filled)
		c.pullIntos.shift()
	}
	const respondInternal = (c, written) => {
		const d = c.pullIntos[0]
		const s = c.stream
		invalidateByobRequest(c)
		if (s.state === "closed") {
			if (d.reader === "none") c.pullIntos.shift()
			if (hasByobReader(s)) {
				const out = []
				while (out.length < requestsOf(s)) out.push(c.pullIntos.shift())
				for (const x of out) commitPullInto(s, x)
			}
		} else {
			fillHead(c, written, d)
			if (d.reader === "none") {
				enqueueDetached(c, d)
				for (const x of processPullIntos(c)) commitPullInto(s, x)
			} else if (d.filled >= d.minimum) {
				c.pullIntos.shift()
				const rest = d.filled % d.elementSize
				if (rest > 0) {
					const end = d.byteOffset + d.filled
					enqueueClonedBytes(c, d.buffer, end - rest, rest)
					d.filled -= rest
				}
				const out = processPullIntos(c)
				commitPullInto(s, d)
				for (const x of out) commitPullInto(s, x)
			}
		}
		callPull(c)
	}
	const respond = (c, written) => {
		const d = c.pullIntos[0]
		if (c.stream.state === "closed") {
			if (written !== 0) throw new TypeError("a closed stream takes no bytes")
		} else {
			if (written === 0) throw new TypeError("no bytes were written")
			if (d.filled + written > d.byteLength) throw new RangeError("more bytes than asked for")
		}
		d.buffer = transfer(d.buffer)
		respondInternal(c, written)
	}
	const respondWithNewView = (c, view) => {
		const d = c.pullIntos[0]
		if (c.stream.state === "closed") {
			if (view.byteLength !== 0) throw new TypeError("a closed stream takes no bytes")
		} else if (view.byteLength === 0) throw new TypeError("no bytes were written")
		if (d.byteOffset + d.filled !== view.byteOffset) throw new RangeError("the view starts elsewhere")
		if (d.bufferByteLength !== view.buffer.byteLength) throw new RangeError("the view has another buffer")
		if (d.filled + view.byteLength > d.byteLength) throw new RangeError("more bytes than asked for")
		const size = view.byteLength
		d.buffer = transfer(view.buffer)
		respondInternal(c, size)
	}
	const byteEnqueue = (c, chunk) => {
		const s = c.stream
		if (c.closeRequested || s.state !== "readable") return
		const {buffer, byteOffset, byteLength} = chunk
		if (buffer.detached) throw new TypeError("a detached buffer")
		const data = transfer(buffer)
		if (c.pullIntos.length > 0) {
			const first = c.pullIntos[0]
			if (first.buffer.detached) throw new TypeError("a detached buffer")
			invalidateByobRequest(c)
			first.buffer = transfer(first.buffer)
			if (first.reader === "none") enqueueDetached(c, first)
		}
		if (hasDefaultReader(s)) {
			const r = s.reader
			while (r.requests.length > 0 && c.total > 0) chunkFromQueue(c, r.requests.shift())
			if (requestsOf(s) === 0) enqueueBytes(c, data, byteOffset, byteLength)
			else {
				if (c.pullIntos.length > 0) c.pullIntos.shift()
				fulfill(s, new Uint8Array(data, byteOffset, byteLength), false)
			}
		} else if (hasByobReader(s)) {
			enqueueBytes(c, data, byteOffset, byteLength)
			for (const d of processPullIntos(c)) commitPullInto(s, d)
		} else enqueueBytes(c, data, byteOffset, byteLength)
		callPull(c)
	}
	const byteClose = c => {
		const s = c.stream
		if (c.closeRequested || s.state !== "readable") return
		if (c.total > 0) { c.closeRequested = true; return }
		if (c.pullIntos.length > 0 && c.pullIntos[0].filled % c.pullIntos[0].elementSize !== 0) {
			const e = new TypeError("the stream closed in the middle of an element")
			byteError(c, e)
			throw e
		}
		clearAlgorithms(c)
		closeStream(s)
	}
	const byteSteps = {
		bytes: true,
		cancelSteps(reason) {
			clearPullIntos(this), resetQueue(this)
			const p = this.cancel(reason)
			clearAlgorithms(this)
			return p
		},
		pullSteps(req) {
			if (this.total > 0) return chunkFromQueue(this, req)
			const size = this.autoAllocate
			if (size !== undefined) {
				let buffer
				try { buffer = new ArrayBuffer(size) } catch (e) { return req.error(e) }
				this.pullIntos.push({buffer, bufferByteLength: size, byteOffset: 0, byteLength: size, filled: 0, minimum: 1,
					elementSize: 1, view: Uint8Array, reader: "default"})
			}
			addRequest(this.stream, req)
			callPull(this)
		},
		releaseSteps() {
			if (this.pullIntos.length > 0) {
				const first = this.pullIntos[0]
				first.reader = "none"
				this.pullIntos = [first]
			}
		},
	}
	const setupBytes = (s, start, pull, cancel, hwm, autoAllocate) => {
		const c = controllerState(ReadableByteStreamController.prototype, byteSteps, s, hwm)
		c.pull = pull, c.cancel = cancel, c.autoAllocate = autoAllocate
		startController(c, start, byteError)
	}

	class ReadableByteStreamController {
		constructor() { throw new TypeError("Illegal constructor") }
		get byobRequest() {
			const c = controllerOf(this, true)
			if (c.byobRequest === null && c.pullIntos.length > 0) {
				const d = c.pullIntos[0]
				const request = Object.create(ReadableStreamBYOBRequest.prototype)
				byobRequests.set(request, {controller: c, view: new Uint8Array(d.buffer, d.byteOffset + d.filled, d.byteLength - d.filled)})
				c.byobRequest = request
			}
			return c.byobRequest
		}
		get desiredSize() { return desired(controllerOf(this, true).stream) }
		close() {
			const c = controllerOf(this, true)
			if (c.closeRequested || c.stream.state !== "readable") throw new TypeError("the stream cannot be closed")
			byteClose(c)
		}
		enqueue(chunk) {
			const c = controllerOf(this, true)
			if (!ArrayBuffer.isView(chunk)) throw new TypeError("a chunk is not a view")
			if (chunk.byteLength === 0 || chunk.buffer.byteLength === 0) throw new TypeError("an empty chunk")
			if (c.closeRequested || c.stream.state !== "readable") throw new TypeError("the stream takes no chunks")
			byteEnqueue(c, chunk)
		}
		error(e = undefined) { byteError(controllerOf(this, true), e) }
	}
	class ReadableStreamBYOBRequest {
		constructor() { throw new TypeError("Illegal constructor") }
		get view() { return of(byobRequests, this).view }
		respond(written) {
			const r = of(byobRequests, this)
			if (arguments.length === 0) throw new TypeError("respond needs a number")
			written = Number(written)
			if (!Number.isFinite(written) || written < 0 || written > Number.MAX_SAFE_INTEGER) throw new TypeError("a bad number of bytes")
			if (!r.controller) throw new TypeError("the request is no longer valid")
			if (r.view.buffer.detached) throw new TypeError("a detached buffer")
			respond(r.controller, Math.trunc(written))
		}
		respondWithNewView(view) {
			const r = of(byobRequests, this)
			if (!ArrayBuffer.isView(view)) throw new TypeError("not a view")
			if (!r.controller) throw new TypeError("the request is no longer valid")
			if (view.buffer.detached) throw new TypeError("a detached buffer")
			respondWithNewView(r.controller, view)
		}
	}

	// ---- ReadableStream.

	class ReadableStream {
		constructor(source = undefined, strategy = {}) {
			if (source !== undefined && (source === null || typeof source !== "object" && typeof source !== "function"))
				throw new TypeError("the source is not an object")
			const st = strategyOf(strategy)
			const src = source ?? {}
			const autoAllocate = src.autoAllocateChunkSize
			const cancel = callable(src.cancel, "cancel")
			const pull = callable(src.pull, "pull")
			const start = callable(src.start, "start")
			const type = src.type
			if (type !== undefined && `${type}` !== "bytes") throw new TypeError("a bad type of source")
			let size
			if (autoAllocate !== undefined) {
				size = Number(autoAllocate)
				if (!Number.isFinite(size) || size < 0 || size > Number.MAX_SAFE_INTEGER) throw new TypeError("a bad size to allocate")
				size = Math.trunc(size)
			}
			const s = readableState(this)
			const begin = c => start === undefined ? undefined : apply(start, src, [c])
			if (type !== undefined) {
				if (st.size !== undefined) throw new RangeError("a byte stream has no sizes")
				const hwm = highWaterMark(st, 0)
				if (size === 0) throw new TypeError("a size to allocate of zero")
				setupBytes(s, begin, algorithm(src, pull), algorithm(src, cancel), hwm, size)
			} else {
				const hwm = highWaterMark(st, 1)
				setupDefault(s, begin, algorithm(src, pull), algorithm(src, cancel), hwm, st.size && (chunk => Number(apply(st.size, undefined, [chunk]))))
			}
		}
		static from(iterable) { return fromIterable(iterable) }
		get locked() { return locked(of(readables, this)) }
		cancel(reason = undefined) {
			const s = readables.get(this)
			if (!s) return rejected(new TypeError("Illegal invocation"))
			if (locked(s)) return rejected(new TypeError("the stream is locked"))
			return cancelStream(s, reason)
		}
		getReader(options = undefined) {
			const s = of(readables, this)
			const mode = dictionary(options, "the options").mode
			if (mode === undefined) return new ReadableStreamDefaultReader(s.self)
			if (`${mode}` !== "byob") throw new TypeError("a bad mode")
			return new ReadableStreamBYOBReader(s.self)
		}
		pipeThrough(transform, options = {}) {
			const s = of(readables, this)
			if (transform === null || typeof transform !== "object" && typeof transform !== "function") throw new TypeError("not a pair of streams")
			const readable = transform.readable
			if (!readables.has(readable)) throw new TypeError("readable is not a ReadableStream")
			const w = writables.get(transform.writable)
			if (!w) throw new TypeError("writable is not a WritableStream")
			const o = pipeOptions(options)
			if (locked(s)) throw new TypeError("the stream is locked")
			if (w.writer !== null) throw new TypeError("the writable is locked")
			quiet(pipe(s, w, o))
			return readable
		}
		pipeTo(destination, options = {}) {
			const s = readables.get(this)
			if (!s) return rejected(new TypeError("Illegal invocation"))
			const w = writables.get(destination)
			if (!w) return rejected(new TypeError("the destination is not a WritableStream"))
			let o
			try { o = pipeOptions(options) } catch (e) { return rejected(e) }
			if (locked(s)) return rejected(new TypeError("the stream is locked"))
			if (w.writer !== null) return rejected(new TypeError("the destination is locked"))
			return pipe(s, w, o)
		}
		tee() {
			const s = of(readables, this)
			return s.controller.bytes ? byteTee(s) : defaultTee(s)
		}
		values(options = undefined) {
			const s = of(readables, this)
			const preventCancel = !!dictionary(options, "the options").preventCancel
			const it = Object.create(iteratorPrototype)
			iterators.set(it, {reader: initReader(s, false), preventCancel, ongoing: null, finished: false})
			return it
		}
	}
	Object.defineProperty(ReadableStream.prototype, Symbol.asyncIterator, {value: ReadableStream.prototype.values, writable: true, configurable: true})

	// The iterator of values().
	const iterators = new WeakMap
	const asyncIteratorPrototype = Object.getPrototypeOf(Object.getPrototypeOf(async function*() {}).prototype)
	const step = (it, f) => {
		const p = it.ongoing ? map(it.ongoing, f, f) : f()
		it.ongoing = p
		const clear = () => { if (it.ongoing === p) it.ongoing = null }
		upon(p, clear, clear)
		return p
	}
	const nextStep = it => {
		if (it.finished) return resolved({value: undefined, done: true})
		const d = deferred()
		const end = () => { it.finished = true; if (it.reader.stream) releaseReader(it.reader) }
		readerRead(it.reader, {
			chunk: value => d.resolve({value, done: false}),
			close: () => { end(), d.resolve({value: undefined, done: true}) },
			error: e => { end(), d.reject(e) },
		})
		return map(d.promise, r => r)
	}
	const returnStep = (it, value) => {
		if (it.finished) return resolved({value, done: true})
		it.finished = true
		const r = it.reader
		const p = it.preventCancel ? resolved() : cancelStream(r.stream, value)
		releaseReader(r)
		return map(p, () => ({value, done: true}))
	}
	const iteratorMethod = f => ({writable: true, enumerable: true, configurable: true, value: f})
	const iteratorPrototype = Object.create(asyncIteratorPrototype, {
		next: iteratorMethod({next() {
			const it = iterators.get(this)
			if (!it) return rejected(new TypeError("Illegal invocation"))
			return step(it, () => nextStep(it))
		}}.next),
		return: iteratorMethod({return(value) {
			const it = iterators.get(this)
			if (!it) return rejected(new TypeError("Illegal invocation"))
			return step(it, () => returnStep(it, value))
		}}.return),
	})

	const object = (v, what) => {
		if (v === null || typeof v !== "object" && typeof v !== "function") throw new TypeError(`${what} is not an object`)
		return v
	}
	const fromIterable = iterable => {
		object(iterable, "the iterable")
		let method = iterable[Symbol.asyncIterator], sync = false
		if (method === undefined || method === null) method = iterable[Symbol.iterator], sync = true
		if (typeof method !== "function") throw new TypeError("not iterable")
		let iterator = object(apply(method, iterable, []), "the iterator")
		if (sync) {
			const inner = iterator
			iterator = (async function*() { yield* {[Symbol.iterator]: () => inner} })()
		}
		const next = iterator.next
		const s = createReadable()
		setupDefault(s, () => {}, () => {
			let p
			try { p = resolved(apply(next, iterator, [])) } catch (e) { return rejected(e) }
			return map(p, r => {
				if (object(r, "the result of next").done) defaultClose(s.controller)
				else defaultEnqueue(s.controller, r.value)
			})
		}, reason => {
			let p
			try {
				const f = iterator.return
				if (f === undefined || f === null) return resolved()
				p = resolved(apply(f, iterator, [reason]))
			} catch (e) { return rejected(e) }
			return map(p, r => { object(r, "the result of return") })
		}, 0, undefined)
		return s.self
	}

	// ---- Tee.

	const defaultTee = (s, copy) => {
		const reader = initReader(s, false)
		let reading = false, again = false
		const canceled = [false, false], reasons = [], branch = []
		const cancelled = deferred()
		const pull = () => {
			if (reading) { again = true; return resolved() }
			reading = true
			readerRead(reader, {
				chunk: value => P.microtask(() => {
					again = false
					const second = copy && !canceled[1] ? copy(value) : value
					if (!canceled[0]) defaultEnqueue(branch[0].controller, value)
					if (!canceled[1]) defaultEnqueue(branch[1].controller, second)
					reading = false
					if (again) pull()
				}),
				close: () => {
					reading = false
					for (let i = 0; i < 2; i++) if (!canceled[i]) defaultClose(branch[i].controller)
					if (!canceled[0] || !canceled[1]) cancelled.resolve()
				},
				error: () => { reading = false },
			})
			return resolved()
		}
		for (let i = 0; i < 2; i++) {
			const b = branch[i] = createReadable()
			setupDefault(b, () => {}, pull, reason => {
				canceled[i] = true, reasons[i] = reason
				if (canceled[1 - i]) cancelled.resolve(cancelStream(s, [reasons[0], reasons[1]]))
				return cancelled.promise
			}, 1, undefined)
		}
		upon(reader.closed.promise, () => {}, e => {
			defaultError(branch[0].controller, e), defaultError(branch[1].controller, e)
			if (!canceled[0] || !canceled[1]) cancelled.resolve()
		})
		return [branch[0].self, branch[1].self]
	}

	const byteTee = s => {
		let reader = initReader(s, false)
		let reading = false
		const again = [false, false], canceled = [false, false], reasons = [], branch = []
		const cancelled = deferred()
		const c = i => branch[i].controller
		const finish = () => { if (!canceled[0] || !canceled[1]) cancelled.resolve() }
		const forward = r => upon(r.closed.promise, () => {}, e => {
			if (r !== reader) return
			byteError(c(0), e), byteError(c(1), e)
			finish()
		})
		const cloneOrFail = view => {
			try { return new Uint8Array(view.buffer.slice(view.byteOffset, view.byteOffset + view.byteLength)) } catch (e) {
				byteError(c(0), e), byteError(c(1), e)
				cancelled.resolve(cancelStream(s, e))
				return null
			}
		}
		const next = () => {
			if (again[0]) pulls[0]()
			else if (again[1]) pulls[1]()
		}
		const readDefault = () => {
			if (reader.byob) {
				releaseReader(reader)
				reader = initReader(s, false)
				forward(reader)
			}
			readerRead(reader, {
				chunk: chunk => P.microtask(() => {
					again[0] = again[1] = false
					let second = chunk
					if (!canceled[0] && !canceled[1] && (second = cloneOrFail(chunk)) === null) return
					if (!canceled[0]) byteEnqueue(c(0), chunk)
					if (!canceled[1]) byteEnqueue(c(1), second)
					reading = false
					next()
				}),
				close: () => {
					reading = false
					for (let i = 0; i < 2; i++) {
						if (!canceled[i]) byteClose(c(i))
						if (c(i).pullIntos.length > 0) respond(c(i), 0)
					}
					finish()
				},
				error: () => { reading = false },
			})
		}
		const readByob = (view, i) => {
			if (!reader.byob) {
				releaseReader(reader)
				reader = initReader(s, true)
				forward(reader)
			}
			const other = 1 - i
			byobRead(reader, view, 1, {
				chunk: chunk => P.microtask(() => {
					again[0] = again[1] = false
					if (!canceled[other]) {
						const copy = cloneOrFail(chunk)
						if (copy === null) return
						if (!canceled[i]) respondWithNewView(c(i), chunk)
						byteEnqueue(c(other), copy)
					} else if (!canceled[i]) respondWithNewView(c(i), chunk)
					reading = false
					next()
				}),
				close: chunk => {
					reading = false
					if (!canceled[i]) byteClose(c(i))
					if (!canceled[other]) byteClose(c(other))
					if (chunk !== undefined) {
						if (!canceled[i]) respondWithNewView(c(i), chunk)
						if (!canceled[other] && c(other).pullIntos.length > 0) respond(c(other), 0)
					}
					finish()
				},
				error: () => { reading = false },
			})
		}
		const pulls = [0, 1].map(i => () => {
			if (reading) { again[i] = true; return resolved() }
			reading = true
			again[i] = false
			const request = c(i).self.byobRequest
			if (request === null) readDefault()
			else readByob(request.view, i)
			return resolved()
		})
		for (let i = 0; i < 2; i++) {
			const b = branch[i] = createReadable()
			setupBytes(b, () => {}, pulls[i], reason => {
				canceled[i] = true, reasons[i] = reason
				if (canceled[1 - i]) cancelled.resolve(cancelStream(s, [reasons[0], reasons[1]]))
				return cancelled.promise
			}, 0, undefined)
		}
		forward(reader)
		return [branch[0].self, branch[1].self]
	}

	// ---- Writable streams.

	const writableState = self => {
		const s = {state: "writable", error: undefined, writer: null, controller: null, inFlightWrite: null, closeRequest: null,
			inFlightClose: null, pendingAbort: null, writeRequests: [], backpressure: false, self}
		writables.set(self, s)
		return s
	}
	const closeQueued = s => s.closeRequest !== null || s.inFlightClose !== null
	const startErroring = (s, reason) => {
		s.state = "erroring", s.error = reason
		if (s.writer) rejectReady(s.writer, reason)
		if (s.inFlightWrite === null && s.inFlightClose === null && s.controller.started) finishErroring(s)
	}
	const finishErroring = s => {
		s.state = "errored"
		resetQueue(s.controller)
		for (const d of s.writeRequests.splice(0)) d.reject(s.error)
		const abort = s.pendingAbort
		if (abort === null) return rejectClose(s)
		s.pendingAbort = null
		if (abort.wasErroring) {
			abort.done.reject(s.error)
			return rejectClose(s)
		}
		const c = s.controller
		const p = c.abortAlgorithm(abort.reason)
		clearSink(c)
		upon(p, () => { abort.done.resolve(), rejectClose(s) }, e => { abort.done.reject(e), rejectClose(s) })
	}
	const rejectClose = s => {
		if (s.closeRequest !== null) s.closeRequest.reject(s.error), s.closeRequest = null
		if (s.writer) s.writer.closed.reject(s.error)
	}
	const dealWithRejection = (s, e) => {
		if (s.state === "writable") startErroring(s, e)
		else if (s.state === "erroring") finishErroring(s)
	}
	const abortStream = (s, reason) => {
		if (s.state === "closed" || s.state === "errored") return resolved()
		s.controller.abortController.abort(reason)
		if (s.state === "closed" || s.state === "errored") return resolved()
		if (s.pendingAbort !== null) return s.pendingAbort.done.promise
		const wasErroring = s.state === "erroring"
		if (wasErroring) reason = undefined
		const d = deferred()
		s.pendingAbort = {done: d, reason, wasErroring}
		if (!wasErroring) startErroring(s, reason)
		return d.promise
	}
	const closeWritable = s => {
		if (s.state === "closed" || s.state === "errored") return rejected(new TypeError("the stream is closed"))
		const d = deferred()
		s.closeRequest = d
		if (s.writer && s.backpressure && s.state === "writable") s.writer.ready.resolve()
		const c = s.controller
		enqueueSized(c, closeMark, 0)
		advance(c)
		return d.promise
	}
	const updateBackpressure = (s, backpressure) => {
		const w = s.writer
		if (w && backpressure !== s.backpressure) {
			if (backpressure) w.ready = deferred()
			else w.ready.resolve()
		}
		s.backpressure = backpressure
	}
	const rejectReady = (w, e) => {
		if (w.ready.state === 0) w.ready.reject(e)
		else w.ready = failed(e)
	}
	const rejectClosed = (w, e) => {
		if (w.closed.state === 0) w.closed.reject(e)
		else w.closed = failed(e)
	}

	const closeMark = {}
	const clearSink = c => { c.writeAlgorithm = c.closeAlgorithm = c.abortAlgorithm = c.size = undefined }
	const writableDesired = c => c.hwm - c.total
	const errorIfNeeded = (c, e) => {
		if (c.stream.state !== "writable") return
		clearSink(c)
		startErroring(c.stream, e)
	}
	const advance = c => {
		const s = c.stream
		if (!c.started || s.inFlightWrite !== null) return
		if (s.state === "erroring") return finishErroring(s)
		if (length(c) === 0) return
		const value = c.queue[c.head].value
		if (value === closeMark) {
			s.inFlightClose = s.closeRequest, s.closeRequest = null
			dequeueSized(c)
			const p = c.closeAlgorithm()
			clearSink(c)
			upon(p, () => {
				s.inFlightClose.resolve(), s.inFlightClose = null
				if (s.state === "erroring") {
					s.error = undefined
					if (s.pendingAbort !== null) s.pendingAbort.done.resolve(), s.pendingAbort = null
				}
				s.state = "closed"
				if (s.writer) s.writer.closed.resolve()
			}, e => {
				s.inFlightClose.reject(e), s.inFlightClose = null
				if (s.pendingAbort !== null) s.pendingAbort.done.reject(e), s.pendingAbort = null
				dealWithRejection(s, e)
			})
		} else {
			s.inFlightWrite = s.writeRequests.shift()
			upon(c.writeAlgorithm(value), () => {
				s.inFlightWrite.resolve(), s.inFlightWrite = null
				const state = s.state
				dequeueSized(c)
				if (!closeQueued(s) && state === "writable") updateBackpressure(s, writableDesired(c) <= 0)
				advance(c)
			}, e => {
				if (s.state === "writable") clearSink(c)
				s.inFlightWrite.reject(e), s.inFlightWrite = null
				dealWithRejection(s, e)
			})
		}
	}
	const setupWritable = (s, start, write, close, abort, hwm, size) => {
		const self = Object.create(WritableStreamDefaultController.prototype)
		const c = {self, stream: s, queue: [], head: 0, total: 0, hwm, size, started: false, writeAlgorithm: write,
			closeAlgorithm: close, abortAlgorithm: abort, abortController: new AbortController}
		controllers.set(self, c)
		s.controller = c
		updateBackpressure(s, writableDesired(c) <= 0)
		upon(resolved(start(self)), () => {
			c.started = true
			advance(c)
		}, e => {
			c.started = true
			dealWithRejection(s, e)
		})
	}
	const write = (w, chunk) => {
		const s = w.stream
		const c = s.controller
		let size = 1
		if (c.size) {
			try { size = Number(apply(c.size, undefined, [chunk])) } catch (e) { errorIfNeeded(c, e), size = 1 }
		}
		if (w.stream !== s) return rejected(new TypeError("the writer was released"))
		if (s.state === "errored") return rejected(s.error)
		if (closeQueued(s) || s.state === "closed") return rejected(new TypeError("the stream is closing or closed"))
		if (s.state === "erroring") return rejected(s.error)
		const d = deferred()
		s.writeRequests.push(d)
		try {
			enqueueSized(c, chunk, size)
			if (!closeQueued(s) && s.state === "writable") updateBackpressure(s, writableDesired(c) <= 0)
			advance(c)
		} catch (e) { errorIfNeeded(c, e) }
		return d.promise
	}

	const initWriter = (w, s) => {
		if (s.writer !== null) throw new TypeError("the stream is locked")
		w.stream = s
		s.writer = w
		const state = s.state
		w.ready = state === "writable" ? !closeQueued(s) && s.backpressure ? deferred() : done() :
			state === "closed" ? done() : failed(s.error)
		w.closed = state === "closed" ? done() : state === "errored" ? failed(s.error) : deferred()
		return w
	}
	const releaseWriter = w => {
		const s = w.stream
		const e = new TypeError("the writer was released")
		rejectReady(w, e)
		rejectClosed(w, e)
		s.writer = null, w.stream = null
	}

	class WritableStream {
		constructor(sink = undefined, strategy = {}) {
			if (sink !== undefined && (sink === null || typeof sink !== "object" && typeof sink !== "function"))
				throw new TypeError("the sink is not an object")
			const st = strategyOf(strategy)
			const src = sink ?? {}
			const abort = callable(src.abort, "abort")
			const close = callable(src.close, "close")
			const start = callable(src.start, "start")
			const type = src.type
			const writeMethod = callable(src.write, "write")
			if (type !== undefined) throw new RangeError("a sink has no type")
			const hwm = highWaterMark(st, 1)
			const s = writableState(this)
			setupWritable(s, c => start === undefined ? undefined : apply(start, src, [c]),
				writeMethod === undefined ? () => resolved() : chunk => {
					try { return resolved(apply(writeMethod, src, [chunk, s.controller.self])) } catch (e) { return rejected(e) }
				}, algorithm(src, close), algorithm(src, abort), hwm, st.size)
		}
		get locked() { return of(writables, this).writer !== null }
		abort(reason = undefined) {
			const s = writables.get(this)
			if (!s) return rejected(new TypeError("Illegal invocation"))
			if (s.writer !== null) return rejected(new TypeError("the stream is locked"))
			return abortStream(s, reason)
		}
		close() {
			const s = writables.get(this)
			if (!s) return rejected(new TypeError("Illegal invocation"))
			if (s.writer !== null) return rejected(new TypeError("the stream is locked"))
			if (closeQueued(s)) return rejected(new TypeError("the stream is closing"))
			return closeWritable(s)
		}
		getWriter() { return new WritableStreamDefaultWriter(of(writables, this).self) }
	}
	class WritableStreamDefaultController {
		constructor() { throw new TypeError("Illegal constructor") }
		get signal() { return of(controllers, this).abortController.signal }
		error(e = undefined) { errorIfNeeded(of(controllers, this), e) }
	}
	const writerOf = o => {
		const w = writers.get(o)
		if (!w) return [null, new TypeError("Illegal invocation")]
		if (!w.stream) return [null, new TypeError("the writer has no stream")]
		return [w, null]
	}
	class WritableStreamDefaultWriter {
		constructor(stream) {
			writers.set(this, initWriter({stream: null, ready: null, closed: null}, of(writables, stream)))
		}
		get closed() {
			const w = writers.get(this)
			return w ? w.closed.promise : rejected(new TypeError("Illegal invocation"))
		}
		get desiredSize() {
			const w = of(writers, this)
			const s = w.stream
			if (!s) throw new TypeError("the writer has no stream")
			return s.state === "errored" || s.state === "erroring" ? null : s.state === "closed" ? 0 : writableDesired(s.controller)
		}
		get ready() {
			const w = writers.get(this)
			return w ? w.ready.promise : rejected(new TypeError("Illegal invocation"))
		}
		abort(reason = undefined) {
			const [w, e] = writerOf(this)
			return e ? rejected(e) : abortStream(w.stream, reason)
		}
		close() {
			const [w, e] = writerOf(this)
			if (e) return rejected(e)
			if (closeQueued(w.stream)) return rejected(new TypeError("the stream is closing"))
			return closeWritable(w.stream)
		}
		releaseLock() {
			const w = of(writers, this)
			if (w.stream) releaseWriter(w)
		}
		write(chunk = undefined) {
			const [w, e] = writerOf(this)
			return e ? rejected(e) : write(w, chunk)
		}
	}

	// ---- Piping.

	const pipeOptions = options => {
		const o = dictionary(options, "the options")
		const preventAbort = !!o.preventAbort
		const preventCancel = !!o.preventCancel
		const preventClose = !!o.preventClose
		const signal = o.signal
		if (signal !== undefined) {
			if (!(signal instanceof AbortSignal)) throw new TypeError("signal is not an AbortSignal")
			signal.aborted // throws for a foreign object
		}
		return {preventAbort, preventCancel, preventClose, signal}
	}
	const pipe = (source, dest, {preventAbort, preventCancel, preventClose, signal}) => {
		const reader = initReader(source, false)
		const writer = initWriter({stream: null, ready: null, closed: null}, dest)
		source.disturbed = true
		let shuttingDown = false, currentWrite = resolved()
		const result = deferred()

		const writesDone = () => {
			const old = currentWrite
			const again = () => old !== currentWrite ? writesDone() : undefined
			return map(currentWrite, again, again)
		}
		const finalize = (bad, e) => {
			releaseWriter(writer)
			releaseReader(reader)
			if (signal) P.remove.call(signal, "abort", abort)
			if (bad) result.reject(e)
			else result.resolve()
		}
		const shutdown = (action, bad, e) => {
			if (shuttingDown) return
			shuttingDown = true
			const act = () => {
				if (!action) return finalize(bad, e)
				upon(action(), () => finalize(bad, e), err => finalize(true, err))
			}
			if (dest.state === "writable" && !closeQueued(dest)) upon(writesDone(), act)
			else act()
		}
		const abort = () => {
			const e = signal.reason
			const actions = []
			if (!preventAbort) actions.push(() => dest.state === "writable" ? abortStream(dest, e) : resolved())
			if (!preventCancel) actions.push(() => source.state === "readable" ? cancelStream(source, e) : resolved())
			shutdown(() => {
				const d = deferred()
				const all = actions.map(f => f())
				let left = all.length
				if (left === 0) d.resolve()
				for (const p of all) upon(p, () => { if (--left === 0) d.resolve() }, d.reject)
				return d.promise
			}, true, e)
		}
		// move moves one chunk and tells whether all is done.
		const move = () => {
			if (shuttingDown) return resolved(true)
			return map(writer.ready.promise, () => new Promise((resolve, reject) => {
				if (shuttingDown) return resolve(true)
				readerRead(reader, {
					chunk: chunk => {
						// The sink does not run inside the enqueue of the source.
						currentWrite = map(map(resolved(), () => write(writer, chunk)), undefined, () => {})
						resolve(false)
					},
					close: () => resolve(true),
					error: reject,
				})
			}))
		}
		const loop = () => upon(move(), finished => { if (!finished) loop() }, () => {})

		if (signal !== undefined) {
			if (signal.aborted) {
				abort()
				return result.promise
			}
			P.add.call(signal, "abort", abort)
		}
		// Errors and closing go from one end to the other.
		const watch = (stream, promise, state, then_) => {
			if (stream.state === state) then_()
			else if (state === "errored") upon(promise, () => {}, then_)
			else upon(promise, then_, () => {})
		}
		watch(source, reader.closed.promise, "errored", () =>
			shutdown(preventAbort ? null : () => abortStream(dest, source.error), true, source.error))
		watch(dest, writer.closed.promise, "errored", () =>
			shutdown(preventCancel ? null : () => cancelStream(source, dest.error), true, dest.error))
		watch(source, reader.closed.promise, "closed", () => shutdown(preventClose ? null : () => {
			if (closeQueued(dest) || dest.state === "closed") return resolved()
			if (dest.state === "errored") return rejected(dest.error)
			return closeWritable(dest)
		}))
		if (closeQueued(dest) || dest.state === "closed") {
			const e = new TypeError("the destination is closing or closed")
			shutdown(preventCancel ? null : () => cancelStream(source, e), true, e)
		}
		loop()
		return result.promise
	}

	// ---- Transform streams.

	const setBackpressure = (t, backpressure) => {
		t.backpressureChange?.resolve()
		t.backpressureChange = deferred()
		t.backpressure = backpressure
	}
	const unblock = t => { if (t.backpressure) setBackpressure(t, false) }
	const clearTransform = c => { c.transform = c.flush = c.cancel = undefined }
	const transformError = (t, e) => {
		defaultError(t.readable.controller, e)
		errorWritableAndUnblock(t, e)
	}
	const errorWritableAndUnblock = (t, e) => {
		clearTransform(t.controller)
		errorIfNeeded(t.writable.controller, e)
		unblock(t)
	}
	const transformEnqueue = (t, chunk) => {
		const rc = t.readable.controller
		if (!canClose(rc)) throw new TypeError("the readable side takes no chunks")
		try { defaultEnqueue(rc, chunk) } catch (e) {
			errorWritableAndUnblock(t, e)
			throw t.readable.error
		}
		const backpressure = !shouldPull(rc)
		if (backpressure !== t.backpressure) setBackpressure(t, true)
	}
	const performTransform = (t, chunk) => map(t.controller.transform(chunk), undefined, e => { transformError(t, e); throw e })
	// finishing is what closing, aborting and canceling share.
	const finishing = (t, run, ok, bad) => {
		const c = t.controller
		if (c.finishing) return c.finishing.promise
		const d = c.finishing = deferred()
		const p = run()
		clearTransform(c)
		upon(p, () => ok(d), e => bad(d, e))
		return d.promise
	}
	const flushed = (t, d, then_) => {
		if (t.readable.state === "errored") d.reject(t.readable.error)
		else then_(), d.resolve()
	}
	const sinkAbort = (t, reason) => finishing(t, () => t.controller.cancel(reason),
		d => flushed(t, d, () => defaultError(t.readable.controller, reason)),
		(d, e) => { defaultError(t.readable.controller, e), d.reject(e) })
	const sinkClose = t => finishing(t, () => t.controller.flush(),
		d => flushed(t, d, () => defaultClose(t.readable.controller)),
		(d, e) => { defaultError(t.readable.controller, e), d.reject(e) })
	const sourceCancel = (t, reason) => finishing(t, () => t.controller.cancel(reason), d => {
		if (t.writable.state === "errored") d.reject(t.writable.error)
		else errorIfNeeded(t.writable.controller, reason), unblock(t), d.resolve()
	}, (d, e) => { errorIfNeeded(t.writable.controller, e), unblock(t), d.reject(e) })

	// setupTransform builds the two sides. make gives the algorithms of the
	// transformer and start runs it.
	const setupTransform = (self, make, start, writableHWM, writableSize, readableHWM, readableSize) => {
		const t = {backpressure: undefined, backpressureChange: null}
		transforms.set(self, t)
		const startDone = deferred()
		const startAlgorithm = () => startDone.promise
		const w = writableState(Object.create(WritableStream.prototype))
		t.writable = w
		setupWritable(w, startAlgorithm, chunk => {
			if (!t.backpressure) return performTransform(t, chunk)
			return map(t.backpressureChange.promise, () => {
				if (w.state === "erroring") throw w.error
				return performTransform(t, chunk)
			})
		}, () => sinkClose(t), reason => sinkAbort(t, reason), writableHWM, writableSize)
		const r = createReadable()
		t.readable = r
		setupDefault(r, startAlgorithm, () => {
			setBackpressure(t, false)
			return t.backpressureChange.promise
		}, reason => sourceCancel(t, reason), readableHWM, readableSize)
		setBackpressure(t, true)
		const cs = Object.create(TransformStreamDefaultController.prototype)
		const c = {stream: t, self: cs, finishing: null, transform: undefined, flush: undefined, cancel: undefined}
		controllers.set(cs, c)
		t.controller = c
		Object.assign(c, make(t, cs))
		startDone.resolve(start(cs))
	}

	class TransformStream {
		constructor(transformer = undefined, writableStrategy = {}, readableStrategy = {}) {
			if (transformer !== undefined && transformer !== null && typeof transformer !== "object" && typeof transformer !== "function")
				throw new TypeError("the transformer is not an object")
			const ws = strategyOf(writableStrategy), rs = strategyOf(readableStrategy)
			const self = transformer ?? {}
			const cancel = callable(self.cancel, "cancel")
			const flush = callable(self.flush, "flush")
			const readableType = self.readableType
			const start = callable(self.start, "start")
			const transform = callable(self.transform, "transform")
			const writableType = self.writableType
			if (readableType !== undefined || writableType !== undefined) throw new RangeError("a transformer has no types")
			const rhwm = highWaterMark(rs, 0), whwm = highWaterMark(ws, 1)
			const rsize = rs.size && (chunk => Number(apply(rs.size, undefined, [chunk])))
			setupTransform(this, (t, cs) => ({
				transform: transform === undefined ? chunk => {
					try { transformEnqueue(t, chunk); return resolved() } catch (e) { return rejected(e) }
				} : chunk => {
					try { return resolved(apply(transform, self, [chunk, cs])) } catch (e) { return rejected(e) }
				},
				flush: flush === undefined ? () => resolved() : () => {
					try { return resolved(apply(flush, self, [cs])) } catch (e) { return rejected(e) }
				},
				cancel: algorithm(self, cancel),
			}), c => start === undefined ? undefined : apply(start, self, [c]), whwm, ws.size, rhwm, rsize)
		}
		get readable() { return of(transforms, this).readable.self }
		get writable() { return of(transforms, this).writable.self }
	}
	const transformControllerOf = o => {
		const c = controllers.get(o)
		if (!c || c.finishing === undefined) throw new TypeError("Illegal invocation")
		return c
	}
	class TransformStreamDefaultController {
		constructor() { throw new TypeError("Illegal constructor") }
		get desiredSize() { return desired(transformControllerOf(this).stream.readable) }
		enqueue(chunk = undefined) { transformEnqueue(transformControllerOf(this).stream, chunk) }
		error(reason = undefined) { transformError(transformControllerOf(this).stream, reason) }
		terminate() {
			const t = transformControllerOf(this).stream
			defaultClose(t.readable.controller)
			errorWritableAndUnblock(t, new TypeError("the stream was terminated"))
		}
	}

	// ---- Queuing strategies.

	const sizes = new WeakMap
	const bytesSize = {size(chunk) { return chunk.byteLength }}.size
	const countSize = {size() { return 1 }}.size
	const strategy = (name, size) => ({[name]: class {
		constructor(init) {
			if (init === null || typeof init !== "object" && typeof init !== "function") throw new TypeError("a strategy needs a highWaterMark")
			const h = init.highWaterMark
			if (h === undefined) throw new TypeError("a strategy needs a highWaterMark")
			sizes.set(this, Number(h))
		}
		get highWaterMark() { return of(sizes, this) }
		get size() { of(sizes, this); return size }
	}})[name]
	const ByteLengthQueuingStrategy = strategy("ByteLengthQueuingStrategy", bytesSize)
	const CountQueuingStrategy = strategy("CountQueuingStrategy", countSize)

	// ---- What the other modules need.

	// create makes a byte stream, as the bodies of fetch and blobs are.
	const create = (source, hwm = 0) => new ReadableStream({type: "bytes", ...source}, {highWaterMark: hwm})
	// readAll reads a stream of byte arrays to its end.
	const readAll = stream => new Promise((resolve, reject) => {
		const reader = initReader(of(readables, stream), false)
		const chunks = []
		let size = 0
		const next = () => readerRead(reader, {
			chunk: value => {
				if (!(value instanceof Uint8Array)) return reject(new TypeError("a chunk is not a Uint8Array"))
				if (value.length) chunks.push(value.slice())
				if ((size += value.length) > 64 << 20) return reject(new TypeError("the body is too large"))
				P.microtask(next)
			},
			close: () => {
				const all = new Uint8Array(size)
				let at = 0
				for (const chunk of chunks) all.set(chunk, at), at += chunk.length
				resolve(all)
			},
			error: reject,
		})
		next()
	})

	// transformStream is a TransformStream of the platform: transform and flush
	// enqueue with enqueue and may give a promise or throw.
	const transformStream = (self, transform, flush, cancel = () => {}) => setupTransform(self, t => ({
		transform: chunk => {
			try { return resolved(transform(chunk, c => transformEnqueue(t, c))) } catch (e) { return rejected(e) }
		},
		flush: () => {
			try { return resolved(flush(c => transformEnqueue(t, c))) } catch (e) { return rejected(e) }
		},
		cancel: reason => resolved(cancel(reason)),
	}), () => {}, 1, undefined, 0, undefined)

	const classes = [ReadableStream, ReadableStreamDefaultReader, ReadableStreamBYOBReader, ReadableStreamDefaultController,
		ReadableByteStreamController, ReadableStreamBYOBRequest, WritableStream, WritableStreamDefaultWriter,
		WritableStreamDefaultController, TransformStream, TransformStreamDefaultController, ByteLengthQueuingStrategy, CountQueuingStrategy]
	const globals = {}
	for (const C of classes) globals[C.name] = P.finish(C)
	return {
		globals, create, readAll, transformStream,
		pair: stream => {
			const t = of(transforms, stream)
			return [t.readable.self, t.writable.self]
		},
		// tee is for the clone of a body, whose second branch gets copies.
		tee: (stream, copy) => {
			const s = of(readables, stream)
			return s.controller.bytes ? byteTee(s) : defaultTee(s, copy)
		},
		is: v => readables.has(v),
		locked: s => locked(of(readables, s)),
		disturbed: s => of(readables, s).disturbed,
		// consume marks a stream as used up, as reading it all would: disturbed
		// and locked.
		consume: s => {
			const state = of(readables, s)
			state.disturbed = true
			if (!locked(state)) initReader(state, false)
		},
		// proxy gives a new stream with the chunks of one, which is used up.
		proxy: stream => {
			const through = new TransformStream
			const [readable, writable] = [of(transforms, through).readable.self, of(transforms, through).writable.self]
			quiet(pipe(of(readables, stream), of(writables, writable), {}))
			return readable
		},
		error: (s, e) => {
			const c = of(readables, s).controller
			if (c.bytes) byteError(c, e)
			else defaultError(c, e)
		},
	}
})
