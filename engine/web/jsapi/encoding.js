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
	P.finish(TextEncoder), P.finish(TextDecoder)
	return {globals: {TextEncoder, TextDecoder}}
})
