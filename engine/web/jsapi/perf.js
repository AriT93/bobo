// Marks and measures from User Timing and requestIdleCallback. The clock is
// that of performance.now, which is coarse.
((n, load, P) => {
	"use strict"
	const {TypeError, DOMException, Map, WeakMap, of} = P
	const entries = new WeakMap, deadlines = new WeakMap
	const list = []

	class PerformanceEntry {
		constructor() { throw new TypeError("Illegal constructor") }
		get name() { return of(entries, this).name }
		get entryType() { return of(entries, this).type }
		get startTime() { return of(entries, this).start }
		get duration() { return of(entries, this).duration }
		toJSON() { const {name, type, start, duration} = of(entries, this); return {name, entryType: type, startTime: start, duration} }
	}
	class PerformanceMark extends PerformanceEntry {
		get detail() { return of(entries, this).detail }
	}
	class PerformanceMeasure extends PerformanceEntry {
		get detail() { return of(entries, this).detail }
	}
	const make = (C, state) => {
		const e = Object.create(C.prototype)
		entries.set(e, state)
		if (list.length >= 10000) list.shift()
		list.push(e)
		return e
	}
	const detailOf = d => d === undefined || d === null ? null : load("messaging").clone(d)[0]
	const time = v => {
		if (typeof v === "number") {
			if (v < 0) throw new TypeError("a negative time")
			return v
		}
		const name = `${v}`
		for (let i = list.length - 1; i >= 0; i--) {
			const e = entries.get(list[i])
			if (e.type === "mark" && e.name === name) return e.start
		}
		if (name === "navigationStart") return 0
		throw new DOMException(`there is no mark ${name}`, "SyntaxError")
	}

	function mark(name, options) {
		if (arguments.length === 0) throw new TypeError("mark needs a name")
		const start = options?.startTime === undefined ? n.now() : +options.startTime
		if (start < 0) throw new TypeError("a negative time")
		return make(PerformanceMark, {name: `${name}`, type: "mark", start, duration: 0, detail: detailOf(options?.detail)})
	}
	function measure(name, from, to) {
		if (arguments.length === 0) throw new TypeError("measure needs a name")
		let start = 0, end, detail = null
		if (typeof from === "object" && from !== null) {
			const {start: s, end: e, duration, detail: d} = from
			if (to !== undefined || s === undefined && e === undefined || s !== undefined && e !== undefined && duration !== undefined)
				throw new TypeError("a bad set of options")
			if (s !== undefined) start = time(s)
			if (e !== undefined) end = time(e)
			if (duration !== undefined) {
				if (s === undefined) start = end - time(duration)
				else end = start + time(duration)
			}
			detail = detailOf(d)
		} else {
			if (from !== undefined) start = time(from)
			if (to !== undefined) end = time(to)
		}
		end ??= n.now()
		return make(PerformanceMeasure, {name: `${name}`, type: "measure", start, duration: end - start, detail})
	}
	const clear = type => name => {
		for (let i = list.length - 1; i >= 0; i--) {
			const e = entries.get(list[i])
			if (e.type === type && (name === undefined || e.name === `${name}`)) list.splice(i, 1)
		}
	}
	const sorted = f => list.filter(v => f(entries.get(v))).sort((a, b) => entries.get(a).start - entries.get(b).start)
	const clearMarks = clear("mark"), clearMeasures = clear("measure")
	const getEntries = () => sorted(() => true)
	const getEntriesByType = type => sorted(e => e.type === `${type}`)
	const getEntriesByName = (name, type) => sorted(e => e.name === `${name}` && (type === undefined || e.type === `${type}`))

	const idle = new Map
	let last = 0
	class IdleDeadline {
		constructor() { throw new TypeError("Illegal constructor") }
		get didTimeout() { return of(deadlines, this).timeout }
		timeRemaining() {
			const s = of(deadlines, this)
			return s.timeout ? 0 : Math.max(0, 50 - (n.now() - s.start))
		}
	}
	function requestIdleCallback(callback, options) {
		if (typeof callback !== "function") throw new TypeError("not a function")
		const id = ++last
		// The page is never busy with anything but its own tasks, so idle is soon.
		idle.set(id, P.setTimeout(() => {
			idle.delete(id)
			const d = Object.create(IdleDeadline.prototype)
			deadlines.set(d, {timeout: false, start: n.now()})
			try { callback(d) } catch (e) { n.report(e) }
		}, 1))
		return id
	}
	function cancelIdleCallback(id) {
		P.clearTimeout(idle.get(id))
		idle.delete(id)
	}

	function toJSON() { return {timeOrigin: this.timeOrigin} }
	P.finish(PerformanceEntry), P.finish(PerformanceMark), P.finish(PerformanceMeasure), P.finish(IdleDeadline)
	return {globals: {PerformanceEntry, PerformanceMark, PerformanceMeasure, IdleDeadline, requestIdleCallback, cancelIdleCallback,
		mark, measure, clearMarks, clearMeasures, getEntries, getEntriesByType, getEntriesByName, toJSON}}
})
