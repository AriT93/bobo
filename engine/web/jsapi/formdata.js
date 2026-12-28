// FormData from XMLHttpRequest, and the three encodings of forms from HTML.
((n, load, P) => {
	"use strict"
	const {TypeError, WeakMap, Event, of} = P
	const forms = new WeakMap, events = new WeakMap
	const blob = load("blob")

	// entry makes the entry of a name and a value.
	const entry = (name, value, filename) => {
		name = `${name}`.toWellFormed()
		if (!blob.is(value)) {
			if (filename !== undefined) throw new TypeError("the value is not a Blob")
			return [name, `${value}`.toWellFormed()]
		}
		if (!blob.isFile(value)) value = blob.file(blob.bytes(value), blob.type(value), filename === undefined ? "blob" : `${filename}`.toWellFormed())
		else if (filename !== undefined) value = blob.file(blob.bytes(value), blob.type(value), `${filename}`.toWellFormed(), value.lastModified)
		return [name, value]
	}
	const make = list => {
		const f = Object.create(FormData.prototype)
		forms.set(f, list)
		return f
	}
	// filled takes what the host lists: [name, value], or [name, null] for a
	// file input without files.
	const filled = list => list.map(([name, value]) => [name, value ?? blob.file(new P.Uint8Array(0), "application/octet-stream", "")])

	class FormData {
		constructor(form = undefined, submitter) {
			forms.set(this, [])
			if (form === undefined) return
			forms.set(this, filled(n.formEntries(form, submitter)))
			n.fire(form, new FormDataEvent("formdata", {bubbles: true, formData: this}))
		}
		append(name, value, filename) {
			if (arguments.length < 2) throw new TypeError("append needs a name and a value")
			of(forms, this).push(entry(name, value, filename))
		}
		set(name, value, filename) {
			if (arguments.length < 2) throw new TypeError("set needs a name and a value")
			const list = of(forms, this), e = entry(name, value, filename)
			let at = list.findIndex(v => v[0] === e[0])
			if (at < 0) list.push(e)
			else {
				list[at] = e
				for (let i = list.length - 1; i > at; i--) if (list[i][0] === e[0]) list.splice(i, 1)
			}
		}
		delete(name) {
			const list = of(forms, this)
			name = `${name}`.toWellFormed()
			for (let i = list.length - 1; i >= 0; i--) if (list[i][0] === name) list.splice(i, 1)
		}
		get(name) { name = `${name}`.toWellFormed(); return of(forms, this).find(v => v[0] === name)?.[1] ?? null }
		getAll(name) { name = `${name}`.toWellFormed(); return of(forms, this).filter(v => v[0] === name).map(v => v[1]) }
		has(name) { name = `${name}`.toWellFormed(); return of(forms, this).some(v => v[0] === name) }
		forEach(f, self) {
			const list = of(forms, this)
			for (let i = 0; i < list.length; i++) f.call(self, list[i][1], list[i][0], this)
		}
		entries() { return iterate(this, e => [e[0], e[1]]) }
		keys() { return iterate(this, e => e[0]) }
		values() { return iterate(this, e => e[1]) }
	}
	const iteratorProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())))
	const iterate = (form, f) => {
		const list = of(forms, form)
		let i = 0
		return Object.create(iteratorProto, {next: {value: () => i < list.length ? {value: f(list[i++]), done: false} : {value: undefined, done: true}}})
	}
	Object.defineProperty(FormData.prototype, Symbol.iterator, {value: FormData.prototype.entries, writable: true, configurable: true})

	class FormDataEvent extends Event {
		constructor(type, init) {
			super(type, init)
			if (!forms.has(init?.formData)) throw new TypeError("formData is not a FormData")
			events.set(this, init.formData)
		}
		get formData() { return of(events, this) }
	}

	const crlf = s => s.replace(/\r\n|\r|\n/g, "\r\n")
	const escape = s => s.replace(/\n/g, "%0A").replace(/\r/g, "%0D").replace(/"/g, "%22")
	const urlencode = bytes => {
		let s = ""
		for (const b of bytes)
			s += b === 32 ? "+" : b === 42 || b === 45 || b === 46 || b === 95 || b >= 48 && b <= 57 || (b | 32) >= 97 && (b | 32) <= 122
				? String.fromCharCode(b) : "%" + (b < 16 ? "0" : "") + b.toString(16).toUpperCase()
		return s
	}
	// encode gives the body and the content type of a list in one of the three
	// encodings. utf8 turns a string into bytes of the encoding of the form.
	const encode = (list, type, utf8 = n.utf8) => {
		const name = v => blob.is(v) ? v.name : v
		if (type === "text/plain")
			return [utf8(list.map(([k, v]) => `${crlf(k)}=${crlf(name(v))}\r\n`).join("")), type]
		if (type !== "multipart/form-data") {
			const text = list.map(([k, v]) => `${urlencode(utf8(crlf(k)))}=${urlencode(utf8(crlf(name(v))))}`).join("&")
			return [n.utf8(text), "application/x-www-form-urlencoded"]
		}
		const boundary = "----BoboFormBoundary" + Array.from(n.random(16), b => (b % 36).toString(36)).join("")
		const chunks = []
		for (const [k, v] of list) {
			let head = `--${boundary}\r\nContent-Disposition: form-data; name="${escape(crlf(k))}"`
			if (blob.is(v))
				chunks.push(utf8(`${head}; filename="${escape(v.name)}"\r\nContent-Type: ${v.type || "application/octet-stream"}\r\n\r\n`),
					blob.bytes(v), n.utf8("\r\n"))
			else chunks.push(utf8(`${head}\r\n\r\n${crlf(v)}\r\n`))
		}
		chunks.push(n.utf8(`--${boundary}--\r\n`))
		return [blob.concat(chunks), `multipart/form-data; boundary=${boundary}`]
	}

	// submit fires formdata for the entries of a form that is being sent and
	// encodes them.
	const submit = (form, entries, type, charset) => {
		const data = make(filled(entries))
		n.fire(form, new FormDataEvent("formdata", {bubbles: true, formData: data}))
		return encode(forms.get(data), type, charset === "UTF-8" ? n.utf8 : s => n.encodeForm(charset, s))
	}

	// parse reads a body of one of the two encodings that have a parser.
	const parse = (bytes, type) => {
		const essence = type.split(";")[0].trim().toLowerCase()
		if (essence === "application/x-www-form-urlencoded") return make([...new P.URLSearchParams(n.string(bytes))])
		const boundary = /;\s*boundary=(?:"([^"]*)"|([^;\s]*))/i.exec(type)
		if (essence !== "multipart/form-data" || !boundary) throw new TypeError("the body is not a form")
		return make(n.multipart(bytes, boundary[1] ?? boundary[2]).map(([name, data, filename, kind]) =>
			[name, filename === null ? n.string(data) : blob.file(data, kind || "text/plain", filename)]))
	}

	P.finish(FormData), P.finish(FormDataEvent)
	return {
		globals: {FormData, FormDataEvent},
		make, submit, encode, parse,
		is: v => forms.has(v),
		list: v => of(forms, v),
	}
})
