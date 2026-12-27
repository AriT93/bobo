// TextEncoder and TextDecoder from the Encoding Standard.
((n, load, P) => {
	"use strict"
	const {TypeError, RangeError, Uint8Array, ArrayBuffer, WeakMap, of} = P
	const encoders = new WeakMap, decoders = new WeakMap

	class TextEncoder {
		constructor() { encoders.set(this, true) }
		get encoding() { of(encoders, this); return "utf-8" }
		encode(input) {
			of(encoders, this)
			return input === undefined ? new Uint8Array(0) : n.utf8(`${input}`)
		}
		encodeInto(source, destination) {
			of(encoders, this)
			if (Object.prototype.toString.call(destination) !== "[object Uint8Array]") throw new TypeError("the destination is not a Uint8Array")
			source = `${source}`
			let read = 0, written = 0
			const size = destination.length
			while (read < source.length) {
				let c = source.codePointAt(read)
				const units = c > 0xffff ? 2 : 1
				if (c >= 0xd800 && c <= 0xdfff) c = 0xfffd
				const bytes = c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4
				if (written + bytes > size) break
				if (bytes === 1) destination[written++] = c
				else {
					destination[written++] = (0xf00 >> bytes) & 0xff | c >> 6 * (bytes - 1)
					for (let i = bytes - 2; i >= 0; i--) destination[written++] = 0x80 | (c >> 6 * i) & 0x3f
				}
				read += units
			}
			return {read, written}
		}
	}

	const input = v => {
		if (v === undefined) return null
		if (ArrayBuffer.isView(v)) return v
		ArrayBuffer.prototype.slice.call(v, 0, 0)
		return v
	}
	class TextDecoder {
		constructor(label = "utf-8", options = {}) {
			const fatal = !!options?.fatal, ignoreBOM = !!options?.ignoreBOM
			const made = n.decoder(`${label}`, fatal, ignoreBOM)
			if (!made) throw new RangeError("the encoding is not supported")
			decoders.set(this, {handle: made[0], name: made[1], fatal, ignoreBOM})
		}
		get encoding() { return of(decoders, this).name }
		get fatal() { return of(decoders, this).fatal }
		get ignoreBOM() { return of(decoders, this).ignoreBOM }
		decode(data, options) {
			const d = of(decoders, this)
			const stream = !!options?.stream
			return n.decode(d.handle, input(data), stream)
		}
	}

	// The streams of the two. What they need of streams loads when one is made.
	const made = new WeakMap
	const stream = (self, transform, flush) => {
		const streams = load("streams")
		streams.transformStream(self, transform, flush)
		return streams.pair(self)
	}
	class TextDecoderStream {
		constructor(label = "utf-8", options = {}) {
			const d = new TextDecoder(label, options)
			const [readable, writable] = stream(this, (chunk, enqueue) => {
				if (chunk === undefined) throw new TypeError("a chunk is not a BufferSource")
				const text = d.decode(chunk, {stream: true})
				if (text) enqueue(text)
			}, enqueue => {
				const text = d.decode()
				if (text) enqueue(text)
			})
			made.set(this, {readable, writable, d})
		}
		get encoding() { return of(made, this).d.encoding }
		get fatal() { return of(made, this).d.fatal }
		get ignoreBOM() { return of(made, this).d.ignoreBOM }
		get readable() { return of(made, this).readable }
		get writable() { return of(made, this).writable }
	}
	const encoderStreams = new WeakMap
	class TextEncoderStream {
		constructor() {
			// A high surrogate at the end of a chunk waits for its other half.
			let held = ""
			const [readable, writable] = stream(this, (chunk, enqueue) => {
				let s = held + `${chunk}`
				held = ""
				const last = s.charCodeAt(s.length - 1)
				if (last >= 0xd800 && last <= 0xdbff) held = s.slice(-1), s = s.slice(0, -1)
				if (s) enqueue(n.utf8(s))
			}, enqueue => {
				if (held) enqueue(n.utf8(held))
			})
			encoderStreams.set(this, {readable, writable})
		}
		get encoding() { of(encoderStreams, this); return "utf-8" }
		get readable() { return of(encoderStreams, this).readable }
		get writable() { return of(encoderStreams, this).writable }
	}
	for (const C of [TextEncoder, TextDecoder, TextDecoderStream, TextEncoderStream]) P.finish(C)
	return {globals: {TextEncoder, TextDecoder, TextDecoderStream, TextEncoderStream}}
})
