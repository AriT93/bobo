// XMLHttpRequest from the XMLHttpRequest Standard, over the requests of fetch.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Uint8Array, WeakMap, EventTarget, of, JSON} = P
	const requests = new WeakMap
	const worker = n.worker()
	const blob = load("blob"), http = load("fetch"), forms = load("formdata")

	const dom = (name, message) => new DOMException(message, name)
	const secret = {}
	class XMLHttpRequestEventTarget extends EventTarget {
		constructor(key) {
			if (key !== secret) throw new TypeError("Illegal constructor")
			super()
		}
	}
	class XMLHttpRequestUpload extends XMLHttpRequestEventTarget {}

	const UNSENT = 0, OPENED = 1, HEADERS_RECEIVED = 2, LOADING = 3, DONE = 4
	const change = (xhr, s, state) => {
		s.state = state
		n.fire(xhr, new P.Event("readystatechange"))
	}
	// reset forgets the response.
	const reset = s => {
		s.head = null, s.chunks = [], s.received = 0, s.bytes = null, s.text = "", s.decoder = null, s.decoded = 0, s.value = undefined
	}
	const stop = s => {
		s.turn++
		s.abort?.()
		s.abort = null
		if (s.timer !== null) P.clearTimeout(s.timer), s.timer = null
	}
	// Changing timeout moves the deadline relative to send(), not the setter.
	const arm = (xhr, s) => {
		if (s.timer !== null) P.clearTimeout(s.timer), s.timer = null
		if (!s.timeout) return
		const turn = s.turn
		const delay = Math.max(0, s.start + s.timeout - n.now())
		s.timer = P.setTimeout(() => { if (s.turn === turn) fail(xhr, s, "timeout") }, delay)
	}
	const mimeType = s => s.override ?? (s.head && http.getValue(s.head, "content-type")) ?? "text/xml"
	const essence = type => type.split(";")[0].trim().toLowerCase()
	const charset = type => /;\s*charset\s*=\s*"?([^";\s]+)/i.exec(type)?.[1]
	const isXML = t => t === "text/xml" || t === "application/xml" || t.endsWith("+xml")
	const bytes = s => {
		if (s.chunks.length !== 1) s.chunks = [blob.concat(s.chunks)]
		return s.chunks[0]
	}
	// text decodes what has arrived and was not decoded yet.
	const text = s => {
		if (s.state < LOADING || !s.head) return ""
		if (!s.decoder) {
			const label = charset(mimeType(s))
			s.decoder = ((label && n.decoder(label, false, false)) || n.decoder("utf-8", false, false))[0]
			s.text = "", s.decoded = 0
		}
		while (s.decoded < s.chunks.length) s.text += n.decode(s.decoder, s.chunks[s.decoded++], true)
		if (s.state === DONE) s.text += n.decode(s.decoder, new Uint8Array(0), false), s.decoder = null, s.decoded = Infinity
		return s.text
	}
	const fullText = s => {
		if (s.decoded === Infinity) return s.text
		return text(s)
	}
	const documentOf = s => {
		if (worker) return null
		const type = essence(mimeType(s))
		const html = type === "text/html"
		if (!html && !isXML(type) || html && s.type === "") return null
		const encoding = n.sniffEncoding(bytes(s), charset(mimeType(s)) ?? "")
		const made = n.decoder(encoding, false, false) || n.decoder("utf-8", false, false)
		let source = n.decode(made[0], bytes(s), false)
		const doc = new DOMParser().parseFromString(source, html ? "text/html" : "application/xml")
		n.setEncoding(doc, encoding)
		return !html && doc.getElementsByTagName("parsererror").length ? null : doc
	}

	// fail is the request error steps.
	const fail = (xhr, s, event) => {
		stop(s)
		s.sent = false, s.error = true
		reset(s)
		if (!s.async) {
			s.state = DONE
			throw dom(event === "timeout" ? "TimeoutError" : event === "abort" ? "AbortError" : "NetworkError", "the request failed")
		}
		const turn = s.turn
		change(xhr, s, DONE)
		if (s.turn !== turn) return
		if (!s.uploaded) {
			s.uploaded = true
			if (s.listening) blob.progress(s.upload, event), blob.progress(s.upload, "loadend")
		}
		blob.progress(xhr, event)
		if (s.turn === turn) blob.progress(xhr, "loadend")
	}

	const total = s => {
		const length = s.head && http.getValue(s.head, "content-length")
		return length && /^\d+$/.test(length) && !http.getValue(s.head, "content-encoding") ? +length : 0
	}
	const headOf = head => ({url: head.url, status: head.status, statusText: head.statusText, list: head.headers})
	const succeed = (xhr, s) => {
		stop(s)
		const turn = s.turn
		const size = total(s)
		blob.progress(xhr, "progress", s.received, size)
		if (s.turn !== turn) return
		s.sent = false
		change(xhr, s, DONE)
		for (const type of ["load", "loadend"]) if (s.turn === turn) blob.progress(xhr, type, s.received, size)
	}

	const perform = (xhr, s, request, body) => {
		const turn = s.turn
		s.abort = http.start(request, body, (error, head, b) => {
			if (s.turn !== turn) return
			if (error !== null) return fail(xhr, s, "error")
			if (!s.uploaded) {
				s.uploaded = true
				if (s.listening) for (const type of ["progress", "load", "loadend"]) blob.progress(s.upload, type, body.length, body.length)
				if (s.turn !== turn) return
			}
			s.head = headOf(head)
			change(xhr, s, HEADERS_RECEIVED)
			if (s.turn !== turn) return
			let reported = -Infinity
			const arrive = chunk => {
				s.chunks.push(chunk), s.received += chunk.length
				const now = n.now()
				if (now - reported < 50) return
				reported = now
				change(xhr, s, LOADING)
				if (s.turn === turn) blob.progress(xhr, "progress", s.received, total(s))
			}
			if (!b) return succeed(xhr, s)
			if (b.handle === null) {
				if (b.bytes.length) arrive(b.bytes)
				if (s.turn === turn) succeed(xhr, s)
				return
			}
			// Stopping the request stops the reading as well.
			s.abort = () => n.abort(b.handle)
			const next = () => http.read(b, false, false, (error, chunk) => {
				if (s.turn !== turn) return
				if (error !== null) return fail(xhr, s, "error")
				if (chunk === null) return succeed(xhr, s)
				if (s.received + chunk.length > 64 << 20) return fail(xhr, s, "error")
				arrive(chunk)
				if (s.turn === turn) next()
			})
			next()
		})
	}

	const performSync = (xhr, s, request, body) => {
		const out = http.sync(request, body, s.timeout)
		if (typeof out === "string") return fail(xhr, s, out === "TimeoutError" ? "timeout" : "error")
		const [head, data] = out
		s.head = headOf(head)
		s.chunks = [data], s.received = data.length
		s.sent = false, s.uploaded = true
		change(xhr, s, DONE)
		blob.progress(xhr, "load", s.received, total(s))
		blob.progress(xhr, "loadend", s.received, total(s))
	}

	// bodyOf is the body of send and its content type.
	const bodyOf = body => {
		if (body === null || body === undefined) return [null, null]
		if (n.isHost(body) && body.nodeType === 9) {
			const html = body.contentType === "text/html"
			const source = html ? (body.doctype ? `<!DOCTYPE ${body.doctype.name}>` : "") + (body.documentElement?.outerHTML ?? "")
				: new XMLSerializer().serializeToString(body)
			return [n.utf8(source), `${html ? "text/html" : "application/xml"};charset=UTF-8`]
		}
		const [b, type] = http.extract(body)
		if (b.stream) return [n.utf8(`${body}`), "text/plain;charset=UTF-8"]
		return [b.bytes, type]
	}

	class XMLHttpRequest extends XMLHttpRequestEventTarget {
		constructor() {
			super(secret)
			const s = {state: UNSENT, sent: false, error: false, async: true, method: "GET", url: "", headers: [], credentials: false,
				timeout: 0, type: "", override: null, upload: new XMLHttpRequestUpload(secret), listening: false, uploaded: true, turn: 0, abort: null, timer: null}
			reset(s)
			requests.set(this, s)
		}
		get readyState() { return of(requests, this).state }
		open(method, url, async_ = true, user = null, password = null) {
			const s = of(requests, this)
			if (arguments.length < 2) throw new TypeError("open needs a method and a URL")
			const isAsync = arguments.length < 3 ? true : !!async_
			method = `${method}`
			if (!/^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/.test(method)) throw dom("SyntaxError", "a bad method")
			if (/^(connect|trace|track)$/i.test(method)) throw dom("SecurityError", "a forbidden method")
			method = http.normalize(method)
			let u
			try { u = new P.URL(`${url}`, n.base()) } catch { throw dom("SyntaxError", "a bad URL") }
			if (user !== null && u.host) u.username = user
			if (password !== null && u.host) u.password = password
			if (!worker && !isAsync && (s.timeout !== 0 || s.type !== "")) throw dom("InvalidAccessError", "a synchronous request has no timeout and no response type")
			stop(s)
			reset(s)
			s.sent = false, s.error = false, s.listening = false, s.async = isAsync, s.method = method, s.url = u.href, s.headers = []
			if (s.state !== OPENED) change(this, s, OPENED)
		}
		setRequestHeader(name, value) {
			const s = of(requests, this)
			if (arguments.length < 2) throw new TypeError("setRequestHeader needs a name and a value")
			if (s.state !== OPENED || s.sent) throw dom("InvalidStateError", "the request is not open")
			try { name = http.name_(name), value = http.value_(value) } catch { throw dom("SyntaxError", "a bad header") }
			const lower = name.toLowerCase()
			if (http.forbiddenRequest(lower, value)) return
			const at = s.headers.find(h => h[0].toLowerCase() === lower)
			if (at) at[1] += ", " + value
			else s.headers.push([name, value])
		}
		get timeout() { return of(requests, this).timeout }
		set timeout(v) {
			const s = of(requests, this)
			if (!worker && !s.async) throw dom("InvalidAccessError", "a synchronous request has no timeout")
			s.timeout = v >>> 0
			if (s.sent && s.async) arm(this, s)
		}
		get withCredentials() { return of(requests, this).credentials }
		set withCredentials(v) {
			const s = of(requests, this)
			if (s.state > OPENED || s.sent) throw dom("InvalidStateError", "the request was sent")
			s.credentials = !!v
		}
		get upload() { return of(requests, this).upload }
		send(body = null) {
			const s = of(requests, this)
			if (s.state !== OPENED || s.sent) throw dom("InvalidStateError", "the request is not open")
			if (s.method === "GET" || s.method === "HEAD") body = null
			const [data, type] = bodyOf(body)
			const headers = s.headers.map(h => h.slice())
			if (data !== null) {
				const own = headers.find(h => h[0].toLowerCase() === "content-type")
				if (own && (typeof body === "string" || n.isHost(body))) own[1] = own[1].replace(/(;\s*charset\s*=\s*)"?([^";]*)"?/i, (m, p, c) => c.toLowerCase() === "utf-8" ? m : p + "UTF-8")
				else if (!own && type !== null) headers.push(["Content-Type", type])
			}
			const request = {url: s.url, method: s.method, headers, mode: "cors", credentials: s.credentials ? "include" : "same-origin",
				cache: "default", redirect: "follow", referrerPolicy: "", integrity: "", keepalive: false}
			s.listening = ["loadstart", "progress", "abort", "error", "load", "timeout", "loadend"].some(t => n.listens(s.upload, t))
			s.error = false, s.uploaded = data === null, s.sent = true
			reset(s)
			const turn = ++s.turn
			if (!s.async) return performSync(this, s, request, data)
			s.start = n.now()
			blob.progress(this, "loadstart")
			if (s.turn !== turn) return
			if (!s.uploaded && s.listening) blob.progress(s.upload, "loadstart", 0, data.length)
			if (s.turn !== turn) return
			arm(this, s)
			perform(this, s, request, data)
		}
		abort() {
			const s = of(requests, this)
			if (s.state === OPENED && s.sent || s.state === HEADERS_RECEIVED || s.state === LOADING) fail(this, s, "abort")
			else stop(s)
			if (s.state === DONE) s.state = UNSENT, s.error = true, reset(s)
		}
		get responseURL() { return of(requests, this).head?.url.split("#")[0] ?? "" }
		get status() { return of(requests, this).head?.status ?? 0 }
		get statusText() { return of(requests, this).head?.statusText ?? "" }
		getResponseHeader(name) {
			const s = of(requests, this)
			if (!s.head) return null
			const lower = `${name}`.toLowerCase()
			return lower === "set-cookie" || lower === "set-cookie2" ? null : http.getValue(s.head, lower)
		}
		getAllResponseHeaders() {
			const s = of(requests, this)
			if (!s.head) return ""
			const names = [...new P.Set(s.head.list.map(h => h[0].toLowerCase()))].filter(v => v !== "set-cookie" && v !== "set-cookie2")
			const upper = v => v.toUpperCase()
			names.sort((a, b) => upper(a) < upper(b) ? -1 : 1)
			return names.map(v => `${v}: ${http.getValue(s.head, v)}\r\n`).join("")
		}
		overrideMimeType(mime) {
			const s = of(requests, this)
			if (s.state === LOADING || s.state === DONE) throw dom("InvalidStateError", "the response has arrived")
			mime = `${mime}`
			s.override = /^[\t\n\r ]*[!#$%&'*+\-.^_`|~0-9A-Za-z]+\/[!#$%&'*+\-.^_`|~0-9A-Za-z]+[\t\n\r ]*(;|$)/.test(mime) ? mime.trim() : "application/octet-stream"
		}
		get responseType() { return of(requests, this).type }
		set responseType(v) {
			const s = of(requests, this)
			v = `${v}`
			if (!["", "arraybuffer", "blob", "document", "json", "text"].includes(v)) return
			if (s.state === LOADING || s.state === DONE) throw dom("InvalidStateError", "the response has arrived")
			if (worker && v === "document") return
			if (!worker && !s.async) throw dom("InvalidAccessError", "a synchronous request has no response type")
			s.type = v
		}
		get responseText() {
			const s = of(requests, this)
			if (s.type !== "" && s.type !== "text") throw dom("InvalidStateError", "the response is not text")
			return fullText(s)
		}
		get response() {
			const s = of(requests, this)
			if (s.type === "" || s.type === "text") return fullText(s)
			if (s.state !== DONE || s.error) return null
			if (s.value !== undefined) return s.value
			switch (s.type) {
			case "arraybuffer": s.value = bytes(s).slice().buffer; break
			case "blob": s.value = blob.make(bytes(s).slice(), mimeType(s).toLowerCase()); break
			case "document": s.value = documentOf(s); break
			case "json":
				try { s.value = JSON.parse(n.string(bytes(s))) } catch { s.value = null }
			}
			return s.value
		}
		get responseXML() {
			const s = of(requests, this)
			if (s.type !== "" && s.type !== "document") throw dom("InvalidStateError", "the response is not a document")
			if (s.state !== DONE || s.error) return null
			if (s.value === undefined) s.value = documentOf(s)
			return s.value
		}
	}
	if (worker) delete XMLHttpRequest.prototype.responseXML
	for (const [name, value] of [["UNSENT", 0], ["OPENED", 1], ["HEADERS_RECEIVED", 2], ["LOADING", 3], ["DONE", 4]])
		for (const o of [XMLHttpRequest, XMLHttpRequest.prototype]) Object.defineProperty(o, name, {value, enumerable: true})
	P.handlers(XMLHttpRequestEventTarget, "loadstart", "progress", "abort", "error", "load", "timeout", "loadend")
	P.handlers(XMLHttpRequest, "readystatechange")
	P.finish(XMLHttpRequest), P.finish(XMLHttpRequestUpload), P.finish(XMLHttpRequestEventTarget)
	return {globals: {XMLHttpRequest, XMLHttpRequestUpload, XMLHttpRequestEventTarget}}
})
