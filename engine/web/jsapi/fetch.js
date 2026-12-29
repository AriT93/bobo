// Headers, Request, Response, fetch and sendBeacon from the Fetch Standard. The
// host does the requests and enforces the rules; this is the API.
((n, load, P) => {
	"use strict"
	const {Promise, TypeError, RangeError, DOMException, Uint8Array, WeakMap, Symbol, JSON, AbortSignal, AbortController, URL, of} = P
	const headersOf = new WeakMap, requests = new WeakMap, responses = new WeakMap, bodies = new WeakMap
	const blob = load("blob"), streams = load("streams"), forms = load("formdata")

	const space = /^[\t\n\r ]+|[\t\n\r ]+$/g
	const token = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/
	const forbidden = new Set(("accept-charset accept-encoding access-control-request-headers access-control-request-method connection " +
		"content-length cookie cookie2 date dnt expect host keep-alive origin referer set-cookie te trailer transfer-encoding upgrade via").split(" "))
	const forbiddenRequest = (name, value) => forbidden.has(name) || name.startsWith("proxy-") || name.startsWith("sec-") ||
		/^x-(http-method|http-method-override|method-override)$/.test(name) && value.split(",").some(v => /^(connect|trace|track)$/i.test(v.trim()))
	const safelisted = (name, value) => {
		if (value.length > 128) return false
		if (name === "accept") return !/[\x00-\x08\x0a-\x1f"():<>?@[\\\]{}\x7f]/.test(value)
		if (name === "accept-language" || name === "content-language") return /^[0-9A-Za-z *,\-.;=]*$/.test(value)
		if (name !== "content-type" || /[\x00-\x08\x0a-\x1f"():<>?@[\\\]{}\x7f]/.test(value)) return false
		return /^(application\/x-www-form-urlencoded|multipart\/form-data|text\/plain)$/i.test(value.split(";")[0].trim())
	}

	const bytestring = v => {
		const s = `${v}`
		if (/[^\x00-\xff]/.test(s)) throw new TypeError("a header has a character above U+00FF")
		return s
	}
	const name_ = v => {
		const s = bytestring(v)
		if (!token.test(s)) throw new TypeError("a bad header name")
		return s
	}
	const value_ = v => {
		const s = bytestring(v).replace(space, "")
		if (/[\0\r\n]/.test(s)) throw new TypeError("a bad header value")
		return s
	}
	// may tells whether the guard lets a header change.
	const may = (h, lower, value) => {
		switch (h.guard) {
		case "immutable": throw new TypeError("the headers cannot be changed")
		case "request": return !forbiddenRequest(lower, value)
		case "request-no-cors": return safelisted(lower, value)
		case "response": return lower !== "set-cookie" && lower !== "set-cookie2"
		}
		return true
	}
	const find = (h, lower) => h.list.filter(v => v[0].toLowerCase() === lower)
	const getValue = (h, lower) => {
		const all = find(h, lower)
		return all.length ? all.map(v => v[1]).join(", ") : null
	}
	const remove = (h, lower) => { h.list = h.list.filter(v => v[0].toLowerCase() !== lower) }
	const append = (h, name, value) => {
		name = name_(name), value = value_(value)
		const lower = name.toLowerCase()
		const after = h.guard === "request-no-cors" ? [getValue(h, lower), value].filter(v => v !== null).join(", ") : value
		if (may(h, lower, after)) h.list.push([find(h, lower)[0]?.[0] ?? name, value])
	}
	const fill = (h, init) => {
		if (init === undefined) return
		if (init === null || typeof init !== "object" && typeof init !== "function") throw new TypeError("not headers")
		const iterator = init[Symbol.iterator]
		if (iterator !== undefined && iterator !== null) {
			for (const pair of init) {
				if (typeof pair !== "object" || pair === null) throw new TypeError("a header is not a pair")
				const p = [...pair]
				if (p.length !== 2) throw new TypeError("a header is not a pair")
				append(h, p[0], p[1])
			}
		} else {
			// A record: names and values convert before any is appended.
			const record = new P.Map
			for (const key of Reflect.ownKeys(init)) {
				if (!Object.getOwnPropertyDescriptor(init, key)?.enumerable) continue
				const name = bytestring(key)
				record.set(name, bytestring(init[key]))
			}
			for (const [name, value] of record) append(h, name, value)
		}
	}
	const sorted = h => {
		const names = [...new P.Set(h.list.map(v => v[0].toLowerCase()))].sort()
		return names.flatMap(name => name === "set-cookie" ? find(h, name).map(v => [name, v[1]]) : [[name, getValue(h, name)]])
	}

	const newHeaders = (guard, list = []) => {
		const o = Object.create(Headers.prototype)
		headersOf.set(o, {guard, list})
		return o
	}
	class Headers {
		constructor(init) {
			const h = {guard: "none", list: []}
			headersOf.set(this, h)
			fill(h, init)
		}
		append(name, value) {
			if (arguments.length < 2) throw new TypeError("append needs a name and a value")
			append(of(headersOf, this), name, value)
		}
		delete(name) {
			const h = of(headersOf, this)
			const lower = name_(name).toLowerCase()
			if (may(h, lower, "")) remove(h, lower)
		}
		get(name) { return getValue(of(headersOf, this), name_(name).toLowerCase()) }
		getSetCookie() { return find(of(headersOf, this), "set-cookie").map(v => v[1]) }
		has(name) { return find(of(headersOf, this), name_(name).toLowerCase()).length > 0 }
		set(name, value) {
			if (arguments.length < 2) throw new TypeError("set needs a name and a value")
			const h = of(headersOf, this)
			name = name_(name), value = value_(value)
			const lower = name.toLowerCase()
			if (!may(h, lower, value)) return
			const at = h.list.findIndex(v => v[0].toLowerCase() === lower)
			if (at < 0) return void h.list.push([name, value])
			const keep = [h.list[at][0], value]
			remove(h, lower)
			h.list.splice(at, 0, keep)
		}
		forEach(f, self) {
			const h = of(headersOf, this)
			for (let i = 0, list; i < (list = sorted(h)).length; i++) f.call(self, list[i][1], list[i][0], this)
		}
		entries() { return iterate(this, v => v) }
		keys() { return iterate(this, v => v[0]) }
		values() { return iterate(this, v => v[1]) }
	}
	const iteratorProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())))
	const iterate = (o, f) => {
		const h = of(headersOf, o)
		let i = 0
		return Object.create(iteratorProto, {next: {value: () => {
			const list = sorted(h)
			return i < list.length ? {value: f(list[i++]), done: false} : {value: undefined, done: true}
		}}})
	}
	Object.defineProperty(Headers.prototype, Symbol.iterator, {value: Headers.prototype.entries, writable: true, configurable: true})

	// A body is {bytes} of a request or {handle} of a response, and a stream
	// once a script or a clone asked for one.
	const newBody = source => ({bytes: null, handle: null, stream: null, used: false, reason: undefined, ...source})
	const isUsed = b => b.used || b.stream !== null && streams.disturbed(b.stream)
	const unusable = b => isUsed(b) || b.stream !== null && streams.locked(b.stream)
	// read asks the host for a part of a response body, or all of it.
	const read = (b, all, long, done) => n.read(b.handle, all, long, (error, bytes) => {
		if (b.reason !== undefined) done(b.reason)
		else if (error !== null) done(new TypeError(error))
		else done(null, bytes)
	})
	const stream = (b, long = false) => {
		if (b.stream) return b.stream
		let sent = false
		const from = b.handle === null ? {pull(c) {
			if (!sent && b.bytes.length) c.enqueue(b.bytes.slice())
			sent = true
			c.close()
		}} : {
			pull: c => new Promise(resolve => read(b, false, long, (error, bytes) => {
				try {
					if (error !== null) c.error(error)
					else if (bytes === null) c.close()
					else c.enqueue(bytes)
				} catch {} // canceled meanwhile
				resolve()
			})),
			cancel() { n.abort(b.handle) },
		}
		b.stream = streams.create(from)
		if (b.used) streams.consume(b.stream)
		return b.stream
	}
	const consume = b => {
		if (b === null) return Promise.resolve(new Uint8Array(0))
		if (unusable(b)) return Promise.reject(new TypeError("the body was already used"))
		if (b.stream) return streams.readAll(b.stream)
		b.used = true
		if (b.reason !== undefined) return Promise.reject(b.reason)
		return new Promise((resolve, reject) => {
			if (b.handle === null) n.post(() => resolve(b.bytes.slice()))
			else read(b, true, false, (error, bytes) => error !== null ? reject(error) : resolve(bytes ?? new Uint8Array(0)))
		})
	}
	const cloneBody = b => {
		if (b === null) return null
		if (b.handle === null && b.bytes !== null) return newBody({bytes: b.bytes})
		const [one, two] = streams.tee(stream(b), v => load("messaging").globals.structuredClone(v))
		b.stream = one
		return newBody({stream: two})
	}

	// extract gives the body of a BodyInit and its content type.
	const extract = (v, keepalive) => {
		const still = (bytes, type) => [newBody({bytes}), type]
		if (blob.is(v)) return still(blob.bytes(v), blob.type(v) || null)
		const bytes = blob.copy(v)
		if (bytes) return still(bytes, null)
		if (forms.is(v)) return still(...forms.encode(forms.list(v), "multipart/form-data"))
		if (streams.is(v)) {
			if (keepalive) throw new TypeError("a stream cannot be kept alive")
			if (streams.disturbed(v) || streams.locked(v)) throw new TypeError("the stream was already used")
			return [newBody({stream: v}), null]
		}
		try {
			return still(n.utf8(P.URLSearchParams.prototype.toString.call(v)), "application/x-www-form-urlencoded;charset=UTF-8")
		} catch {}
		return still(n.utf8(`${v}`), "text/plain;charset=UTF-8")
	}

	// Body is the mixin of Request and Response.
	const mixin = (C, states) => {
		const method = (name, convert) => ({[name]() {
			const s = states.get(this)
			if (!s) return Promise.reject(new TypeError("Illegal invocation"))
			if (s.body?.reason !== undefined && !unusable(s.body)) {
				s.body.used = true
				return Promise.reject(s.body.reason)
			}
			const type = getValue(of(headersOf, s.headers), "content-type") ?? ""
			return consume(s.body).then(bytes => convert(bytes, type))
		}})[name]
		for (const [name, convert] of [
			["arrayBuffer", b => b.buffer],
			["blob", (b, type) => blob.make(b, /^[\x20-\x7e]*$/.test(type) ? type.toLowerCase() : "")],
			["bytes", b => b],
			["formData", (b, type) => forms.parse(b, type)],
			["json", b => JSON.parse(n.string(b))],
			["text", b => n.string(b)],
		]) Object.defineProperty(C.prototype, name, {value: method(name, convert), writable: true, configurable: true})
		Object.defineProperty(C.prototype, "body", {configurable: true, get() {
			const b = of(states, this).body
			return b === null ? null : stream(b)
		}})
		Object.defineProperty(C.prototype, "bodyUsed", {configurable: true, get() {
			const b = of(states, this).body
			return b !== null && isUsed(b)
		}})
	}

	const choice = (v, name, values) => {
		const s = `${v}`
		if (!values.split(" ").includes(s)) throw new TypeError(`${s} is not a ${name}`)
		return s
	}
	const parseURL = v => {
		let u
		try { u = new URL(`${v}`, n.base()) } catch { throw new TypeError("Invalid URL") }
		if (u.username || u.password) throw new TypeError("the URL has credentials")
		return u.href
	}
	const normalize = method => {
		const m = bytestring(method)
		if (!token.test(m) || /^(connect|trace|track)$/i.test(m)) throw new TypeError("a forbidden method")
		return /^(delete|get|head|options|post|put)$/i.test(m) ? m.toUpperCase() : m
	}
	const policies = " no-referrer no-referrer-when-downgrade origin origin-when-cross-origin same-origin strict-origin strict-origin-when-cross-origin unsafe-url"

	class Request {
		constructor(input, init) {
			if (arguments.length === 0) throw new TypeError("a Request needs a URL")
			if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("init is not an object")
			init ??= {}
			const from = requests.get(input)
			const s = from ? {...from} : {url: parseURL(input), method: "GET", mode: "cors", credentials: "same-origin", cache: "default",
				redirect: "follow", referrer: "about:client", referrerPolicy: "", integrity: "", keepalive: false, signal: null}
			s.body = null
			let signal = s.signal
			if (Reflect.ownKeys(Object(init)).length > 0 || init.signal !== undefined) {
				if (s.mode === "navigate") s.mode = "same-origin"
			}
			const {window, body, cache, credentials, duplex, headers, integrity, keepalive, method, mode, redirect, referrer, referrerPolicy} = init
			if (window !== undefined && window !== null) throw new TypeError("window must be null")
			if (referrer !== undefined) {
				const r = `${referrer}`
				if (r === "") s.referrer = ""
				else {
					let u
					try { u = new URL(r, n.base()) } catch { throw new TypeError("a bad referrer") }
					s.referrer = u.href === "about:client" || u.origin !== n.origin() ? "about:client" : u.href
				}
			}
			if (referrerPolicy !== undefined) s.referrerPolicy = choice(referrerPolicy, "referrer policy", policies)
			if (mode !== undefined) s.mode = choice(mode, "mode", "same-origin cors no-cors")
			if (credentials !== undefined) s.credentials = choice(credentials, "credentials mode", "omit same-origin include")
			if (cache !== undefined) s.cache = choice(cache, "cache mode", "default no-store reload no-cache force-cache only-if-cached")
			if (s.cache === "only-if-cached" && s.mode !== "same-origin") throw new TypeError("only-if-cached needs the mode same-origin")
			if (redirect !== undefined) s.redirect = choice(redirect, "redirect mode", "follow error manual")
			if (integrity !== undefined) s.integrity = `${integrity}`
			if (keepalive !== undefined) s.keepalive = !!keepalive
			if (method !== undefined) s.method = normalize(method)
			if (init.signal !== undefined) signal = init.signal
			if (signal !== null && !(signal instanceof AbortSignal)) throw new TypeError("signal is not an AbortSignal")
			s.signal = signal ? AbortSignal.any([signal]) : new AbortController().signal
			const nocors = s.mode === "no-cors"
			if (nocors && !/^(GET|HEAD|POST)$/.test(s.method)) throw new TypeError("the method needs CORS")
			let list = []
			if (from) list = of(headersOf, from.headers).list.slice()
			s.headers = newHeaders(nocors ? "request-no-cors" : "request")
			const h = of(headersOf, s.headers)
			if (headers !== undefined) fill(h, headers)
			else for (const [k, v] of list) append(h, k, v)
			const has = body !== undefined && body !== null
			if ((has || from?.body) && (s.method === "GET" || s.method === "HEAD")) throw new TypeError("GET and HEAD have no body")
			if (has) {
				const [b, type] = extract(body, s.keepalive)
				if (b.stream) {
					if (duplex === undefined) throw new TypeError("a stream body needs duplex: 'half'")
					if (s.mode !== "same-origin" && s.mode !== "cors") throw new TypeError("a stream body needs CORS")
				}
				s.body = b
				if (type !== null && getValue(h, "content-type") === null) append(h, "Content-Type", type)
			} else if (from?.body) {
				if (unusable(from.body)) throw new TypeError("the body was already used")
				// The body moves to the new request.
				s.body = from.body.stream ? newBody({stream: streams.proxy(from.body.stream)}) : newBody({bytes: from.body.bytes})
				from.body.used = true
			}
			if (duplex !== undefined) choice(duplex, "duplex", "half")
			requests.set(this, s)
		}
		get method() { return of(requests, this).method }
		get url() { return of(requests, this).url }
		get headers() { return of(requests, this).headers }
		get destination() { of(requests, this); return "" }
		get referrer() { return of(requests, this).referrer }
		get referrerPolicy() { return of(requests, this).referrerPolicy }
		get mode() { return of(requests, this).mode }
		get credentials() { return of(requests, this).credentials }
		get cache() { return of(requests, this).cache }
		get redirect() { return of(requests, this).redirect }
		get integrity() { return of(requests, this).integrity }
		get keepalive() { return of(requests, this).keepalive }
		get signal() { return of(requests, this).signal }
		get duplex() { of(requests, this); return "half" }
		get isReloadNavigation() { of(requests, this); return false }
		get isHistoryNavigation() { of(requests, this); return false }
		clone() {
			const s = of(requests, this)
			if (s.body && unusable(s.body)) throw new TypeError("the body was already used")
			const out = Object.create(Request.prototype)
			const h = of(headersOf, s.headers)
			requests.set(out, {...s, headers: newHeaders(h.guard, h.list.slice()), body: cloneBody(s.body), signal: AbortSignal.any([s.signal])})
			return out
		}
	}
	mixin(Request, requests)

	const reason = /^[\t\x20-\x7e\x80-\xff]*$/
	const nullBody = status => status === 101 || status === 103 || status === 204 || status === 205 || status === 304
	const newResponse = s => {
		const o = Object.create(Response.prototype)
		responses.set(o, s)
		return o
	}
	const state = (guard, list = []) => ({type: "default", url: "", redirected: false, status: 200, statusText: "", headers: newHeaders(guard, list), body: null})
	// initialize is what the constructor and Response.json share.
	const initialize = (s, init, body, type) => {
		if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("init is not an object")
		const status = init?.status === undefined ? 200 : init.status & 0xffff
		const statusText = init?.statusText === undefined ? "" : bytestring(init.statusText)
		if (status < 200 || status > 599) throw new RangeError("a status outside 200 to 599")
		if (!reason.test(statusText)) throw new TypeError("a bad status text")
		s.status = status, s.statusText = statusText
		const h = of(headersOf, s.headers)
		if (init?.headers !== undefined) fill(h, init.headers)
		if (body !== null) {
			if (nullBody(status)) throw new TypeError("a response with this status has no body")
			s.body = body
			if (type !== null && getValue(h, "content-type") === null) append(h, "Content-Type", type)
		}
		return s
	}
	class Response {
		constructor(body, init) {
			const s = state("response")
			const [b, type] = body === undefined || body === null ? [null, null] : extract(body)
			responses.set(this, initialize(s, init, b, type))
		}
		static error() { return newResponse({...state("immutable"), type: "error", status: 0}) }
		static redirect(url, status = 302) {
			const to = parseURL(url)
			status = status & 0xffff
			if (![301, 302, 303, 307, 308].includes(status)) throw new RangeError("not a redirect status")
			return newResponse({...state("immutable", [["location", to]]), status})
		}
		static json(data, init) {
			const text = JSON.stringify(data)
			if (text === undefined) throw new TypeError("the data has no JSON form")
			return newResponse(initialize(state("response"), init, newBody({bytes: n.utf8(text)}), "application/json"))
		}
		get type() { return of(responses, this).type }
		get url() { return of(responses, this).url.split("#")[0] }
		get redirected() { return of(responses, this).redirected }
		get status() { return of(responses, this).status }
		get ok() { const s = of(responses, this).status; return s >= 200 && s <= 299 }
		get statusText() { return of(responses, this).statusText }
		get headers() { return of(responses, this).headers }
		clone() {
			const s = of(responses, this)
			if (s.body && unusable(s.body)) throw new TypeError("the body was already used")
			const h = of(headersOf, s.headers)
			return newResponse({...s, headers: newHeaders(h.guard, h.list.slice()), body: cloneBody(s.body)})
		}
	}
	mixin(Response, responses)

	const dataURL = url => {
		const at = url.indexOf(",")
		if (at < 0) return null
		let type = url.slice(5, at).replace(space, "")
		const base64 = /; *base64$/i.exec(type)
		if (base64) type = type.slice(0, base64.index)
		if (type.startsWith(";")) type = "text/plain" + type
		if (!/^[!#$%&'*+\-.^_`|~0-9A-Za-z]+\/[!#$%&'*+\-.^_`|~0-9A-Za-z]+/.test(type)) type = "text/plain;charset=US-ASCII"
		let bytes = n.utf8(url.slice(at + 1))
		let size = 0
		const hex = c => c >= 48 && c <= 57 ? c - 48 : (c | 32) >= 97 && (c | 32) <= 102 ? (c | 32) - 87 : -1
		for (let i = 0; i < bytes.length; i++, size++) {
			let c = bytes[i]
			if (c === 37 && i + 2 < bytes.length && hex(bytes[i + 1]) >= 0 && hex(bytes[i + 2]) >= 0)
				c = hex(bytes[i + 1]) << 4 | hex(bytes[i + 2]), i += 2
			bytes[size] = c
		}
		bytes = bytes.subarray(0, size)
		if (base64) {
			let text = ""
			for (let i = 0; i < size; i += 32768) text += String.fromCharCode.apply(null, bytes.subarray(i, i + 32768))
			try { text = atob(text) } catch { return null }
			bytes = Uint8Array.from(text, c => c.charCodeAt(0))
		}
		return {bytes, type}
	}

	// local answers a data: or blob: URL without the host, or returns null.
	const local = (r, url) => {
		const head = {url, status: 200, statusText: "OK", type: "basic", redirected: false, headers: []}
		let bytes
		if (url.startsWith("data:")) {
			const data = dataURL(url.split("#")[0])
			if (!data) return undefined
			bytes = data.bytes
			head.headers.push(["content-type", data.type])
		} else {
			const b = blob.resolve(url)
			if (!b || r.method !== "GET") return undefined
			bytes = blob.bytes(b)
			head.headers.push(["content-type", blob.type(b)], ["content-length", `${bytes.length}`])
		}
		return [head, bytes]
	}

	const encodeRequest = (r, extra) => P.pack({url: r.url, method: r.method, headers: r.headers, mode: r.mode, credentials: r.credentials,
		cache: r.cache, redirect: r.redirect, referrer: r.referrer, referrerPolicy: r.referrerPolicy, integrity: r.integrity, keepalive: r.keepalive, ...extra})

	// start sends a request, given with its headers as a list and its body as
	// bytes, and returns a function that stops it. done gets an error or the
	// head of the response and its body.
	const start = (r, bytes, done) => {
		let handle = null, stopped = false
		const finish = (head, body) => {
			if (stopped) return
			if (r.method === "HEAD" || r.method === "CONNECT" || nullBody(head.status) || head.status === 0) body = null
			done(null, head, body)
		}
		if (/^(data|blob):/.test(r.url)) {
			const answer = n.allowed(r.url) ? local(r, r.url) : undefined
			n.post(() => {
				if (stopped) return
				if (!answer) done(new TypeError("Failed to fetch"))
				else finish(answer[0], newBody({bytes: answer[1]}))
			})
		} else {
			try {
				handle = n.fetch(encodeRequest(r), bytes, (error, head, hasBody) => {
					if (stopped) return
					if (error !== null) done(new TypeError(error))
					else finish(head, hasBody ? newBody({handle}) : null)
				})
			} catch (e) {
				n.post(() => { if (!stopped) done(e) })
			}
		}
		return () => {
			stopped = true
			if (handle) n.abort(handle)
		}
	}

	// sync does a request and waits. It gives [head, bytes] or the name of the
	// error.
	const sync = (r, bytes, timeout) => {
		if (/^(data|blob):/.test(r.url)) return (n.allowed(r.url) && local(r, r.url)) || "NetworkError"
		try { return n.fetchSync(encodeRequest(r, {timeout}), bytes) } catch { return "NetworkError" }
	}

	const fetch = function fetch(input, init) {
		let resolve, reject
		const promise = new Promise((a, b) => { resolve = a, reject = b })
		try {
			if (arguments.length === 0) throw new TypeError("fetch needs a URL")
			const request = new Request(input, init)
			const s = of(requests, request)
			const signal = s.signal
			if (signal.aborted) {
				if (s.body?.stream) s.body.stream.cancel(signal.reason).catch(() => {})
				throw signal.reason
			}
			let stop = null, body = null
			const abort = () => {
				stop?.()
				reject(signal.reason)
				if (s.body?.stream && !streams.locked(s.body.stream)) s.body.stream.cancel(signal.reason).catch(() => {})
				if (body) {
					body.reason = signal.reason
					if (body.stream) streams.error(body.stream, signal.reason)
					if (body.handle) n.abort(body.handle)
				}
			}
			signal.addEventListener("abort", abort, {once: true})
			const send = bytes => {
				if (signal.aborted) return
				if (s.keepalive && bytes && bytes.length > 65536) return reject(new TypeError("the body is too large to be kept alive"))
				stop = start({...s, headers: of(headersOf, s.headers).list}, bytes, (error, head, b) => {
					if (error !== null) return reject(error)
					body = b
					const out = state("immutable", head.headers)
					Object.assign(out, {type: head.type, url: head.url || s.url, redirected: head.redirected, status: head.status,
						statusText: head.statusText, body: b})
					if (head.status === 0 && head.type !== "opaqueredirect") out.url = ""
					resolve(newResponse(out))
				})
			}
			if (!s.body) send(null)
			else if (s.body.stream) consume(s.body).then(send, reject)
			else s.body.used = true, send(s.body.bytes)
		} catch (e) { reject(e) }
		return promise
	}

	const sendBeacon = function sendBeacon(url, data = null) {
		const to = parseURL(url)
		if (!/^https?:/.test(to)) throw new TypeError("a beacon needs http or https")
		let bytes = null, type = null
		if (data !== null) {
			const [b, t] = extract(data, true)
			bytes = b.bytes, type = t
		}
		if (bytes && bytes.length > 65536) return false
		try {
			n.fetch(encodeRequest({url: to, method: "POST", headers: type ? [["Content-Type", type]] : [],
				mode: type && !safelisted("content-type", type) ? "cors" : "no-cors", credentials: "include", keepalive: true}), bytes, () => {})
		} catch { return false }
		return true
	}

	// take gives the host [content type, ok, handle or bytes] of a response and
	// uses up its body.
	const take = v => {
		const s = responses.get(v)
		if (!s) throw new TypeError("not a Response")
		const b = s.body
		if (b && (unusable(b) || b.stream)) throw new TypeError("the body cannot be read")
		if (b) b.used = true
		return [getValue(of(headersOf, s.headers), "content-type") ?? "", s.status >= 200 && s.status <= 299, b === null ? null : b.handle ?? b.bytes]
	}

	P.finish(Headers), P.finish(Request), P.finish(Response)
	return {
		globals: {Headers, Request, Response, fetch, sendBeacon},
		localScript: url => {
			const result = local({method:"GET"}, url)
			return result && [result[0].headers[0][1],result[1]]
		},
		take, sync, local, extract, start, consume, stream, read, append, normalize, parseURL, safelisted, forbiddenRequest, name_, value_, getValue,
		isResponse: v => responses.has(v),
		response: v => of(responses, v),
	}
})
