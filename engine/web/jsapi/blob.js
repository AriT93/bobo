// Blob and File with their readers and addresses, from the File API, and
// ProgressEvent from XMLHttpRequest.
((n, load, P) => {
	"use strict"
	const {Promise, TypeError, DOMException, Uint8Array, ArrayBuffer, Map, WeakMap, Event, EventTarget, of} = P
	const shared = n.shared() // by all windows of the process
	const blobs = shared.blobs ??= new WeakMap, files = shared.files ??= new WeakMap, urls = shared.urls ??= new Map
	const events = new WeakMap

	// bytesOfSource copies a BufferSource, or returns null.
	const copy = v => {
		if (ArrayBuffer.isView(v)) return new Uint8Array(v.buffer, v.byteOffset, v.byteLength).slice()
		try { return new Uint8Array(ArrayBuffer.prototype.slice.call(v, 0)) } catch { return null }
	}
	const concat = chunks => {
		let size = 0
		for (const c of chunks) size += c.length
		const all = new Uint8Array(size)
		let at = 0
		for (const c of chunks) all.set(c, at), at += c.length
		return all
	}
	const mime = t => /^[\x20-\x7e]*$/.test(t) ? t.toLowerCase() : ""

	// make wraps bytes that nothing else can reach.
	const make = (bytes, type, C = Blob) => {
		const b = Object.create(C.prototype)
		blobs.set(b, {bytes, type})
		return b
	}
	const gather = (parts, endings) => {
		if (typeof parts !== "object" && typeof parts !== "function" || parts === null) throw new TypeError("the parts are not a sequence")
		const chunks = []
		for (const part of parts) {
			const blob = blobs.get(part)
			if (blob) chunks.push(blob.bytes)
			else {
				const bytes = copy(part)
				if (bytes) chunks.push(bytes)
				else {
					let s = `${part}`
					if (endings === "native") s = s.replace(/\r\n|\r|\n/g, "\n")
					chunks.push(n.utf8(s))
				}
			}
		}
		return concat(chunks)
	}
	const options = o => {
		if (o !== undefined && o !== null && typeof o !== "object" && typeof o !== "function") throw new TypeError("the options are not an object")
		const endings = o?.endings === undefined ? "transparent" : `${o.endings}`
		if (endings !== "transparent" && endings !== "native") throw new TypeError("a bad value of endings")
		return {endings, type: o?.type === undefined ? "" : mime(`${o.type}`)}
	}

	class Blob {
		constructor(parts, opts) {
			const {endings, type} = options(opts)
			blobs.set(this, {bytes: parts === undefined ? new Uint8Array(0) : gather(parts, endings), type})
		}
		get size() { return of(blobs, this).bytes.length }
		get type() { return of(blobs, this).type }
		slice(start, end, type) {
			const {bytes} = of(blobs, this)
			const at = (v, or) => {
				if (v === undefined) return or
				v = Math.trunc(+v) || 0
				return v < 0 ? Math.max(bytes.length + v, 0) : Math.min(v, bytes.length)
			}
			const from = at(start, 0), to = Math.max(at(end, bytes.length), from)
			// The bytes of a blob never change, so a slice may share them.
			return make(bytes.subarray(from, to), type === undefined ? "" : mime(`${type}`))
		}
		stream() {
			const {bytes} = of(blobs, this)
			let at = 0
			return load("streams").create({pull(c) {
				if (at < bytes.length) c.enqueue(bytes.slice(at, at += 65536))
				if (at >= bytes.length) c.close()
			}})
		}
		text() { return promise(this, b => n.string(b)) }
		arrayBuffer() { return promise(this, b => b.slice().buffer) }
		bytes() { return promise(this, b => b.slice()) }
	}
	const promise = (blob, f) => {
		const s = blobs.get(blob)
		if (!s) return Promise.reject(new TypeError("Illegal invocation"))
		return new Promise((resolve, reject) => n.post(() => {
			try { resolve(f(s.bytes)) } catch (e) { reject(e) }
		}))
	}

	class File extends Blob {
		constructor(parts, name, opts) {
			if (arguments.length < 2) throw new TypeError("a File needs parts and a name")
			super(parts, opts)
			const modified = opts?.lastModified
			files.set(this, {name: `${name}`.toWellFormed(), lastModified: modified === undefined ? Date.now() : Math.trunc(+modified) || 0})
		}
		get name() { return of(files, this).name }
		get lastModified() { return of(files, this).lastModified }
	}
	const file = (bytes, type, name, lastModified = Date.now()) => {
		const f = make(bytes, type, File)
		files.set(f, {name, lastModified})
		return f
	}

	class ProgressEvent extends Event {
		constructor(type, init) {
			super(type, init)
			events.set(this, {computable: !!init?.lengthComputable, loaded: +(init?.loaded ?? 0), total: +(init?.total ?? 0)})
		}
		get lengthComputable() { return of(events, this).computable }
		get loaded() { return of(events, this).loaded }
		get total() { return of(events, this).total }
	}
	// progress fires a ProgressEvent.
	const progress = (target, type, loaded = 0, total = 0) =>
		n.fire(target, new ProgressEvent(type, {lengthComputable: total > 0, loaded, total}))

	const base64 = bytes => {
		let s = ""
		for (let i = 0; i < bytes.length; i += 32768) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 32768))
		return s
	}
	const readers = new WeakMap
	function read(reader, blob, convert) {
		const r = of(readers, reader), b = blobs.get(blob)
		if (!b) throw new TypeError("not a Blob")
		if (r.state === 1) throw new DOMException("the reader is busy", "InvalidStateError")
		r.state = 1, r.result = null, r.error = null
		const turn = ++r.turn, size = b.bytes.length
		const step = f => n.post(() => { if (r.turn === turn) f() })
		step(() => {
			progress(reader, "loadstart", 0, size)
			step(() => {
				if (size) progress(reader, "progress", size, size)
				step(() => {
					r.state = 2
					let type = "load"
					try { r.result = convert(b) } catch (e) { r.error = e, type = "error" }
					progress(reader, type, size, size)
					if (r.state !== 1) progress(reader, "loadend", size, size)
				})
			})
		})
	}
	class FileReader extends EventTarget {
		constructor() {
			super()
			readers.set(this, {state: 0, result: null, error: null, turn: 0})
		}
		get readyState() { return of(readers, this).state }
		get result() { return of(readers, this).result }
		get error() { return of(readers, this).error }
		readAsArrayBuffer(blob) { read(this, blob, b => b.bytes.slice().buffer) }
		readAsBinaryString(blob) { read(this, blob, b => base64(b.bytes)) }
		readAsText(blob, label) {
			read(this, blob, b => {
				const charset = /charset="?([^";]+)/i.exec(b.type)
				const [decoder] = (label !== undefined && n.decoder(`${label}`, false, false)) ||
					(charset && n.decoder(charset[1], false, false)) || n.decoder("utf-8", false, false)
				return n.decode(decoder, b.bytes, false)
			})
		}
		readAsDataURL(blob) { read(this, blob, b => `data:${b.type || "application/octet-stream"};base64,${btoa(base64(b.bytes))}`) }
		abort() {
			const r = of(readers, this)
			if (r.state !== 1) {
				r.result = null
				return
			}
			r.state = 2, r.result = null, r.turn++
			r.error = new DOMException("the read was aborted", "AbortError")
			progress(this, "abort")
			if (r.state !== 1) progress(this, "loadend")
		}
	}
	for (const [name, value] of [["EMPTY", 0], ["LOADING", 1], ["DONE", 2]])
		for (const o of [FileReader, FileReader.prototype]) Object.defineProperty(o, name, {value, enumerable: true})
	P.handlers(FileReader, "loadstart", "progress", "load", "abort", "error", "loadend")

	const createObjectURL = blob => {
		if (!blobs.has(blob)) throw new TypeError("not a Blob")
		const random = n.random(16)
		random[6] = random[6] & 0x0f | 0x40, random[8] = random[8] & 0x3f | 0x80 // a version 4 UUID
		const hex = Array.from(random, b => b.toString(16).padStart(2, "0")).join("")
		const url = `blob:${n.origin()}/${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
		urls.set(url, blob)
		return url
	}
	const revokeObjectURL = url => { urls.delete(`${url}`.split("#")[0]) }

	const lists = new WeakMap
 class FileList {
 constructor() { throw new TypeError("Illegal constructor") }
 get length() { return of(lists,this).length }
 item(i) { return of(lists,this)[i >>> 0] ?? null }
 [Symbol.iterator]() { return of(lists,this)[Symbol.iterator]() }
 }
 const list = values => {
 const result = Object.create(FileList.prototype)
 lists.set(result, values)
 for (let i=0;i<values.length;i++) Object.defineProperty(result,i,{value:values[i],enumerable:true})
 return result
 }
 P.finish(FileList)
	const transfers = new WeakMap
	class DataTransferItemList {
		constructor(files, fileList) { this.files = files; this.fileList = fileList }
		get length() { return this.files.length }
		item(i) { return this.files[i >>> 0] === undefined ? null : this.itemFor(this.files[i >>> 0]) }
		add(file) {
			if (!files.has(file)) throw new TypeError("parameter is not a File")
			const i = this.files.length
			this.files.push(file)
			Object.defineProperty(this.fileList, i, {value: file, enumerable: true})
			return this.itemFor(file)
		}
		itemFor(file) {
			return {kind: "file", type: of(blobs, file).type, getAsFile: () => file, getAsString: callback => callback(null)}
		}
		*[Symbol.iterator]() { for (const file of this.files) yield this.itemFor(file) }
	}
	class DataTransfer {
		constructor() {
			const values = []
			const fileList = list(values)
			const state = {values, fileList, items: new DataTransferItemList(values, fileList)}
			transfers.set(this, state)
		}
		get files() { return of(transfers, this).fileList }
		get items() { return of(transfers, this).items }
		get dropEffect() { return "none" }
		set dropEffect(_) {}
		get effectAllowed() { return "uninitialized" }
		set effectAllowed(_) {}
		get types() { return of(transfers, this).values.length ? ["Files"] : [] }
		clearData() {}
		getData() { return "" }
		setData() {}
		setDragImage() {}
	}
	P.finish(DataTransfer)
 class FileReaderSync {
		readAsArrayBuffer(b) { return of(blobs, b).bytes.slice().buffer }
		readAsText(b, label = "utf-8") {
			const bytes = of(blobs, b).bytes
			const decoder = n.decoder(`${label}`, false, false) || n.decoder("utf-8", false, false)
			return n.decode(decoder[0], bytes, false)
		}
		readAsBinaryString(b) { return atob(base64(of(blobs, b).bytes)) }
		readAsDataURL(b) {
			const {bytes, type} = of(blobs, b)
			return `data:${type || "application/octet-stream"};base64,${base64(bytes)}`
		}
	}
	P.finish(FileReaderSync)
	P.finish(Blob), P.finish(File), P.finish(FileReader), P.finish(ProgressEvent)
	return {
		globals: {Blob, FileReaderSync, FileList, File, FileReader, ProgressEvent, DataTransfer, createObjectURL, revokeObjectURL},
		make, file, list, listValues: v => of(lists, v).slice(), concat, copy, progress,
		is: v => blobs.has(v),
		isFile: v => files.has(v),
		bytes: v => of(blobs, v).bytes,
		type: v => of(blobs, v).type,
		// document is what a frame loads from an address.
		document: url => {
			const b = blobs.get(urls.get(`${url}`.split("#")[0]))
			return b ? [b.bytes, b.type] : null
		},
		resolve: url => urls.get(`${url}`.split("#")[0]),
	}
})
