// getRandomValues, randomUUID and SubtleCrypto from the Web Cryptography API,
// with the algorithms of the Go standard library.
//
// The bytes of a key are never given to code that a page can replace: such as
// the methods and getters of typed arrays and strings, or array iterators.
((n, load, P) => {
	"use strict"
	const {Promise, TypeError, DOMException, Uint8Array, ArrayBuffer, WeakMap, JSON, of} = P
	const keys = new WeakMap, cryptos = new WeakMap, subtles = new WeakMap
	const blob = load("blob")

	const fail = (name, message) => { throw new DOMException(message, name) }
	const unsupported = what => fail("NotSupportedError", `${what} is not supported`)
	const has = (list, x) => {
		for (let i = 0; i < list.length; i++) if (list[i] === x) return true
		return false
	}
	const copy = list => {
		const out = []
		for (let i = 0; i < list.length; i++) P.put(out, i, list[i])
		return out
	}
	const source = v => {
		let b
		try { b = blob.copy(v) } catch {}
		if (b) return b
		if (ArrayBuffer.isView(v) && v.buffer.detached || v instanceof ArrayBuffer && v.detached) return new Uint8Array
		throw new TypeError("not a BufferSource")
	}
	const hashes = {"sha-1": "SHA-1", "sha-256": "SHA-256", "sha-384": "SHA-384", "sha-512": "SHA-512"}
	const names = {hmac: "HMAC", "aes-gcm": "AES-GCM", "aes-cbc": "AES-CBC", "aes-ctr": "AES-CTR", "aes-kw": "AES-KW", pbkdf2: "PBKDF2", hkdf: "HKDF", ecdsa: "ECDSA",
		ecdh: "ECDH", "rsassa-pkcs1-v1_5": "RSASSA-PKCS1-v1_5", "rsa-pss": "RSA-PSS", "rsa-oaep": "RSA-OAEP", ...hashes}
	const algorithm = a => {
		if (typeof a === "string") a = {name: a}
		if (typeof a !== "object" || a === null || a.name === undefined) throw new TypeError("an algorithm needs a name")
		const name = names[`${a.name}`.toLowerCase()] ?? unsupported(a.name)
		const out = {__proto__: null}
		for (const k in a) out[k] = a[k]
		out.name = name
		return out
	}
	const hashOf = h => {
		if (h === undefined) throw new TypeError("the algorithm needs a hash")
		const {name} = algorithm(h)
		return hashes[name.toLowerCase()] ?? unsupported(name)
	}
	const blockBits = hash => hash === "SHA-1" || hash === "SHA-256" ? 512 : 1024

	const isRSA = name => name.startsWith("RSA")
	const isEC = name => name === "ECDSA" || name === "ECDH"
	const usagesOf = {HMAC: "sign verify", "AES-GCM": "encrypt decrypt wrapKey unwrapKey", "AES-CBC": "encrypt decrypt wrapKey unwrapKey", "AES-KW": "wrapKey unwrapKey",
		"AES-CTR": "encrypt decrypt wrapKey unwrapKey", PBKDF2: "deriveKey deriveBits", HKDF: "deriveKey deriveBits", ECDSA: "sign verify",
		ECDH: "deriveKey deriveBits", "RSASSA-PKCS1-v1_5": "sign verify", "RSA-PSS": "sign verify", "RSA-OAEP": "encrypt decrypt wrapKey unwrapKey"}
	const publicUsages = new Set(["verify", "encrypt", "wrapKey"])
	const checkUsages = (name, usages, type) => {
		const list = [...new Set([...usages].map(String))]
		for (const u of list) {
			if (!usagesOf[name].split(" ").includes(u)) fail("SyntaxError", `${name} has no usage ${u}`)
			if (type === "public" && !publicUsages.has(u) || type === "private" && publicUsages.has(u)) fail("SyntaxError", `a ${type} key cannot ${u}`)
		}
		if (type !== "public" && !list.length) fail("SyntaxError", "the key has no usage")
		return list
	}

	class CryptoKey {
		constructor() { throw new TypeError("Illegal constructor") }
		get type() { return of(keys, this).type }
		get extractable() { return of(keys, this).extractable }
		get algorithm() { const s = of(keys, this); return s.public ??= structuredClone(s.algorithm) }
		get usages() { return copy(of(keys, this).usages) }
	}
	const newKey = (type, algorithm, extractable, usages, data) => {
		const k = Object.create(CryptoKey.prototype)
		keys.set(k, {__proto__: null, type, algorithm, extractable: !!extractable, usages, data, public: undefined})
		return k
	}
	const keyFor = (key, name, usage) => {
		const s = keys.get(key)
		if (!s) throw new TypeError("not a CryptoKey")
		if (s.algorithm.name !== name) fail("InvalidAccessError", "the key is for another algorithm")
		if (usage && !has(s.usages, usage)) fail("InvalidAccessError", `the key cannot ${usage}`)
		return s
	}

	const aesLength = l => (l === 128 || l === 192 || l === 256) ? l : fail("OperationError", "a bad key length")
	const b64url = bytes => {
		let s = ""
		for (let i = 0; i < bytes.length; i += 32768) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 32768))
		return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")
	}
	const unb64url = s => {
		if (typeof s !== "string") fail("DataError", "bad base64url")
		return n.unb64url(s)
	}
	const jwkAlg = a => {
		const bits = a.hash?.name.slice(4)
		switch (a.name) {
		case "HMAC": return a.hash.name === "SHA-1" ? "HS1" : "HS" + bits
		case "AES-GCM": return `A${a.length}GCM`
		case "AES-CBC": return `A${a.length}CBC`
		case "AES-CTR": return `A${a.length}CTR`
		case "AES-KW": return `A${a.length}KW`
		case "RSASSA-PKCS1-v1_5": return a.hash.name === "SHA-1" ? "RS1" : "RS" + bits
		case "RSA-PSS": return a.hash.name === "SHA-1" ? "PS1" : "PS" + bits
		case "RSA-OAEP": return a.hash.name === "SHA-1" ? "RSA-OAEP" : "RSA-OAEP-" + bits
		}
		return undefined
	}

	// importKey takes bytes that are already ours with own.
	const importKey = (format, data, alg, extractable, usages, own = false) => {
		const a = algorithm(alg), name = a.name
		format = `${format}`
		if (!["raw", "pkcs8", "spki", "jwk"].includes(format)) throw new TypeError("a bad format")
		let jwk = null
		if (format === "jwk") {
			if (typeof data !== "object" || data === null) throw new TypeError("not a JsonWebKey")
			jwk = data
			if (extractable && jwk.ext === false) fail("DataError", "the key cannot be extracted")
			if (jwk.key_ops !== undefined && [...usages].some(u => !jwk.key_ops.includes(u))) fail("DataError", "the key is not for this use")
		}
		if (isRSA(name) || isEC(name)) {
			const out = {name}
			if (isRSA(name)) out.hash = {name: hashOf(a.hash)}
			let imported
			if (jwk) {
				if (jwk.kty !== (isRSA(name) ? "RSA" : "EC")) fail("DataError", "a key of another type")
				const fields = {__proto__: null}
				for (const k of ["n", "e", "d", "p", "q", "x", "y"]) if (jwk[k] !== undefined) fields[k] = `${jwk[k]}`
				if (isEC(name)) {
					if (jwk.crv !== `${a.namedCurve}`) fail("DataError", "another curve")
					fields.crv = jwk.crv
				}
				imported = n.keyImport("jwk", P.pack(fields), name, `${a.namedCurve}`)
			} else imported = n.keyImport(format, own ? data : source(data), name, `${a.namedCurve}`)
			const type = imported[0], der = imported[1]
			const info = JSON.parse(n.keyInfo(type, der))
			if (isEC(name)) {
				if (info.namedCurve !== `${a.namedCurve}`) fail("DataError", "another curve")
				out.namedCurve = info.namedCurve
			} else out.modulusLength = info.modulusLength, out.publicExponent = unb64url(info.publicExponent)
			const list = name === "ECDH" && type === "public" ? (usages.length ? fail("SyntaxError", "a public ECDH key has no usage") : []) : checkUsages(name, usages, type)
			return newKey(type, out, extractable, list, der)
		}
		if (format !== "raw" && !jwk) unsupported(`the format ${format}`)
		let raw
		if (jwk) {
			if (jwk.kty !== "oct") fail("DataError", "not a secret key")
			raw = unb64url(jwk.k)
		} else raw = own ? data : source(data)
		const size = n.byteLength(raw)
		const out = {name}
		if (name === "HMAC") {
			out.hash = {name: hashOf(a.hash)}
			const bits = size * 8
			out.length = a.length === undefined ? bits : a.length >>> 0
			if (!bits || out.length > bits || out.length <= bits - 8) fail("DataError", "a bad key length")
		} else if (name.startsWith("AES-")) {
			if (size !== 16 && size !== 24 && size !== 32) fail("DataError", "a bad key length")
			out.length = size * 8
		} else if (name === "PBKDF2" || name === "HKDF") {
			if (extractable) fail("SyntaxError", "such a key cannot be extracted")
		} else unsupported(name)
		if (jwk?.alg !== undefined && jwk.alg !== jwkAlg(out)) fail("DataError", "a key for another algorithm")
		return newKey("secret", out, extractable, checkUsages(name, usages, "secret"), raw)
	}

	const exportKey = (format, key) => {
		const s = keys.get(key)
		if (!s) throw new TypeError("not a CryptoKey")
		format = `${format}`
		if (!s.extractable) fail("InvalidAccessError", "the key cannot be extracted")
		if (s.algorithm.name === "PBKDF2" || s.algorithm.name === "HKDF") unsupported("exporting this key")
		if (format === "jwk") {
			const jwk = s.type === "secret" ? {kty: "oct", k: b64url(s.data)} : JSON.parse(n.keyExport("jwk", s.type, s.data))
			const alg = isEC(s.algorithm.name) ? undefined : jwkAlg(s.algorithm)
			if (alg) jwk.alg = alg
			return {...jwk, key_ops: copy(s.usages), ext: true}
		}
		if (s.type === "secret") {
			if (format !== "raw") fail("InvalidAccessError", "a secret key has no such format")
			return n.take(s.data, n.byteLength(s.data)).buffer
		}
		return n.keyExport(format, s.type, s.data).buffer
	}

	const generateKey = (alg, extractable, usages) => {
		const a = algorithm(alg), name = a.name
		usages = [...new Set([...usages].map(String))]
		if (isRSA(name) || isEC(name)) {
			let out, pair
			if (isRSA(name)) {
				const hash = hashOf(a.hash), e = source(a.publicExponent)
				if (e.reduce((v, b) => v * 256 + b, 0) !== 65537) fail("OperationError", "only the exponent 65537")
				pair = n.keyGenerate("RSA", a.modulusLength >>> 0)
				out = {name, hash: {name: hash}, modulusLength: a.modulusLength >>> 0, publicExponent: e}
			} else {
				pair = n.keyGenerate(`${a.namedCurve}`, 0)
				out = {name, namedCurve: `${a.namedCurve}`}
			}
			for (const u of usages) if (!usagesOf[name].split(" ").includes(u)) fail("SyntaxError", `${name} has no usage ${u}`)
			const own = usages.filter(u => name === "ECDH" || !publicUsages.has(u))
			if (!own.length) fail("SyntaxError", "the private key has no usage")
			return {publicKey: newKey("public", out, true, name === "ECDH" ? [] : usages.filter(u => publicUsages.has(u)), pair[1]),
				privateKey: newKey("private", {...out}, extractable, own, pair[0])}
		}
		const out = {name}
		let size
		if (name === "HMAC") {
			out.hash = {name: hashOf(a.hash)}
			out.length = a.length === undefined ? blockBits(out.hash.name) : a.length >>> 0
			if (!out.length || out.length > 65536) fail("OperationError", "a bad key length")
			size = Math.ceil(out.length / 8)
		} else if (name.startsWith("AES-")) {
			out.length = aesLength(a.length)
			size = out.length / 8
		} else unsupported(`generating ${name} keys`)
		return newKey("secret", out, extractable, checkUsages(name, usages, "secret"), n.random(size))
	}

	const signing = (alg, key, usage, data, signature) => {
		const a = algorithm(alg), name = a.name
		const s = keyFor(key, name, usage)
		if (name === "HMAC") {
			const mac = n.hmac(s.algorithm.hash.name, s.data, source(data))
			if (signature === undefined) return mac.buffer
			return n.same(mac, source(signature))
		}
		if (!isRSA(name) && name !== "ECDSA") unsupported(`signing with ${name}`)
		if (s.type !== (signature === undefined ? "private" : "public")) fail("InvalidAccessError", "the wrong half of the key pair")
		const hash = name === "ECDSA" ? hashOf(a.hash) : s.algorithm.hash.name
		if (signature === undefined) return n.sign(name, hash, s.data, source(data), a.saltLength >>> 0).buffer
		return n.verify(name, hash, s.data, source(signature), source(data), a.saltLength >>> 0)
	}

	// cipher and deriveBits give bytes; only results for the page are unwrapped.
	const cipher = (alg, key, usage, data, encrypt) => {
		const a = algorithm(alg), name = a.name
		const s = keyFor(key, name, usage)
		data = source(data)
		switch (name) {
		case "AES-GCM": {
			const tag = a.tagLength === undefined ? 128 : a.tagLength >>> 0
			if (![32, 64, 96, 104, 112, 120, 128].includes(tag)) fail("OperationError", "a bad tag length")
			return n.aesgcm(encrypt, s.data, source(a.iv), data, a.additionalData === undefined ? null : source(a.additionalData), tag / 8)
		}
		case "AES-CBC": {
			const iv = source(a.iv)
			if (iv.length !== 16) fail("OperationError", "the IV has 16 bytes")
			return n.aescbc(encrypt, s.data, iv, data)
		}
		case "AES-CTR": {
			const counter = source(a.counter)
			if (counter.length !== 16 || !(a.length >= 1 && a.length <= 128)) fail("OperationError", "a bad counter")
			return n.aesctr(s.data, counter, a.length >>> 0, data)
		}
		case "RSA-OAEP":
			if (s.type !== (encrypt ? "public" : "private")) fail("InvalidAccessError", "the wrong half of the key pair")
			return n.oaep(encrypt, s.algorithm.hash.name, s.data, data, a.label === undefined ? null : source(a.label))
		case "AES-KW":
			return n.aeskw(encrypt, s.data, data)
		}
		unsupported(`encrypting with ${name}`)
	}

	const deriveBits = (alg, key, length, usage) => {
		const a = algorithm(alg), name = a.name
		const s = keyFor(key, name, usage)
		if (length !== null && length !== undefined) length = length >>> 0
		if (name === "ECDH") {
			const other = keys.get(a.public)
			if (!other) throw new TypeError("public is not a CryptoKey")
			if (other.type !== "public" || other.algorithm.name !== "ECDH" || other.algorithm.namedCurve !== s.algorithm.namedCurve || s.type !== "private")
				fail("InvalidAccessError", "the keys do not go together")
			const bits = n.ecdh(s.data, other.data)
			if (length === null || length === undefined) return bits
			if (length > n.byteLength(bits) * 8) fail("OperationError", "too many bits")
			const rest = length % 8, size = (length - rest) / 8 + (rest ? 1 : 0)
			const out = n.take(bits, size)
			if (rest) out[size - 1] &= 0xff << 8 - rest
			return out
		}
		if (name !== "PBKDF2" && name !== "HKDF") unsupported(`deriving with ${name}`)
		if (length === null || length === undefined || length % 8 || length > 1 << 20) fail("OperationError", "a bad length")
		const hash = hashOf(a.hash)
		if (name === "PBKDF2") {
			const iterations = a.iterations >>> 0
			if (!iterations) fail("OperationError", "no iterations")
			return n.pbkdf2(hash, s.data, source(a.salt), iterations, length / 8)
		}
		return n.hkdf(hash, s.data, source(a.salt), source(a.info), length / 8)
	}

	const deriveKey = (alg, key, to, extractable, usages) => {
		const t = algorithm(to)
		let bits
		if (t.name === "HMAC") bits = t.length ?? blockBits(hashOf(t.hash))
		else if (t.name.startsWith("AES-")) bits = aesLength(t.length)
		else if (t.name === "PBKDF2" || t.name === "HKDF") bits = null
		else unsupported(`deriving ${t.name} keys`)
		const raw = deriveBits(alg, key, bits, "deriveKey")
		return importKey("raw", raw, t, extractable, usages, true)
	}

	const wrapKey = (format, key, wrapper, alg) => {
		const a = algorithm(alg)
		keyFor(wrapper, a.name, "wrapKey")
		const out = exportKey(format, key)
		const bytes = `${format}` === "jwk" ? n.utf8(P.pack(out)) : new Uint8Array(out)
		return cipher(a, wrapper, "wrapKey", bytes, true)
	}
	const unwrapKey = (format, wrapped, wrapper, alg, keyAlg, extractable, usages) => {
		const bytes = cipher(alg, wrapper, "unwrapKey", wrapped, false)
		let data = bytes
		if (`${format}` === "jwk") {
			try { data = JSON.parse(n.string(bytes)) } catch {}
			if (typeof data !== "object" || data === null || data === bytes) fail("DataError", "not a JWK")
			P.bare(data)
		}
		return importKey(format, data, keyAlg, extractable, usages, true)
	}

	class SubtleCrypto {
		constructor() { throw new TypeError("Illegal constructor") }
	}
	const methods = {
		digest: [2, (alg, data) => {
			const {name} = algorithm(alg)
			if (!hashes[name.toLowerCase()]) unsupported(name)
			return n.digest(name, source(data)).buffer
		}],
		generateKey: [3, generateKey],
		importKey: [5, (f, d, a, e, u) => importKey(f, d, a, e, u)],
		exportKey: [2, exportKey],
		sign: [3, (a, k, d) => signing(a, k, "sign", d)],
		verify: [4, (a, k, s, d) => signing(a, k, "verify", d, s)],
		encrypt: [3, (a, k, d) => cipher(a, k, "encrypt", d, true).buffer],
		decrypt: [3, (a, k, d) => cipher(a, k, "decrypt", d, false).buffer],
		deriveBits: [2, (a, k, l) => deriveBits(a, k, l, "deriveBits").buffer],
		deriveKey: [5, deriveKey],
		wrapKey: [4, (f, k, w, a) => wrapKey(f, k, w, a).buffer],
		unwrapKey: [7, unwrapKey],
	}
	for (const [name, [count, f]] of Object.entries(methods)) {
		const method = {[name](...args) {
			return new Promise(resolve => {
				of(subtles, this)
				if (args.length < count) throw new TypeError(`${name} needs ${count} arguments`)
				resolve(f(...args))
			})
		}}[name]
		Object.defineProperty(SubtleCrypto.prototype, name, {value: method, writable: true, enumerable: true, configurable: true})
	}

	const subtle = Object.create(SubtleCrypto.prototype)
	subtles.set(subtle, true)
	const integers = ["Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "BigInt64Array", "BigUint64Array"]
	class Crypto {
		constructor() { throw new TypeError("Illegal constructor") }
		getRandomValues(array) {
			of(cryptos, this)
			if (!ArrayBuffer.isView(array) || !integers.includes(array[Symbol.toStringTag])) fail("TypeMismatchError", "not an array of integers")
			if (array.byteLength > 65536) fail("QuotaExceededError", "more than 65536 bytes")
			new Uint8Array(array.buffer, array.byteOffset, array.byteLength).set(n.random(array.byteLength))
			return array
		}
	}
	const crypto = Object.create(Crypto.prototype)
	cryptos.set(crypto, true)
	if (n.secure()) {
		const extra = {
			randomUUID() {
				of(cryptos, this)
				const b = n.random(16)
				b[6] = b[6] & 0x0f | 0x40, b[8] = b[8] & 0x3f | 0x80
				const h = Array.from(b, v => v.toString(16).padStart(2, "0")).join("")
				return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
			},
			get subtle() { of(cryptos, this); return subtle },
		}
		for (const name of ["randomUUID", "subtle"])
			Object.defineProperty(Crypto.prototype, name, {...Object.getOwnPropertyDescriptor(extra, name), enumerable: true, configurable: true})
	}

	P.finish(Crypto), P.finish(SubtleCrypto), P.finish(CryptoKey)
	const globals = {crypto, Crypto}
	if (n.secure()) globals.SubtleCrypto = SubtleCrypto, globals.CryptoKey = CryptoKey
	return {globals}
})
