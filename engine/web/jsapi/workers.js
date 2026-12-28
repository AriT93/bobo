// Only the packed message and the numbers of its ports cross a runtime.
((n, load, P) => {
	"use strict"
	const {EventTarget, TypeError, of} = P
	const messages = load("messaging")
	const ids = new WeakMap, targets = new Map
	const send = (id, value, options) => {
		const list = messages.transferList(options)
		if (list.some(v => v === null || typeof v !== "object" && typeof v !== "function"))
			throw new TypeError("a transferable must be an object")
		const [text, ports] = messages.pack(value, list, id)
		n.sendWorker(id, text, ports)
	}
	class Worker extends EventTarget {
		constructor(scriptURL, options = {}) {
			super()
			if (!arguments.length) throw new TypeError("a Worker needs a URL")
			const ref = `${scriptURL}`
			let url
			try { url = new P.URL(ref, n.base()).href }
			catch { throw new P.DOMException("invalid worker URL", "SyntaxError") }
			const type = options?.type === undefined ? "classic" : `${options.type}`
			const credentials = options?.credentials === undefined ? "same-origin" : `${options.credentials}`
			if (!["classic", "module"].includes(type) || !["omit", "same-origin", "include"].includes(credentials))
				throw new TypeError("invalid worker options")
			const name = options?.name === undefined ? "" : `${options.name}`
			const local = /^(blob|data):/.test(url) ? load("fetch").local({method:"GET"}, url) : null
			const id = n.startWorker(url, name, type === "module", credentials, local?.[0].headers[0][1], local?.[1])
			ids.set(this, id)
			targets.set(id, this)
		}
		postMessage(value, options) {
			if (!arguments.length) throw new TypeError("postMessage needs a message")
			send(of(ids, this), value, options)
		}
		terminate() {
			const id = of(ids, this)
			n.stopWorker(id)
			targets.delete(id)
		}
	}
	P.handlers(Worker, "message", "messageerror", "error")
	P.finish(Worker)
	function postMessage(value, options) {
		if (!arguments.length) throw new TypeError("postMessage needs a message")
		send(0, value, options)
	}
	const receive = (text, ports, id) => {
		const target = id ? targets.get(id) : globalThis
		if (target) messages.receive(text, ports, "", null, target)
	}
	const error = (id, message, filename, lineno, colno) => {
		const target = targets.get(id)
		if (!target) return
		const event = message === null ? new P.Event("error") :
			new P.ErrorEvent("error", {message, filename, lineno, colno, error:null, cancelable:true})
		if (n.fire(target, event) && message !== null) n.workerError(message, filename, lineno, colno)
	}
	const module = promise => promise.catch(e => n.report(e))
	return {globals: {Worker, postMessage}, receive, error, module, done: id => targets.delete(id)}
})
