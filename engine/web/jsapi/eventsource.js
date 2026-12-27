// EventSource, from the HTML Standard, over the streaming body of a fetch, so
// that the rules of fetch hold for it.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Uint8Array, WeakMap, Event, EventTarget, URL, of} = P
	const sources = new WeakMap
	const fetching = load("fetch"), blob = load("blob")
	// A source holds a request of the host open.
	const maxOpen = 16, maxEvent = 4 << 20
	let open = 0

	class EventSource extends EventTarget {
		constructor(url, init) {
			if (arguments.length === 0) throw new TypeError("a URL is required")
			let u
			try { u = new URL(`${url}`, n.base()) } catch { throw new DOMException("a bad URL", "SyntaxError") }
			super()
			const s = {url: u.href, credentials: Boolean(init?.withCredentials), state: 0, last: "", retry: 3000, failures: 0, stop: null, timer: null}
			sources.set(this, s)
			if (open >= maxOpen) P.setTimeout(() => fail(this, s))
			else open++, s.counted = true, connect(this, s)
		}
		get url() { return of(sources, this).url }
		get withCredentials() { return of(sources, this).credentials }
		get readyState() { return of(sources, this).state }
		close() { end(of(sources, this)) }
	}

	const end = s => {
		if (s.state === 2) return
		s.state = 2
		if (s.counted) open--
		if (s.stop) s.stop()
		if (s.timer !== null) P.clearTimeout(s.timer)
	}
	const fail = (source, s) => {
		if (s.state === 2) return
		end(s)
		n.fire(source, new Event("error"))
	}
	const again = (source, s) => {
		if (s.state === 2) return
		if (s.stop) s.stop()
		s.stop = null, s.state = 0
		n.fire(source, new Event("error"))
		if (s.state === 2) return
		const wait = Math.min(Math.max(s.retry, 100) * 2 ** Math.min(s.failures++, 6), Math.max(s.retry, 60000))
		s.timer = P.setTimeout(() => { s.timer = null; connect(source, s) }, wait)
	}

	const connect = (source, s) => {
		if (s.state === 2) return
		const headers = [["Accept", "text/event-stream"]]
		// The bytes of the identifier, as a header takes them.
		if (s.last) headers.push(["Last-Event-ID", String.fromCharCode(...n.utf8(s.last))])
		s.stop = fetching.start({url: s.url, method: "GET", headers, mode: "cors", cache: "no-store", redirect: "follow",
			credentials: s.credentials ? "include" : "same-origin", referrerPolicy: "", integrity: "", keepalive: false}, null,
		(error, head, body) => {
			if (s.state === 2) return
			if (error !== null) return again(source, s)
			const type = head.headers.find(h => h[0].toLowerCase() === "content-type")?.[1] ?? ""
			if (head.status !== 200 || type.split(";")[0].trim().toLowerCase() !== "text/event-stream" || body === null) return fail(source, s)
			s.state = 1, s.failures = 0
			n.fire(source, new Event("open"))
			if (s.state === 1) read(source, s, body, new URL(head.url || s.url).origin)
		})
	}

	const read = (source, s, body, origin) => {
		let pieces = [], size = 0, afterCR = false, first = true
		let data = [], length = 0, type = "", id = s.last
		const line = bytes => {
			let text = n.string(bytes)
			if (first) first = false, text = text.replace(/^\ufeff/, "")
			if (text === "") {
				s.last = id
				if (data.length) {
					const event = new MessageEvent(type || "message", {data: data.join("\n"), origin, lastEventId: s.last})
					data = [], length = 0, type = ""
					n.fire(source, event)
				}
				type = ""
				return
			}
			if (text[0] === ":") return
			const colon = text.indexOf(":")
			const name = colon < 0 ? text : text.slice(0, colon)
			const value = colon < 0 ? "" : text.slice(colon + (text[colon + 1] === " " ? 2 : 1))
			if (name === "data") data.push(value), length += value.length + 1
			else if (name === "event") type = value
			else if (name === "id" && !value.includes("\0")) id = value
			else if (name === "retry" && /^[0-9]+$/.test(value)) s.retry = Math.min(Number(value), 0x7fffffff)
		}
		const next = () => fetching.read(body, false, true, (error, chunk) => {
			if (s.state !== 1) return
			if (error !== null || chunk === null) return again(source, s)
			let from = 0
			for (let i = 0; i < chunk.length && s.state === 1; i++) {
				const c = chunk[i]
				if (c !== 10 && c !== 13) {
					afterCR = false
					continue
				}
				if (c === 10 && afterCR) {
					afterCR = false, from = i + 1
					continue
				}
				pieces.push(chunk.subarray(from, i))
				const bytes = blob.concat(pieces)
				pieces = [], size = 0, from = i + 1, afterCR = c === 13
				line(bytes)
			}
			if (from < chunk.length) pieces.push(chunk.slice(from)), size += chunk.length - from
			if (size > maxEvent || length > maxEvent) return fail(source, s)
			if (s.state === 1) next()
		})
		next()
	}

	for (const [i, name] of ["CONNECTING", "OPEN", "CLOSED"].entries())
		for (const o of [EventSource, EventSource.prototype]) Object.defineProperty(o, name, {value: i, enumerable: true})
	P.handlers(EventSource, "open", "message", "error")
	return {globals: {EventSource: P.finish(EventSource)}}
})
