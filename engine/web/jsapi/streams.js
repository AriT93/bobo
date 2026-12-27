// Readable streams with a default reader, from the Streams Standard. There are
// no byte streams, writable or transform streams and so no piping.
((n, load, P) => {
	"use strict"
	const {Promise, TypeError, RangeError, Uint8Array, WeakMap, of} = P
	const streams = new WeakMap, readers = new WeakMap, controllers = new WeakMap

	const deferred = () => {
		let resolve, reject
		const promise = new Promise((a, b) => { resolve = a, reject = b })
		return {promise, resolve, reject}
	}
	const handled = d => (d.promise.catch(() => {}), d)

	// A stream: state, queue, the reader and the source.
	function setup(s, source, highWaterMark, size) {
		Object.assign(s, {state: "readable", disturbed: false, error: undefined, reader: null, queue: [], head: 0, total: 0,
			highWaterMark, size, source, started: false, pulling: false, again: false, closing: false})
		const c = Object.create(ReadableStreamDefaultController.prototype)
		controllers.set(c, s)
		s.controller = c
		const start = source.start === undefined ? undefined : source.start.call(source.self, c)
		Promise.resolve(start).then(() => { s.started = true, pull(s) }, e => fail(s, e))
	}
	const desired = s => s.state === "errored" ? null : s.state === "closed" ? 0 : s.highWaterMark - s.total
	const waiting = s => s.reader !== null && s.reader.reads.length > 0
	function pull(s) {
		if (!s.started || s.state !== "readable" || s.closing || !s.source.pull || !(waiting(s) || desired(s) > 0)) return
		if (s.pulling) { s.again = true; return }
		s.pulling = true
		let p
		try { p = Promise.resolve(s.source.pull.call(s.source.self, s.controller)) } catch (e) { p = Promise.reject(e) }
		p.then(() => {
			s.pulling = false
			if (s.again) s.again = false, pull(s)
		}, e => fail(s, e))
	}
	function take(s) {
		const item = s.queue[s.head]
		s.queue[s.head++] = undefined
		if (s.head > 32 && s.head * 2 > s.queue.length) s.queue = s.queue.slice(s.head), s.head = 0
		s.total -= item.size
		if (s.head === s.queue.length) s.queue = [], s.head = 0, s.total = 0
		return item.value
	}
	const empty = s => s.head === s.queue.length
	function shut(s) {
		s.state = "closed"
		const r = s.reader
		if (!r) return
		for (const d of r.reads.splice(0)) d.resolve({value: undefined, done: true})
		r.closed.resolve()
	}
	function fail(s, e) {
		if (s.state !== "readable") return
		s.state = "errored", s.error = e, s.queue = [], s.head = 0, s.total = 0
		const r = s.reader
		if (!r) return
		r.closed.reject(e)
		for (const d of r.reads.splice(0)) d.reject(e)
	}
	function put(s, chunk) {
		if (waiting(s)) s.reader.reads.shift().resolve({value: chunk, done: false})
		else {
			let size = 1
			try {
				if (s.size) size = +s.size(chunk)
				if (!(size >= 0 && size < Infinity)) throw new RangeError("a bad chunk size")
			} catch (e) { fail(s, e); throw e }
			s.queue.push({value: chunk, size})
			s.total += size
		}
		pull(s)
	}
	function cancel(s, reason) {
		s.disturbed = true
		if (s.state === "closed") return Promise.resolve()
		if (s.state === "errored") return Promise.reject(s.error)
		s.queue = [], s.head = 0, s.total = 0
		shut(s)
		try {
			return Promise.resolve(s.source.cancel?.call(s.source.self, reason)).then(() => {})
		} catch (e) { return Promise.reject(e) }
	}
	function read(s, d) {
		s.disturbed = true
		if (!empty(s)) {
			const value = take(s)
			if (s.closing && empty(s)) shut(s)
			else pull(s)
			d.resolve({value, done: false})
		} else if (s.state === "closed") d.resolve({value: undefined, done: true})
		else if (s.state === "errored") d.reject(s.error)
		else s.reader.reads.push(d), pull(s)
	}

	class ReadableStreamDefaultController {
		constructor() { throw new TypeError("Illegal constructor") }
		get desiredSize() { return desired(of(controllers, this)) }
		close() {
			const s = of(controllers, this)
			if (s.closing || s.state !== "readable") throw new TypeError("the stream cannot be closed")
			s.closing = true
			if (empty(s)) shut(s)
		}
		enqueue(chunk) {
			const s = of(controllers, this)
			if (s.closing || s.state !== "readable") throw new TypeError("the stream takes no chunks")
			put(s, chunk)
		}
		error(e) { fail(of(controllers, this), e) }
	}

	class ReadableStreamDefaultReader {
		constructor(stream) {
			const s = of(streams, stream)
			if (s.reader) throw new TypeError("the stream is locked")
			const r = {s, reads: [], closed: handled(deferred())}
			readers.set(this, r)
			s.reader = r
			if (s.state === "closed") r.closed.resolve()
			else if (s.state === "errored") r.closed.reject(s.error)
		}
		read() {
			const r = readers.get(this)
			if (!r?.s) return Promise.reject(new TypeError("the reader has no stream"))
			const d = deferred()
			read(r.s, d)
			return d.promise
		}
		releaseLock() {
			const r = of(readers, this)
			if (!r.s) return
			const e = new TypeError("the reader was released")
			for (const d of r.reads.splice(0)) d.reject(e)
			if (r.s.state !== "readable") r.closed = handled(deferred())
			r.closed.reject(e)
			r.s.reader = null, r.s = null
		}
		cancel(reason) {
			const r = readers.get(this)
			if (!r?.s) return Promise.reject(new TypeError("the reader has no stream"))
			return cancel(r.s, reason)
		}
		get closed() {
			const r = readers.get(this)
			return r ? r.closed.promise : Promise.reject(new TypeError("Illegal invocation"))
		}
	}

	const convert = source => {
		if (source === undefined) return {}
		if (source === null || typeof source !== "object") throw new TypeError("the source is not an object")
		const {cancel, pull, start, type, autoAllocateChunkSize} = source
		if (type !== undefined && `${type}` !== "bytes") throw new TypeError("a bad type of source")
		for (const f of [cancel, pull, start])
			if (f !== undefined && typeof f !== "function") throw new TypeError("a member of the source is not a function")
		return {self: source, cancel, pull, start, autoAllocateChunkSize}
	}

	class ReadableStream {
		constructor(source, strategy = {}) {
			const src = convert(source)
			const {size, highWaterMark = 1} = strategy ?? {}
			const hwm = +highWaterMark
			if (!(hwm >= 0)) throw new RangeError("a bad high water mark")
			if (size !== undefined && typeof size !== "function") throw new TypeError("size is not a function")
			const s = {}
			streams.set(this, s)
			setup(s, src, hwm, size)
		}
		get locked() { return of(streams, this).reader !== null }
		cancel(reason) {
			const s = streams.get(this)
			if (!s) return Promise.reject(new TypeError("Illegal invocation"))
			if (s.reader) return Promise.reject(new TypeError("the stream is locked"))
			return cancel(s, reason)
		}
		getReader(options) {
			if (options?.mode !== undefined) throw new TypeError("byte streams are not supported")
			return new ReadableStreamDefaultReader(this)
		}
		tee() { return tee(this) }
		values(options) {
			const reader = new ReadableStreamDefaultReader(this)
			const preventCancel = !!options?.preventCancel
			let ongoing = null, done = false
			const step = f => (ongoing = ongoing ? ongoing.then(f, f) : f())
			return Object.create(iterator, {
				next: {value: () => step(() => done ? Promise.resolve({value: undefined, done: true}) : reader.read().then(v => {
					if (v.done) done = true, reader.releaseLock()
					return v
				}, e => { done = true, reader.releaseLock(); throw e }))},
				return: {value: value => step(() => {
					if (done) return Promise.resolve({value, done: true})
					done = true
					const p = preventCancel ? Promise.resolve() : reader.cancel(value)
					reader.releaseLock()
					return p.then(() => ({value, done: true}))
				})},
			})
		}
	}
	const iterator = Object.create(Object.getPrototypeOf(Object.getPrototypeOf(async function*() {}).prototype))
	Object.defineProperty(ReadableStream.prototype, Symbol.asyncIterator, {value: ReadableStream.prototype.values, writable: true, configurable: true})

	function tee(stream, copy) {
		const reader = new ReadableStreamDefaultReader(stream)
		let reading = false, again = false
		const canceled = [false, false], reasons = [], out = [], c = []
		const all = deferred()
		const pullBoth = () => {
			if (reading) { again = true; return Promise.resolve() }
			reading = true
			reader.read().then(({value, done}) => P.microtask(() => {
				reading = false
				if (done) {
					for (let i = 0; i < 2; i++) if (!canceled[i] && !c[i].closing) c[i].closing = true, empty(c[i]) && shut(c[i])
					if (!canceled[0] || !canceled[1]) all.resolve()
					return
				}
				again = false
				for (let i = 0; i < 2; i++)
					if (!canceled[i] && c[i].state === "readable") put(c[i], i && copy ? copy(value) : value)
				if (again) again = false, pullBoth()
			}), () => { reading = false })
			return Promise.resolve()
		}
		for (let i = 0; i < 2; i++) {
			out[i] = new ReadableStream({pull: pullBoth, cancel: reason => {
				canceled[i] = true, reasons[i] = reason
				if (canceled[1 - i]) all.resolve(cancel(of(streams, stream), reasons))
				return all.promise
			}})
			c[i] = of(streams, out[i])
		}
		reader.closed.catch(e => {
			fail(c[0], e), fail(c[1], e)
			if (!canceled[0] || !canceled[1]) all.resolve()
		})
		return out
	}

	// What the bodies of fetch need.
	const create = (source, highWaterMark = 0) => new ReadableStream(source, {highWaterMark})
	// readAll reads a stream of byte arrays to its end.
	const readAll = stream => new Promise((resolve, reject) => {
		const reader = new ReadableStreamDefaultReader(stream)
		const chunks = []
		let size = 0
		const next = () => reader.read().then(({value, done}) => {
			if (done) {
				const all = new Uint8Array(size)
				let at = 0
				for (const chunk of chunks) all.set(chunk, at), at += chunk.length
				return resolve(all)
			}
			if (!(value instanceof Uint8Array)) throw new TypeError("a chunk is not a Uint8Array")
			chunks.push(value.slice())
			size += value.length
			next()
		}).catch(reject)
		next()
	})

	P.finish(ReadableStream), P.finish(ReadableStreamDefaultReader), P.finish(ReadableStreamDefaultController)
	return {
		globals: {ReadableStream, ReadableStreamDefaultReader, ReadableStreamDefaultController},
		create, readAll, tee,
		is: v => streams.has(v),
		locked: s => of(streams, s).reader !== null,
		disturbed: s => of(streams, s).disturbed,
		// consume marks a stream as used up, as reading it all would.
		consume: s => { const x = of(streams, s); x.disturbed = true; return x },
		error: (s, e) => fail(of(streams, s), e),
	}
})
