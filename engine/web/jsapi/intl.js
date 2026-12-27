// A small Intl: the formats of numbers, dates, relative times and lists,
// collation and plural rules. Numbers and plural rules follow the locale as far
// as golang.org/x/text knows it. The words and date orders are those of English,
// German, French and Spanish, else English.
(n => {
	"use strict"
	const {defineProperty, assign, entries} = Object
	const DEFAULT = "en-US"
	const language = l => l.split("-")[0]

	// canonical gives the requested locales in their canonical form.
	const canonical = locales => {
		if (locales === undefined) return []
		return (typeof locales === "string" ? [locales] : Array.from(locales, String)).map(l => {
			const c = n.intlLocale(l)
			if (c === "!") throw new RangeError("Invalid language tag: " + l)
			return c
		}).filter(c => c !== "")
	}
	const pick = (locales, known) => canonical(locales).find(l => !known || known(l)) ?? DEFAULT
	const object = o => o === undefined ? {} : Object(o)
	const choice = (o, name, allowed, fallback) => {
		const v = o[name]
		if (v === undefined) return fallback
		const s = typeof allowed[0] === "boolean" ? Boolean(v) : String(v)
		if (!allowed.includes(s)) throw new RangeError("Invalid value for " + name)
		return s
	}
	const digits = (o, name, lo, hi) => {
		const v = o[name]
		if (v === undefined) return undefined
		const k = Math.floor(Number(v))
		if (!(k >= lo && k <= hi)) throw new RangeError(name + " is out of range")
		return k
	}

	// Decimal numbers as strings, so that rounding is that of the digits shown.
	const plain = x => {
		const s = String(Math.abs(x))
		const m = /^(\d)(?:\.(\d+))?e([+-]\d+)$/.exec(s)
		if (!m) return s
		const d = m[1] + (m[2] ?? ""), e = Number(m[3])
		return e < 0 ? "0." + "0".repeat(-e - 1) + d : d + "0".repeat(e - d.length + 1)
	}
	// round rounds half away from zero to p fraction digits, which may be negative.
	const round = (s, p) => {
		const [i, f = ""] = s.split(".")
		const all = (i + f).split("").map(Number)
		const keep = i.length + p
		if (keep >= all.length) return s
		let up = keep >= 0 && all[keep] >= 5
		const d = all.slice(0, Math.max(keep, 0))
		for (let k = d.length - 1; up && k >= 0; k--) up = d[k] === 9, d[k] = up ? 0 : d[k] + 1
		if (up) d.unshift(1)
		const point = d.length - p
		if (p <= 0) return d.length ? d.join("") + "0".repeat(-p) : "0"
		return d.slice(0, point).join("") + "." + d.slice(point).join("")
	}
	const trim = (s, min) => {
		let [i, f = ""] = s.split(".")
		f = f.replace(/0+$/, "")
		if (f.length < min) f += "0".repeat(min - f.length)
		return f ? i + "." + f : i
	}
	// significant is the fraction digits that show sig digits of s.
	const significant = (s, sig) => {
		const [i, f = ""] = s.split(".")
		return i !== "0" ? sig - i.length : sig + /^0*/.exec(f)[0].length
	}

	const symbols = new Map
	const signs = locale => {
		let s = symbols.get(locale)
		if (s) return s
		const sample = n.intlSymbols(locale)
		const d = sample.match(/\p{Nd}/gu) ?? "12345675".split("")
		const zero = d[0].codePointAt(0) - 1
		const between = sample.split(/\p{Nd}+/u).filter((v, i, a) => i > 0 && i < a.length - 1)
		const runs = sample.match(/\p{Nd}+/gu) ?? []
		s = {zero, minus: /^\P{Nd}*/u.exec(sample)[0] || "-", decimal: between.at(-1) ?? ".",
			group: between.length > 1 ? between[0] : "", size: runs.at(-2)?.length ?? 3,
			above: runs.length > 3 ? runs.at(-3).length : runs.at(-2)?.length ?? 3,
			minimum: ["es", "pl", "pt"].includes(language(locale)) && locale !== "pt-BR" ? 5 : 4}
		if (symbols.size > 32) symbols.clear()
		symbols.set(locale, s)
		return s
	}
	const localDigits = (s, zero) => zero === 48 ? s : s.replace(/\d/g, d => String.fromCodePoint(zero + Number(d)))

	const currencies = {USD: "$", EUR: "€", GBP: "£", JPY: "¥", CNY: "CN¥", INR: "₹", CAD: "CA$", AUD: "A$", NZD: "NZ$", HKD: "HK$", MXN: "MX$", BRL: "R$", KRW: "₩", ILS: "₪", TWD: "NT$", VND: "₫"}
	const wholeCurrencies = ["JPY", "KRW", "VND", "CLP", "ISK"]
	const after = ["de", "fr", "es", "it", "pl", "ru", "sv", "nb", "da", "fi", "cs", "sk", "hu", "ro", "bg", "uk", "el", "vi"]
	const units = {byte: "byte", kilobyte: "kB", megabyte: "MB", gigabyte: "GB", terabyte: "TB", percent: "%", second: "sec", minute: "min", hour: "hr", day: "days", kilometer: "km", meter: "m", mile: "mi", kilogram: "kg", pound: "lb", celsius: "°C", fahrenheit: "°F", "kilometer-per-hour": "km/h", "mile-per-hour": "mph"}

	class NumberFormat {
		#o
		#format
		constructor(locales, options) {
			const o = object(options)
			const r = {locale: pick(locales), numberingSystem: "latn", style: choice(o, "style", ["decimal", "percent", "currency", "unit"], "decimal")}
			if (o.currency !== undefined) {
				if (!/^[a-z]{3}$/i.test(o.currency)) throw new RangeError("Invalid currency code")
				if (r.style === "currency") r.currency = String(o.currency).toUpperCase()
			}
			if (r.style === "currency" && !r.currency) throw new TypeError("Currency code is required with currency style")
			if (r.style === "currency") r.currencyDisplay = choice(o, "currencyDisplay", ["code", "symbol", "narrowSymbol", "name"], "symbol")
			if (r.style === "unit") {
				if (o.unit === undefined) throw new TypeError("Unit is required with unit style")
				r.unit = String(o.unit)
				r.unitDisplay = choice(o, "unitDisplay", ["short", "narrow", "long"], "short")
			}
			r.notation = choice(o, "notation", ["standard", "compact", "scientific", "engineering"], "standard")
			r.minimumIntegerDigits = digits(o, "minimumIntegerDigits", 1, 21) ?? 1
			const minS = digits(o, "minimumSignificantDigits", 1, 21), maxS = digits(o, "maximumSignificantDigits", 1, 21)
			if (minS !== undefined || maxS !== undefined) {
				r.minimumSignificantDigits = minS ?? 1
				r.maximumSignificantDigits = maxS ?? 21
				if (r.minimumSignificantDigits > r.maximumSignificantDigits) throw new RangeError("maximumSignificantDigits is out of range")
			} else {
				const money = r.style === "currency" ? wholeCurrencies.includes(r.currency) ? 0 : 2 : undefined
				let min = digits(o, "minimumFractionDigits", 0, 100), max = digits(o, "maximumFractionDigits", 0, 100)
				const usual = money ?? (r.style === "percent" ? 0 : 3)
				if (min !== undefined && max !== undefined && min > max) throw new RangeError("maximumFractionDigits is out of range")
				r.compactDefault = r.notation === "compact" && min === undefined && max === undefined
				min ??= Math.min(money ?? 0, max ?? Infinity)
				r.minimumFractionDigits = min
				r.maximumFractionDigits = max ?? Math.max(usual, min)
			}
			r.useGrouping = o.useGrouping === undefined || Boolean(o.useGrouping) && o.useGrouping !== "false"
			r.signDisplay = choice(o, "signDisplay", ["auto", "always", "never", "exceptZero", "negative"], "auto")
			this.#o = r
		}
		// The digits of a finite value, and the letter of a compact one.
		#digits(x) {
			const o = this.#o
			let s = typeof x === "bigint" ? String(x < 0n ? -x : x) : plain(x)
			if (o.style === "percent") {
				const [i, f = ""] = s.split(".")
				s = (i + (f + "00").slice(0, 2)).replace(/^0+(?=\d)/, "") + (f.length > 2 ? "." + f.slice(2) : "")
			}
			let letter = ""
			if (o.notation === "compact") {
				const whole = round(s, 0).length
				let k = Math.min(Math.floor((s.split(".")[0].length - 1) / 3), 4)
				const shift = (s, k) => {
					const [i, f = ""] = s.split(".")
					const d = "0".repeat(Math.max(0, 3 * k + 1 - i.length)) + i
					return d.slice(0, d.length - 3 * k) + (k ? "." + d.slice(d.length - 3 * k) + f : f ? "." + f : "")
				}
				let t = shift(s, k)
				const cut = t => o.compactDefault ? round(t, t.split(".")[0].length > 1 ? 0 : significant(t, 2)) : t
				if (whole > 3 && k < 4 && cut(t).split(".")[0].length > 3) t = shift(s, ++k)
				s = cut(t), letter = ["", "K", "M", "B", "T"][k]
			}
			if (o.maximumSignificantDigits !== undefined) {
				s = trim(round(s, significant(s, o.maximumSignificantDigits)), 0)
				const have = s.replace(".", "").replace(/^0+/, "").length || 1
				if (have < o.minimumSignificantDigits) s = trim(s, (s.split(".")[1]?.length ?? 0) + o.minimumSignificantDigits - have)
			} else if (!o.compactDefault) {
				s = trim(round(s, o.maximumFractionDigits), o.minimumFractionDigits)
			} else s = trim(s, 0)
			const [i, f] = s.split(".")
			return [i.padStart(o.minimumIntegerDigits, "0"), f, letter]
		}
		formatToParts(x) {
			const o = this.#o
			if (typeof x !== "bigint") x = Number(x)
			const s = signs(o.locale), out = []
			const push = (type, value) => value !== "" && out.push({type, value})
			const nan = Number.isNaN(x), finite = typeof x === "bigint" || Number.isFinite(x)
			let negative = x < 0 || Object.is(x, -0)
			const [i, f, letter] = finite ? this.#digits(x) : ["", undefined, ""]
			const zero = finite && /^0*$/.test(i + (f ?? ""))
			if (zero && o.signDisplay !== "auto" && o.signDisplay !== "always") negative = false
			const sign = o.signDisplay === "never" || nan ? "" : negative ? "minusSign" :
				o.signDisplay === "always" || o.signDisplay === "exceptZero" && !zero ? "plusSign" : ""
			const lang = language(o.locale)
			let symbol = "", behind = false
			if (o.style === "currency") {
				symbol = o.currencyDisplay === "code" || o.currencyDisplay === "name" ? o.currency : currencies[o.currency] ?? o.currency
				behind = after.includes(lang)
			}
			if (sign) push(sign, sign === "minusSign" ? s.minus : "+")
			if (symbol && !behind) {
				push("currency", symbol)
				if (/\p{L}$/u.test(symbol)) push("literal", "\u00a0")
			}
			if (nan) push("nan", "NaN")
			else if (!finite) push("infinity", "∞")
			else {
				const groups = []
				let rest = i
				if (o.useGrouping && s.group && rest.length >= s.minimum) {
					groups.unshift(rest.slice(-s.size))
					for (rest = rest.slice(0, -s.size); rest.length > s.above; rest = rest.slice(0, -s.above)) groups.unshift(rest.slice(-s.above))
				}
				if (rest) groups.unshift(rest)
				groups.forEach((g, k) => (k && push("group", s.group), push("integer", localDigits(g, s.zero))))
				if (f !== undefined) push("decimal", s.decimal), push("fraction", localDigits(f, s.zero))
				push("compact", letter)
			}
			if (o.style === "percent") {
				if (after.includes(lang)) push("literal", "\u00a0")
				push("percentSign", "%")
			}
			if (symbol && behind) push("literal", "\u00a0"), push("currency", symbol)
			if (o.style === "unit") {
				const unit = units[o.unit] ?? o.unit
				if (!["%", "°C", "°F"].includes(unit)) push("literal", " ")
				push("unit", o.unitDisplay === "long" ? o.unit + (x === 1 ? "" : "s") : unit)
			}
			return out
		}
		get format() { return this.#format ??= x => this.formatToParts(x).map(p => p.value).join("") }
		resolvedOptions() {
			const r = assign({}, this.#o)
			delete r.compactDefault
			return r
		}
	}

	const categories = ["zero", "one", "two", "few", "many", "other"]
	class PluralRules {
		#o
		#number
		constructor(locales, options) {
			const o = object(options)
			this.#o = {locale: pick(locales), type: choice(o, "type", ["cardinal", "ordinal"], "cardinal")}
			this.#number = new NumberFormat("en", {useGrouping: false, minimumIntegerDigits: o.minimumIntegerDigits,
				minimumFractionDigits: o.minimumFractionDigits, maximumFractionDigits: o.maximumFractionDigits,
				minimumSignificantDigits: o.minimumSignificantDigits, maximumSignificantDigits: o.maximumSignificantDigits})
		}
		select(x) {
			x = Number(x)
			if (!Number.isFinite(x)) return "other"
			return n.intlPlural(this.#o.locale, this.#o.type, this.#number.format(Math.abs(x)))
		}
		selectRange(a, b) { return this.select(b) }
		resolvedOptions() {
			const seen = new Set([0, 1, 2, 3, 4, 5, 6, 8, 11, 21, 100, 1000000, 1.5].map(x => this.select(x)))
			const {locale, type} = this.#o
			const r = this.#number.resolvedOptions()
			return {locale, type, minimumIntegerDigits: r.minimumIntegerDigits, minimumFractionDigits: r.minimumFractionDigits,
				maximumFractionDigits: r.maximumFractionDigits, pluralCategories: categories.filter(c => seen.has(c))}
		}
	}

	class Collator {
		#o
		#compare
		constructor(locales, options) {
			const o = object(options)
			let locale = pick(locales)
			const numeric = choice(o, "numeric", [true, false], /-kn(-true)?(-|$)/.test(locale))
			this.#o = {locale, usage: choice(o, "usage", ["sort", "search"], "sort"),
				sensitivity: choice(o, "sensitivity", ["base", "accent", "case", "variant"], "variant"),
				ignorePunctuation: Boolean(o.ignorePunctuation), collation: "default", numeric, caseFirst: "false"}
		}
		get compare() {
			const {locale, sensitivity, numeric} = this.#o
			return this.#compare ??= (a, b) => (a = `${a}`, b = `${b}`, a === b ? 0 : Number(n.intlCompare(locale, sensitivity, String(numeric), a, b)))
		}
		resolvedOptions() { return assign({}, this.#o) }
	}

	const names = s => s.split(" ")
	const words = {
		en: {months: names("January February March April May June July August September October November December"),
			days: names("Sunday Monday Tuesday Wednesday Thursday Friday Saturday"), and: "and", or: "or", at: " at "},
		de: {months: names("Januar Februar März April Mai Juni Juli August September Oktober November Dezember"),
			short: names("Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez."),
			days: names("Sonntag Montag Dienstag Mittwoch Donnerstag Freitag Samstag"), shortDays: names("So. Mo. Di. Mi. Do. Fr. Sa."), and: "und", or: "oder", at: " um "},
		fr: {months: names("janvier février mars avril mai juin juillet août septembre octobre novembre décembre"),
			short: names("janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc."),
			days: names("dimanche lundi mardi mercredi jeudi vendredi samedi"), shortDays: names("dim. lun. mar. mer. jeu. ven. sam."), and: "et", or: "ou", at: " à "},
		es: {months: names("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"),
			short: names("ene feb mar abr may jun jul ago sept oct nov dic"),
			days: names("domingo lunes martes miércoles jueves viernes sábado"), shortDays: names("dom lun mar mié jue vie sáb"), and: "y", or: "o", at: ", "},
	}
	const worded = l => Object.hasOwn(words, language(l))
	const isoDates = ["en-CA", "sv", "sv-SE", "lt", "lt-LT"]

	let localZone
	const offsetOfZone = (zone, t) => {
		const r = n.intlZone(zone, String(t))
		if (r === "") return undefined
		const k = r.indexOf(" ")
		return [Number(r.slice(0, k)), r.slice(k + 1)]
	}
	const gmt = m => m === 0 ? "GMT" : "GMT" + (m < 0 ? "-" : "+") + Math.floor(Math.abs(m) / 60) + (m % 60 ? ":" + String(Math.abs(m % 60)).padStart(2, "0") : "")
	// ownZone is the name of the zone that Date uses.
	const ownZone = () => {
		if (localZone !== undefined) return localZone
		const now = Date.now(), offset = -new Date(now).getTimezoneOffset()
		const name = n.intlLocalZone()
		if (name && offsetOfZone(name, now)?.[0] === offset) return localZone = name
		return localZone = offset === 0 ? "UTC" : (offset < 0 ? "-" : "+") + String(Math.floor(Math.abs(offset) / 60)).padStart(2, "0") + ":" + String(Math.abs(offset % 60)).padStart(2, "0")
	}

	const dateFields = ["weekday", "year", "month", "day"], timeFields = ["hour", "minute", "second"]
	const widths = ["2-digit", "numeric"], texts = ["narrow", "short", "long"]
	const styles = ["full", "long", "medium", "short"]
	// resolve reads the options of a format of dates. required and defaults are
	// "date", "time" or "any" and "all", as the methods of Date need them.
	const resolve = (locales, options, required, defaults) => {
		const o = object(options)
		const locale = pick(locales, l => worded(l) || isoDates.includes(l))
		const r = {locale, calendar: "gregory", numberingSystem: "latn"}
		let zone = o.timeZone === undefined ? undefined : String(o.timeZone)
		let fixed
		if (zone !== undefined) {
			const m = /^([+-])(\d\d):?(\d\d)?$/.exec(zone)
			if (m) fixed = (m[1] === "-" ? -1 : 1) * (Number(m[2]) * 60 + Number(m[3] ?? 0))
			else if (/^(utc|gmt|etc\/utc|etc\/gmt)$/i.test(zone)) zone = "UTC", fixed = 0
			else if (offsetOfZone(zone, 0) === undefined) throw new RangeError("Invalid time zone specified: " + zone)
		}
		r.timeZone = zone ?? ownZone()
		const want = {
			weekday: choice(o, "weekday", texts), era: choice(o, "era", texts), year: choice(o, "year", widths),
			month: choice(o, "month", [...widths, ...texts]), day: choice(o, "day", widths),
			hour: choice(o, "hour", widths), minute: choice(o, "minute", widths), second: choice(o, "second", widths),
			timeZoneName: choice(o, "timeZoneName", ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"]),
		}
		const dateStyle = choice(o, "dateStyle", styles), timeStyle = choice(o, "timeStyle", styles)
		if (dateStyle || timeStyle) {
			if (Object.values(want).some(v => v !== undefined)) throw new TypeError("Can't set options when dateStyle or timeStyle is used")
			if (required === "date" && !dateStyle || required === "time" && !timeStyle) throw new TypeError("Invalid style for this method")
			r.dateStyle = dateStyle, r.timeStyle = timeStyle
		}
		const lang = language(locale)
		const hour12 = choice(o, "hour12", [true, false])
		const cycle = choice(o, "hourCycle", ["h11", "h12", "h23", "h24"])
		const half = hour12 ?? (cycle !== undefined ? cycle === "h11" || cycle === "h12" : lang === "en" && locale !== "en-GB" && !isoDates.includes(locale))
		const f = assign({}, want)
		if (dateStyle) assign(f, {weekday: dateStyle === "full" ? "long" : undefined, year: dateStyle === "short" ? "2-digit" : "numeric",
			month: {full: "long", long: "long", medium: "short", short: "numeric"}[dateStyle], day: "numeric"})
		if (timeStyle) assign(f, {hour: "numeric", minute: "2-digit", second: timeStyle === "short" ? undefined : "2-digit",
			timeZoneName: timeStyle === "full" || timeStyle === "long" ? "short" : undefined})
		if (!dateStyle && !timeStyle) {
			const need = (required === "date" ? dateFields : required === "time" ? timeFields : [...dateFields, ...timeFields]).every(k => f[k] === undefined)
			if (need && defaults !== "time") f.year = f.month = f.day = "numeric"
			if (need && (defaults === "time" || defaults === "all")) f.hour = f.minute = f.second = "numeric"
		}
		if (f.hour !== undefined) r.hour12 = half, r.hourCycle = half ? "h12" : "h23"
		return {r, f, fixed, half}
	}

	class DateTimeFormat {
		#o
		#format
		constructor(locales, options, required = "any", defaults = "date") {
			this.#o = resolve(locales, options, required, defaults)
		}
		formatToParts(date) {
			const t = date === undefined ? Date.now() : Number(date)
			const at = new Date(t)
			if (Number.isNaN(at.getTime())) throw new RangeError("Invalid time value")
			const {r, f, fixed, half} = this.#o
			let offset = fixed, abbreviation = ""
			if (offset === undefined) {
				const z = offsetOfZone(r.timeZone, at.getTime())
				if (z) [offset, abbreviation] = z
				else offset = -at.getTimezoneOffset()
			}
			const d = new Date(at.getTime() + offset * 60000)
			const lang = worded(r.locale) ? language(r.locale) : "en", w = words[lang]
			const us = lang === "en" && r.locale !== "en-GB"
			const out = []
			const push = (type, value) => out.push({type, value: String(value)})
			const lit = value => push("literal", value)
			const two = v => String(v).padStart(2, "0")
			const year = d.getUTCFullYear(), month = d.getUTCMonth(), day = d.getUTCDate()
			const y = () => push("year", f.year === "2-digit" ? two(Math.abs(year) % 100) : year > 0 ? year : 1 - year)
			const name = (all, short, style, i) => style === "long" ? all[i] : style === "narrow" ? all[i][0].toUpperCase() : short?.[i] ?? all[i].slice(0, 3)
			const weekday = () => push("weekday", name(w.days, w.shortDays, f.weekday, d.getUTCDay()))
			const iso = isoDates.includes(r.locale)
			const textual = texts.includes(f.month)
			if (textual) {
				const m = () => push("month", name(w.months, w.short, f.month, month))
				if (f.weekday) weekday(), (f.year || f.month || f.day) && lit(lang === "fr" ? " " : ", ")
				if (us) {
					m()
					if (f.day) lit(" "), push("day", f.day === "2-digit" ? two(day) : day)
					if (f.year) lit(f.day ? ", " : " "), y()
				} else {
					if (f.day) push("day", f.day === "2-digit" ? two(day) : day), lit(lang === "de" ? ". " : lang === "es" ? " de " : " ")
					m()
					if (f.year) lit(lang === "es" ? " de " : " "), y()
				}
			} else if (f.year || f.month || f.day) {
				if (f.weekday) weekday(), lit(", ")
				const padded = iso || r.locale === "en-GB" || lang === "fr"
				const parts = []
				if (f.month) parts.push(["month", f.month === "2-digit" || padded && f.day ? two(month + 1) : month + 1])
				if (f.day) parts.push(["day", f.day === "2-digit" || padded && f.month ? two(day) : day])
				if (!us && !iso) parts.reverse()
				if (f.year) {
					const v = ["year", f.year === "2-digit" ? two(Math.abs(year) % 100) : year > 0 ? year : 1 - year]
					if (iso) parts.unshift(v)
					else parts.push(v)
				}
				parts.forEach(([type, v], i) => (i && lit(iso ? "-" : lang === "de" ? "." : "/"), push(type, v)))
			} else if (f.weekday) weekday()
			if (f.era) lit(" "), push("era", year > 0 ? "AD" : "BC")
			if (f.hour || f.minute || f.second) {
				if (out.length) lit(textual && f.month === "long" ? w.at : ", ")
				const h = d.getUTCHours(), m = d.getUTCMinutes(), s = d.getUTCSeconds()
				if (f.hour) {
					const v = half ? h % 12 || (r.hourCycle === "h11" ? 0 : 12) : h
					push("hour", f.hour === "2-digit" || !half && (f.minute || lang === "de") ? two(v) : v)
				}
				if (f.minute) f.hour && lit(":"), push("minute", f.hour || f.second ? two(m) : m)
				if (f.second) (f.hour || f.minute) && lit(":"), push("second", f.hour || f.minute ? two(s) : s)
				if (f.hour && half) lit(" "), push("dayPeriod", h < 12 ? "AM" : "PM")
				else if (f.hour && !f.minute && lang === "de") lit(" Uhr")
			}
			if (f.timeZoneName) {
				if (out.length) lit(" ")
				const named = f.timeZoneName.startsWith("short") && f.timeZoneName !== "shortOffset" && /^[A-Z]+$/.test(abbreviation)
				push("timeZoneName", r.timeZone === "UTC" ? "UTC" : named && (us || abbreviation === "UTC") ? abbreviation : gmt(offset))
			}
			return out
		}
		get format() { return this.#format ??= date => this.formatToParts(date).map(p => p.value).join("") }
		formatRange(a, b) {
			const x = this.format(a), y = this.format(b)
			return x === y ? x : x + " – " + y
		}
		resolvedOptions() {
			const {r, f} = this.#o
			const out = assign({}, r)
			if (!r.dateStyle && !r.timeStyle) for (const [k, v] of entries(f)) if (v !== undefined) out[k] = v
			for (const k of Object.keys(out)) if (out[k] === undefined) delete out[k]
			return out
		}
	}

	const relative = {
		en: {past: "{} ago", future: "in {}", year: ["year", "years"], quarter: ["quarter", "quarters"], month: ["month", "months"], week: ["week", "weeks"], day: ["day", "days"], hour: ["hour", "hours"], minute: ["minute", "minutes"], second: ["second", "seconds"]},
		de: {past: "vor {}", future: "in {}", year: ["Jahr", "Jahren"], quarter: ["Quartal", "Quartalen"], month: ["Monat", "Monaten"], week: ["Woche", "Wochen"], day: ["Tag", "Tagen"], hour: ["Stunde", "Stunden"], minute: ["Minute", "Minuten"], second: ["Sekunde", "Sekunden"]},
		fr: {past: "il y a {}", future: "dans {}", year: ["an", "ans"], quarter: ["trimestre", "trimestres"], month: ["mois", "mois"], week: ["semaine", "semaines"], day: ["jour", "jours"], hour: ["heure", "heures"], minute: ["minute", "minutes"], second: ["seconde", "secondes"]},
		es: {past: "hace {}", future: "dentro de {}", year: ["año", "años"], quarter: ["trimestre", "trimestres"], month: ["mes", "meses"], week: ["semana", "semanas"], day: ["día", "días"], hour: ["hora", "horas"], minute: ["minuto", "minutos"], second: ["segundo", "segundos"]},
	}
	const abbreviated = {year: "yr.", quarter: "qtr.", month: "mo.", week: "wk.", day: "day", hour: "hr.", minute: "min.", second: "sec."}
	class RelativeTimeFormat {
		#o
		#number
		#plural
		constructor(locales, options) {
			const o = object(options)
			const locale = pick(locales, worded)
			this.#o = {locale, style: choice(o, "style", ["long", "short", "narrow"], "long"), numeric: choice(o, "numeric", ["always", "auto"], "always"), numberingSystem: "latn"}
			this.#number = new NumberFormat(locale)
			this.#plural = new PluralRules(locale)
		}
		formatToParts(value, unit) {
			const x = Number(value)
			const u = String(unit).replace(/s$/, "")
			if (!Number.isFinite(x) || !Object.hasOwn(abbreviated, u)) throw new RangeError("Invalid value or unit")
			const {locale, style, numeric} = this.#o
			const lang = language(locale)
			if (numeric === "auto" && lang === "en" && (x === 0 || x === 1 || x === -1)) {
				const special = u === "day" ? ["yesterday", "today", "tomorrow"] :
					u === "second" ? [, "now"] : u === "hour" || u === "minute" ? [, "this " + u] : ["last " + u, "this " + u, "next " + u]
				if (special[x + 1]) return [{type: "literal", value: special[x + 1]}]
			}
			const t = relative[lang], size = Math.abs(x)
			const many = this.#plural.select(size) !== "one"
			let word = t[u][many ? 1 : 0]
			if (style !== "long" && lang === "en") word = u === "day" ? word : abbreviated[u]
			const [before, behind] = (x < 0 || Object.is(x, -0) ? t.past : t.future).split("{}")
			return [...before ? [{type: "literal", value: before}] : [],
				...this.#number.formatToParts(size).map(p => ({...p, unit: u})),
				{type: "literal", value: " " + word + behind}]
		}
		format(value, unit) { return this.formatToParts(value, unit).map(p => p.value).join("") }
		resolvedOptions() { return assign({}, this.#o) }
	}

	class ListFormat {
		#o
		constructor(locales, options) {
			const o = object(options)
			this.#o = {locale: pick(locales, worded), type: choice(o, "type", ["conjunction", "disjunction", "unit"], "conjunction"),
				style: choice(o, "style", ["long", "short", "narrow"], "long")}
		}
		formatToParts(list) {
			const all = list === undefined ? [] : Array.from(list, v => {
				if (typeof v !== "string") throw new TypeError("Iterable yielded a value that is not a string")
				return v
			})
			const {locale, type, style} = this.#o
			const lang = language(locale), w = words[lang]
			const word = type === "disjunction" ? w.or : type === "conjunction" ? style === "long" || lang !== "en" ? w.and : "&" : ""
			const out = []
			all.forEach((value, i) => {
				if (i) {
					const last = i === all.length - 1
					let sep = ", "
					if (last && word) sep = (lang === "en" && all.length > 2 ? ", " : " ") + word + " "
					else if (type === "unit" && style === "narrow") sep = " "
					out.push({type: "literal", value: sep})
				}
				out.push({type: "element", value})
			})
			return out
		}
		format(list) { return this.formatToParts(list).map(p => p.value).join("") }
		resolvedOptions() { return assign({}, this.#o) }
	}

	const Intl = {}
	for (const C of [Collator, DateTimeFormat, NumberFormat, PluralRules, RelativeTimeFormat, ListFormat]) {
		const known = C === DateTimeFormat || C === RelativeTimeFormat || C === ListFormat ? l => worded(l) : null
		// These three of them may be called without new.
		const value = C === Collator || C === DateTimeFormat || C === NumberFormat ?
			new Proxy(C, {apply: (target, _, args) => new target(...args)}) : C
		defineProperty(C, "supportedLocalesOf", {value: {supportedLocalesOf: locales => canonical(locales).filter(l => !known || known(l))}.supportedLocalesOf, writable: true, configurable: true})
		defineProperty(C.prototype, Symbol.toStringTag, {value: "Intl." + C.name, configurable: true})
		defineProperty(C.prototype, "constructor", {value, writable: true, configurable: true})
		defineProperty(Intl, C.name, {value, writable: true, configurable: true})
	}
	defineProperty(Intl, "getCanonicalLocales", {value: {getCanonicalLocales: locales => [...new Set(canonical(locales))]}.getCanonicalLocales, writable: true, configurable: true})
	defineProperty(Intl, Symbol.toStringTag, {value: "Intl", configurable: true})

	// The toLocale methods of the language. Formats without arguments are kept.
	const kept = {}
	const number = (x, locales, options) => (locales === undefined && options === undefined ?
		kept.number ??= new NumberFormat() : new NumberFormat(locales, options)).format(x)
	const date = (required, defaults) => (t, locales, options) => {
		if (Number.isNaN(t)) return "Invalid Date"
		const key = required + defaults
		return (locales === undefined && options === undefined ? kept[key] ??= new DateTimeFormat(undefined, undefined, required, defaults) :
			new DateTimeFormat(locales, options, required, defaults)).format(t)
	}
	const getTime = Date.prototype.getTime, numberOf = Number.prototype.valueOf, bigintOf = BigInt.prototype.valueOf
	const locale = {
		Number: (x, l, o) => number(numberOf.call(x), l, o),
		BigInt: (x, l, o) => number(bigintOf.call(x), l, o),
		String: (x, l, o) => date("any", "all")(getTime.call(x), l, o),
		Date: (x, l, o) => date("date", "date")(getTime.call(x), l, o),
		Time: (x, l, o) => date("time", "time")(getTime.call(x), l, o),
		Compare: (x, that, l, o) => {
			if (x === null || x === undefined) throw new TypeError("String.prototype.localeCompare called on " + x)
			return (l === undefined && o === undefined ? kept.collator ??= new Collator() : new Collator(l, o)).compare(x, that)
		},
	}
	return {globals: {Intl}, locale}
})
