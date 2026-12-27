// CompressionStream and DecompressionStream from the Compression Standard.
((n, load, P) => {
	"use strict"
	const {TypeError, ArrayBuffer, WeakMap, of} = P
	const streams = load("streams")
	const made = new WeakMap

	// source checks that a chunk is a BufferSource with a buffer of its own.
	const source = v => {
		if (ArrayBuffer.isView(v)) {
			ArrayBuffer.prototype.slice.call(v.buffer, 0, 0)
			return v
		}
		ArrayBuffer.prototype.slice.call(v, 0, 0)
		return v
	}
	const make = (self, format, compress) => {
		format = `${format}`
		if (format !== "gzip" && format !== "deflate" && format !== "deflate-raw") throw new TypeError("the format is not supported")
		// A handle is made at the first chunk.
		let handle = null
		const codec = () => handle ??= n.codec(format, compress)
		const code = (chunk, end, enqueue) => {
			const h = codec()
			for (let out = n.code(h, chunk, end); out !== null; out = n.code(h, undefined, end)) {
				enqueue(out)
				if (compress) break
			}
		}
		streams.transformStream(self, (chunk, enqueue) => code(source(chunk), false, enqueue),
			enqueue => code(undefined, true, enqueue), () => { if (handle) n.discard(handle) })
		made.set(self, streams.pair(self))
	}

	const classOf = (name, compress) => ({[name]: class {
		constructor(format) {
			if (arguments.length === 0) throw new TypeError("a format is needed")
			make(this, format, compress)
		}
		get readable() { return of(made, this)[0] }
		get writable() { return of(made, this)[1] }
	}})[name]
	const CompressionStream = P.finish(classOf("CompressionStream", true))
	const DecompressionStream = P.finish(classOf("DecompressionStream", false))
	return {globals: {CompressionStream, DecompressionStream}}
})
