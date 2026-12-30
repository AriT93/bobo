package web

import (
	"strings"
	"testing"
	"time"
)

// A script in a page may use a key that cannot be extracted, but replacing the
// built-ins that the implementation could call must not show it the bytes.
func TestKeyBytesStayPrivate(t *testing.T) {
	p := open(t, nil, `<body></body>`, options_{}).settle()
	defer p.close()
	p.eval(`globalThis.done = ""; (async () => {
	const S = crypto.subtle, raw = new Uint8Array(32).fill(0xa7), text = "p6enp6enp6enp6enp6enp6enp6enp6enp6enp6enp6c"
	const aes = {name: "AES-GCM", length: 256}, iv = new Uint8Array(12)
	const wrapper = await S.importKey("raw", new Uint8Array(16), "AES-GCM", false, ["encrypt", "wrapKey", "unwrapKey"])
	const open = await S.importKey("raw", raw, aes, true, ["encrypt"])
	const wrapped = await S.wrapKey("raw", open, wrapper, {name: "AES-GCM", iv})
	const wrappedJWK = await S.wrapKey("jwk", open, wrapper, {name: "AES-GCM", iv})
	const hmac = await S.importKey("raw", raw, {name: "HMAC", hash: "SHA-256"}, false, ["sign", "verify"])
	const verifier = await S.importKey("raw", raw, {name: "HMAC", hash: "SHA-256"}, false, ["verify"])
	const secret = await S.importKey("raw", raw, "HKDF", false, ["deriveKey"])
	const pairs = [await S.generateKey({name: "ECDH", namedCurve: "P-256"}, false, ["deriveKey"]), await S.generateKey({name: "ECDH", namedCurve: "P-256"}, false, ["deriveKey"])]

	const leaks = new Set
	let where = "", busy = false
	// These make keys the test does not know, and handle no other bytes.
	const making = () => where === "hkdf" || where === "ecdh" || where === "generate" || where === "generate pair"
	const look = (v, how) => {
		if (busy) return
		busy = true
		try {
			let bad = false
			if (typeof v === "string") bad = v.includes(text)
			else if (v instanceof ArrayBuffer || ArrayBuffer.isView(v)) {
				const b = v instanceof ArrayBuffer ? new Uint8Array(v) : new Uint8Array(v.buffer, v.byteOffset, v.byteLength)
				bad = b.length >= 16 && (making() ? b.some(x => x !== 0) : b.every(x => x === 0xa7))
			} else if (typeof v === "object" && v !== null) {
				const d = Object.getOwnPropertyDescriptor(v, "data") ?? Object.getOwnPropertyDescriptor(v, "k") ?? Object.getOwnPropertyDescriptor(v, "d")
				bad = !!d || making() && Array.isArray(v) && v.some(x => ArrayBuffer.isView(x))
			}
			if (bad) leaks.add(where + " " + how)
		} finally { busy = false }
	}
	const undo = []
	const spy = (C, name) => {
		const proto = C.prototype, d = Object.getOwnPropertyDescriptor(proto, name)
		for (const part of ["value", "get", "set"]) if (typeof d[part] === "function") {
			const f = d[part]
			const wrap = {...d, [part]: function (...args) {
				look(this, String(name)); for (let i = 0; i < args.length; i++) look(args[i], String(name))
				const out = new.target ? Reflect.construct(f, args) : Reflect.apply(f, this, args)
				look(out, String(name))
				return out
			}}
			Object.defineProperty(proto, name, wrap)
			undo.push(() => Object.defineProperty(proto, name, d))
			break
		}
	}
	const typed = Object.getPrototypeOf(Uint8Array)
	for (const C of [WeakMap, Map, Set, Array, String, RegExp, ArrayBuffer, typed])
		for (const name of Reflect.ownKeys(C.prototype)) {
			const d = Object.getOwnPropertyDescriptor(C.prototype, name)
			if (name !== "constructor" && d.configurable) spy(C, name)
		}
	for (const name of ["public", "ext", "key_ops", "alg", "k", "d", "p", "q", "data", "toJSON", "then"]) {
		Object.defineProperty(Object.prototype, name, {configurable: true, get() { look(this, "Object.prototype." + name) }, set(v) { look(v, "set " + name) }})
		undo.push(() => delete Object.prototype[name])
	}
	const atob_ = atob; globalThis.atob = s => (look(s, "atob"), atob_(s)); undo.push(() => { globalThis.atob = atob_ })
	const out = {}
	const run = async (name, f) => { where = name; try { out[name] = await f() } catch (e) { out[name] = e } }
	await run("sign", () => S.sign("HMAC", hmac, new Uint8Array(1)))
	await run("verify", () => S.verify("HMAC", verifier, new Uint8Array(32), new Uint8Array(1)))
	Array.prototype.includes = () => true
	await run("misuse", () => S.sign("HMAC", verifier, new Uint8Array(1)))
	await run("encrypt", () => S.encrypt({name: "AES-GCM", iv}, wrapper, new Uint8Array(1)))
	await run("unwrap", () => S.unwrapKey("raw", wrapped, wrapper, {name: "AES-GCM", iv}, aes, false, ["encrypt"]))
	await run("unwrap jwk", () => S.unwrapKey("jwk", wrappedJWK, wrapper, {name: "AES-GCM", iv}, aes, false, ["encrypt"]))
	await run("hkdf", () => S.deriveKey({name: "HKDF", hash: "SHA-256", salt: new Uint8Array(1), info: new Uint8Array(1)}, secret, aes, false, ["encrypt"]))
	await run("ecdh", () => S.deriveKey({name: "ECDH", public: pairs[0].publicKey}, pairs[1].privateKey, aes, false, ["encrypt"]))
	await run("generate", () => S.generateKey(aes, false, ["encrypt"]))
	await run("generate pair", () => S.generateKey({name: "ECDSA", namedCurve: "P-256"}, false, ["sign"]))
	await run("look", () => hmac.usages.length + hmac.algorithm.name.length)
	where = ""; busy = true
	for (const f of undo.reverse()) f()
	const failed = Object.keys(out).filter(k => out[k] instanceof Error).map(k => k + ": " + out[k].message)
	return "leaks: " + [...leaks].join(", ") + "; failed: " + failed.join(", ")
})().then(v => { done = v }, e => { done = "threw " + e + " " + e.stack })`)
	got := ""
	for i := 0; i < 500 && got == ""; i++ {
		time.Sleep(10 * time.Millisecond)
		got = p.eval("done")
	}
	if want := "leaks: ; failed: misuse: the key cannot sign"; !strings.Contains(got, want) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
