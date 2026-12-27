package web

import (
	"context"
	"testing"
	"time"
)

// script runs statements in an async function and waits for its end. Failures
// of eq are reported.
func runScript(t *testing.T, h *host, src string) {
	t.Helper()
	p := open(t, h, `<!doctype html><body>`, options_{})
	p.settle().eval(`const eq = (got, want, what = "") => { const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) log("got " + a + " want " + b + " " + what) }
const thrown = async f => { try { await f(); return "nothing" } catch (e) { return e.name } }
;(async () => {` + src + `
})().then(() => log("done"), e => log("failed " + e + "\n" + e.stack))`)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p.Loop.WaitSettled(ctx, 20*time.Millisecond, time.Second)
	if got := p.h.take(); got != "done" {
		t.Error(got)
	}
}

func TestFetch(t *testing.T) {
	h := &host{files: map[string]string{"https://a.test/dir/d.json": `{"a":1}`, "https://a.test/dir/t": "hello"}}
	runScript(t, h, `
const r = await fetch("d.json")
eq([r.status, r.ok, r.type, r.url, r.headers.get("content-type")], [200, true, "basic", "https://a.test/dir/d.json", "application/json"])
eq(r.bodyUsed, false)
const c = r.clone()
eq(await r.json(), {a: 1})
eq(await c.text(), '{"a":1}')
eq(await thrown(() => r.text()), "TypeError")
let got = ""
for await (const chunk of (await fetch("t")).body) got += new TextDecoder().decode(chunk)
eq(got, "hello")
const [x, y] = (await fetch("t")).body.tee()
eq([await new Response(x).text(), await new Response(y).text()], ["hello", "hello"])
eq(await (await fetch("data:text/plain;base64,aGk=")).text(), "hi")
eq(await thrown(() => fetch("nothing")), "TypeError")
const a = new AbortController()
const p = fetch("t", {signal: a.signal}); a.abort()
eq(await thrown(() => p), "AbortError")
const h = new Headers({"X-B": " 2 ", a: "1"}); h.append("x-b", "3")
eq([...h], [["a", "1"], ["x-b", "2, 3"]])
const q = new Request("t", {method: "post", body: new URLSearchParams("a=1 2"), headers: {Cookie: "no"}})
eq([q.method, q.headers.get("content-type"), q.headers.get("cookie"), await q.text()], ["POST", "application/x-www-form-urlencoded;charset=UTF-8", null, "a=1+2"])
const f = new FormData(); f.append("k", "v\n"); f.append("file", new Blob(["abc"], {type: "Text/X"}), "n.txt")
const g = await new Response(f).formData()
eq([g.get("k"), g.get("file").name, g.get("file").type, await g.get("file").text()], ["v\r\n", "n.txt", "text/x", "abc"])
const u = URL.createObjectURL(new Blob(["blob!"]))
eq(await (await fetch(u)).text(), "blob!")
URL.revokeObjectURL(u)
eq(await thrown(() => fetch(u)), "TypeError")
const b = new Blob(["a", new Uint8Array([98]), new Blob(["cd"])])
eq([b.size, await b.slice(1, -1).text()], [4, "bc"])
const fr = new FileReader()
const url = await new Promise(done => { fr.onload = e => done(fr.result + e.isTrusted); fr.readAsDataURL(b) })
eq(url, "data:application/octet-stream;base64,YWJjZA==true")
eq(await thrown(() => Headers.prototype.get.call({}, "a")), "TypeError")
eq(await thrown(() => Response.prototype.text.call({})), "TypeError")
eq(navigator.sendBeacon("t", "x"), true)
`)
}

func TestXHR(t *testing.T) {
	h := &host{files: map[string]string{"https://a.test/dir/d.json": `{"a":1}`, "https://a.test/dir/x.xml": `<a><b/></a>`}}
	runScript(t, h, `
const get = (url, setup) => new Promise(done => {
	const x = new XMLHttpRequest, seen = []
	x.open("GET", url)
	setup?.(x)
	x.onreadystatechange = () => seen.push(x.readyState)
	for (const t of ["loadstart", "load", "error", "abort", "timeout", "loadend"]) x.addEventListener(t, e => seen.push(t))
	x.addEventListener("loadend", () => done([x, seen.join()]))
	x.send()
})
let [x, seen] = await get("d.json")
eq(seen, "loadstart,2,3,4,load,loadend")
eq([x.status, x.responseText, x.getResponseHeader("Content-Type"), x.getAllResponseHeaders()], [200, '{"a":1}', "application/json", "content-type: application/json\r\n"])
;[x] = await get("d.json", x => x.responseType = "json")
eq(x.response, {a: 1})
;[x, seen] = await get("nothing")
eq([seen, x.status, x.readyState], ["loadstart,4,error,loadend", 0, 4])
;[x] = await get("x.xml", x => x.overrideMimeType("text/xml"))
eq(x.responseXML.documentElement.firstChild.nodeName, "b")
x = new XMLHttpRequest
x.open("GET", "d.json", false)
x.send()
eq([x.status, x.responseText], [200, '{"a":1}'])
x.open("GET", "nothing", false)
eq(await thrown(() => x.send()), "NetworkError")
x.open("GET", "data:,hi", false)
x.send()
eq(x.response, "hi")
eq(await thrown(() => new XMLHttpRequestUpload), "TypeError")
`)
}

func TestMessaging(t *testing.T) {
	runScript(t, nil, `
const a = {d: new Date(0), m: new Map([[1, {x: 1}]]), s: new Set([2]), r: /a/g, u: new Uint8Array([1, 2]), e: new TypeError("m")}
a.self = a
const b = structuredClone(a)
eq([b.self === b, b.d.getTime(), b.m.get(1).x, b.s.has(2), b.r.flags, [...b.u], b.e instanceof TypeError, b.e.message], [true, 0, 1, true, "g", [1, 2], true, "m"])
let deep = []; for (let i = 0; i < 1e5; i++) deep = [deep]
structuredClone(deep)
for (const bad of [() => 1, document.body, new WeakMap, Symbol(), new Headers]) eq(await thrown(() => structuredClone(bad)), "DataCloneError")
const buf = new ArrayBuffer(4)
eq([structuredClone(buf, {transfer: [buf]}).byteLength, buf.byteLength], [4, 0])
const ch = new MessageChannel
const got = await new Promise(done => { ch.port2.onmessage = e => done([e.data, e.ports.length, e.isTrusted]); ch.port1.postMessage({a: 1}) })
eq(got, [{a: 1}, 0, true])
const m = await new Promise(done => { addEventListener("message", e => done([e.data, e.origin, e.source === window]), {once: true}); postMessage("hi", "*") })
eq(m, ["hi", "https://a.test", true])
const one = new BroadcastChannel("c"), two = new BroadcastChannel("c")
eq(await new Promise(done => { two.onmessage = e => done(e.data); one.postMessage(5) }), 5)
performance.mark("x")
eq(performance.measure("y", "x").entryType, "measure")
eq(performance.getEntriesByName("x").length, 1)
eq(await new Promise(done => requestIdleCallback(d => done(d.timeRemaining() > 0))), true)
eq([atob(btoa("hi")), typeof queueMicrotask, typeof reportError], ["hi", "function", "function"])
const enc = new TextEncoder
eq([...enc.encode("é")], [195, 169])
eq(enc.encodeInto("aé", new Uint8Array(2)), {read: 1, written: 1})
eq(new TextDecoder("utf-16le").decode(new Uint8Array([97, 0])), "a")
`)
}

func TestCrypto(t *testing.T) {
	runScript(t, nil, `
const enc = s => new TextEncoder().encode(s), hex = b => Array.from(new Uint8Array(b), v => v.toString(16).padStart(2, "0")).join("")
const s = crypto.subtle
eq(hex(await s.digest("SHA-256", enc("abc"))), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
eq(crypto.getRandomValues(new Uint32Array(4)).length, 4)
eq(crypto.randomUUID().length, 36)
const mac = await s.importKey("raw", enc("key"), {name: "HMAC", hash: "SHA-256"}, true, ["sign", "verify"])
const sig = await s.sign("HMAC", mac, enc("The quick brown fox jumps over the lazy dog"))
eq(hex(sig), "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8")
eq(await s.verify("HMAC", mac, sig, enc("The quick brown fox jumps over the lazy dog")), true)
eq((await s.exportKey("jwk", mac)).k, "a2V5")
for (const name of ["AES-GCM", "AES-CBC", "AES-CTR"]) {
	const k = await s.generateKey({name, length: 256}, false, ["encrypt", "decrypt"])
	const p = {name, iv: new Uint8Array(name === "AES-GCM" ? 12 : 16), counter: new Uint8Array(16).fill(255), length: 64}
	eq(new TextDecoder().decode(await s.decrypt(p, k, await s.encrypt(p, k, enc("secret text of some length")))), "secret text of some length", name)
	eq(await thrown(() => s.exportKey("raw", k)), "InvalidAccessError")
}
const base = await s.importKey("raw", enc("password"), "PBKDF2", false, ["deriveBits", "deriveKey"])
eq(hex(await s.deriveBits({name: "PBKDF2", salt: enc("salt"), iterations: 2, hash: "SHA-256"}, base, 128)), "ae4d0c95af6b46d32d0adff928f06dd0")
for (const [alg, extra] of [[{name: "ECDSA", namedCurve: "P-256"}, {hash: "SHA-256"}], [{name: "RSA-PSS", modulusLength: 1024, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256"}, {saltLength: 32}], [{name: "RSASSA-PKCS1-v1_5", modulusLength: 1024, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256"}, {}]]) {
	const pair = await s.generateKey(alg, true, ["sign", "verify"])
	const use = {name: alg.name, ...extra}
	for (const format of ["jwk", "spki"]) {
		const pub = await s.importKey(format, await s.exportKey(format, pair.publicKey), alg, true, ["verify"])
		eq(await s.verify(use, pub, await s.sign(use, pair.privateKey, enc("m")), enc("m")), true, alg.name + format)
	}
	const priv = await s.importKey("jwk", await s.exportKey("jwk", pair.privateKey), alg, true, ["sign"])
	eq(await s.verify(use, pair.publicKey, await s.sign(use, priv, enc("m")), enc("m")), true)
}
const a = await s.generateKey({name: "ECDH", namedCurve: "P-384"}, false, ["deriveBits", "deriveKey"])
const b = await s.generateKey({name: "ECDH", namedCurve: "P-384"}, false, ["deriveBits"])
eq(hex(await s.deriveBits({name: "ECDH", public: b.publicKey}, a.privateKey, 256)), hex(await s.deriveBits({name: "ECDH", public: a.publicKey}, b.privateKey, 256)))
eq(await thrown(() => s.digest("MD5", enc("x"))), "NotSupportedError")
`)
}
