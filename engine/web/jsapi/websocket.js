// WebSocket and CloseEvent. The host does the connections and enforces the
// rules; this is the API.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Uint8Array, ArrayBuffer, Set, WeakMap, Symbol, Event, EventTarget, URL, of} = P
	const sockets = new WeakMap, closes = new WeakMap
	const blob = load("blob")
	const token = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/
	const fail = (message, name) => { throw new DOMException(message, name) }

	class CloseEvent extends Event {
		constructor(type, init = {}) {
			super(type, init)
			closes.set(this, {wasClean: Boolean(init?.wasClean), code: Number(init?.code ?? 0) & 0xffff, reason: `${init?.reason ?? ""}`.toWellFormed()})
		}
		get wasClean() { return of(closes, this).wasClean }
		get code() { return of(closes, this).code }
		get reason() { return of(closes, this).reason }
	}

	class WebSocket extends EventTarget {
		constructor(url, protocols = []) {
			if (arguments.length === 0) throw new TypeError("a URL is required")
			let u
			try { u = new URL(`${url}`, n.base()) } catch { fail("a bad URL", "SyntaxError") }
			if (u.protocol === "http:") u.protocol = "ws:"
			else if (u.protocol === "https:") u.protocol = "wss:"
			if (u.protocol !== "ws:" && u.protocol !== "wss:") fail("not a WebSocket URL", "SyntaxError")
			if (u.href.includes("#")) fail("the URL has a fragment", "SyntaxError")
			if (typeof protocols === "object" && protocols !== null && protocols[Symbol.iterator] === undefined) protocols = protocols.protocols ?? []
			const list = typeof protocols === "object" && protocols !== null ? [...protocols].map(p => `${p}`) : [`${protocols}`]
			const seen = new Set
			for (const p of list) {
				if (!token.test(p) || seen.has(p)) fail("a bad protocol", "SyntaxError")
				seen.add(p)
			}
			super()
			const s = {url: u.href, origin: u.origin, state: 0, protocol: "", buffered: 0, type: "blob", handle: null}
			sockets.set(this, s)
			s.handle = n.socket(u.href, list.join(" "), (type, a, b) => told(this, s, type, a, b))
			if (s.handle === null) P.setTimeout(() => told(this, s, "close", 1006, ""))
		}
		get url() { return of(sockets, this).url }
		get readyState() { return of(sockets, this).state }
		get bufferedAmount() { return of(sockets, this).buffered }
		get extensions() { return of(sockets, this), "" }
		get protocol() { return of(sockets, this).protocol }
		get binaryType() { return of(sockets, this).type }
		set binaryType(v) {
			const s = of(sockets, this)
			if (`${v}` === "blob" || `${v}` === "arraybuffer") s.type = `${v}`
		}
		send(data) {
			const s = of(sockets, this)
			if (arguments.length === 0) throw new TypeError("data is required")
			if (s.state === 0) fail("the socket is still connecting", "InvalidStateError")
			const bytes = blob.is(data) ? blob.bytes(data) : blob.copy(data) ?? `${data}`
			if (s.state === 1) s.buffered += n.socketSend(s.handle, bytes)
			else s.buffered += typeof bytes === "string" ? n.utf8(bytes).length : bytes.length
		}
		close(code, reason) {
			const s = of(sockets, this)
			if (code !== undefined) {
				code = Math.min(Math.max(Math.round(Number(code) || 0), 0), 0xffff)
				if (code !== 1000 && (code < 3000 || code > 4999)) fail("a bad close code", "InvalidAccessError")
			}
			const text = reason === undefined ? "" : `${reason}`.toWellFormed()
			if (n.utf8(text).length > 123) fail("the reason is too long", "SyntaxError")
			if (s.state > 1) return
			if (s.state === 0) {
				if (s.handle !== null) n.socketAbort(s.handle)
			} else n.socketSend(s.handle, text, code ?? (text ? 1000 : 0))
			s.state = 2
		}
	}

	const told = (socket, s, type, a, b) => {
		switch (type) {
		case "open":
			if (s.state !== 0) return
			s.state = 1, s.protocol = a
			n.fire(socket, new Event("open"))
			break
		case "text":
		case "binary": {
			if (s.state !== 1) return
			const data = type === "text" ? a : s.type === "blob" ? blob.make([a], "") : a.buffer
			n.fire(socket, new MessageEvent("message", {data, origin: s.origin}))
			break
		}
		case "sent":
			s.buffered -= a
			break
		case "close": {
			const clean = a !== 1006
			s.state = 3
			if (!clean) n.fire(socket, new Event("error"))
			n.fire(socket, new CloseEvent("close", {wasClean: clean, code: a, reason: b}))
		}
		}
	}

	for (const [i, name] of ["CONNECTING", "OPEN", "CLOSING", "CLOSED"].entries())
		for (const o of [WebSocket, WebSocket.prototype]) Object.defineProperty(o, name, {value: i, enumerable: true})
	P.handlers(WebSocket, "open", "error", "close", "message")
	return {globals: {WebSocket: P.finish(WebSocket), CloseEvent: P.finish(CloseEvent)}}
})
