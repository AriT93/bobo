package web

import (
	"context"
	"strings"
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
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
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
const abortCtrl = new AbortController()
const r2 = await fetch("t", {signal: abortCtrl.signal}); abortCtrl.abort()
const order = []
const bodyRead = r2.text().catch(e => order.push(e.name))
Promise.resolve().then(() => order.push("next-microtask"))
await bodyRead
eq(order, ["AbortError", "next-microtask"])
eq(await thrown(() => r2.text()), "TypeError")
const abortAfterRead = new AbortController()
const r3 = await fetch("t", {signal: abortAfterRead.signal})
eq(await r3.text(), "hello")
abortAfterRead.abort()
eq(await thrown(() => r3.text()), "TypeError")
const h = new Headers({"X-B": " 2 ", a: "1"}); h.append("x-b", "3")
eq([...h], [["a", "1"], ["x-b", "2, 3"]])
const q = new Request("t", {method: "post", body: new URLSearchParams("a=1 2"), headers: {Cookie: "no"}})
eq([q.method, q.headers.get("content-type"), q.headers.get("cookie"), await q.text()], ["POST", "application/x-www-form-urlencoded;charset=UTF-8", null, "a=1+2"])
const f = new FormData(); f.append("k", "v\n"); f.append("file", new Blob(["abc"], {type: "Text/X"}), "n.txt")
const g = await new Response(f).formData()
eq([g.get("k"), g.get("file").name, g.get("file").type, await g.get("file").text()], ["v\r\n", "n.txt", "text/x", "abc"])
eq([...(await new Response(new FormData()).formData())], [])
eq([...(await new Request("about:blank", {method: "POST", body: new FormData()}).formData())], [])
eq(await thrown(() => new Response("", {headers: {"content-type": "multipart/form-data; boundary=x"}}).formData()), "TypeError")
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

func TestFetchOpaqueRedirectExposesRequestURL(t *testing.T) {
	const target = "https://a.test/dir/redirect"
	h := &host{opaqueRedirect: target}
	runScript(t, h, `
const r = await fetch("redirect", {redirect: "manual"})
eq([r.type, r.status, r.url], ["opaqueredirect", 0, "https://a.test/dir/redirect"])
`)
}

func TestSVGElementInterfaces(t *testing.T) {
	runScript(t, &host{}, `
const svgNS = "http://www.w3.org/2000/svg"
const svg = document.createElementNS(svgNS, "svg")
const a = document.createElementNS(svgNS, "a")
const path = document.createElementNS(svgNS, "path")
svg.append(a, path)
document.body.append(svg)
eq([svg instanceof SVGSVGElement, a instanceof SVGAElement, a instanceof SVGGraphicsElement,
    path instanceof SVGPathElement, path instanceof SVGGraphicsElement], [true, true, true, true, true])
eq(document.querySelector("svg a") instanceof SVGAElement, true)
eq([a.href instanceof SVGAnimatedString, a.href.baseVal, a.href === a.href], [true, "", true])
a.href.baseVal = "/somewhere"
a.target = "_blank"
eq([a.getAttribute("href"), a.target, a.href.animVal], ["/somewhere", "_blank", "/somewhere"])
const parsed = new DOMParser().parseFromString('<svg xmlns="' + svgNS + '"><a/></svg>', "image/svg+xml")
eq(parsed.querySelector("a") instanceof SVGAElement, true)
const source = new DOMParser().parseFromString('<svg xmlns="' + svgNS + '" xmlns:xlink="http://www.w3.org/1999/xlink"><a target="_parent" xlink:href="old"/></svg>', "image/svg+xml")
const parsedAnchor = source.querySelector("a")
eq([parsedAnchor.target, parsedAnchor.href.baseVal], ["_parent", "old"])
parsedAnchor.href.baseVal = "new"
eq([parsedAnchor.getAttribute("href"), parsedAnchor.getAttributeNS("http://www.w3.org/1999/xlink", "href")], [null, "new"])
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

func TestXHRChangeTimeout(t *testing.T) {
	const url = "https://a.test/dir/slow"
	h := &host{wait: map[string]chan struct{}{url: make(chan struct{})}}
	runScript(t, h, `
	const x = new XMLHttpRequest
	x.open("GET", "slow")
	x.send()
	x.timeout = 1
	await new Promise(done => x.onloadend = done)
	eq([x.readyState, x.status], [4, 0])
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
eq(await thrown(() => postMessage("", "*", null)), "TypeError")
eq(await thrown(() => postMessage("", {transfer: null})), "TypeError")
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
let all = ""; for (let i = 0; i < 256; i++) all += String.fromCharCode(i)
eq(atob(btoa(all)) === all, true)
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

func TestAESKW(t *testing.T) {
	runScript(t, nil, `
const s = crypto.subtle, hex = b => Array.from(new Uint8Array(b), v => v.toString(16).padStart(2, "0")).join("")
const kek = Uint8Array.from({length: 16}, (_, i) => i), plain = Uint8Array.from([0, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff])
const key = await s.importKey("raw", kek, "AES-KW", true, ["wrapKey", "unwrapKey"])
const data = await s.importKey("raw", plain, "AES-KW", true, ["wrapKey"])
const wrapped = await s.wrapKey("raw", data, key, "AES-KW")
eq(hex(wrapped), "1fa68b0a8112b447aef34bd8fb5a7b829d3e862371d2cfe5")
eq(hex(await s.exportKey("raw", await s.unwrapKey("raw", wrapped, key, "AES-KW", "AES-KW", true, ["wrapKey"]))), hex(plain))
const jwk = await s.exportKey("jwk", key)
eq(jwk.alg, "A128KW")
const imported = await s.importKey("jwk", jwk, "AES-KW", true, ["wrapKey", "unwrapKey"])
eq(hex(await s.wrapKey("raw", data, imported, "AES-KW")), hex(wrapped))
const corrupt = new Uint8Array(wrapped).slice(); corrupt[0] ^= 1
eq(await thrown(() => s.unwrapKey("raw", corrupt, key, "AES-KW", "AES-KW", true, ["wrapKey"])), "OperationError")
const base = await s.importKey("raw", new Uint8Array([1, 2, 3]), "HKDF", false, ["deriveKey"])
const derived = await s.deriveKey({name: "HKDF", hash: "SHA-256", salt: new Uint8Array(), info: new Uint8Array()}, base, {name: "AES-KW", length: 128}, true, ["wrapKey"])
eq(derived.algorithm.name, "AES-KW")
const pb = await s.importKey("raw", new Uint8Array([1, 2, 3]), "PBKDF2", false, ["deriveKey"])
eq((await s.deriveKey({name: "PBKDF2", hash: "SHA-256", salt: new Uint8Array(), iterations: 1}, pb, {name: "AES-KW", length: 128}, true, ["wrapKey"])).algorithm.name, "AES-KW")
`)
}

func TestAESGCMTagLengths(t *testing.T) {
	runScript(t, nil, `
const s = crypto.subtle, hex = b => Array.from(new Uint8Array(b), v => v.toString(16).padStart(2, "0")).join("")
const key = await s.importKey("raw", new Uint8Array(16), "AES-GCM", false, ["encrypt", "decrypt"])
const plain = new Uint8Array(16), iv = new Uint8Array(12)
for (const [tagLength, tag] of [[32, "ab6e47d4"], [64, "ab6e47d42cec13bd"], [96, "ab6e47d42cec13bdf53a67b2"], [104, "ab6e47d42cec13bdf53a67b212"], [112, "ab6e47d42cec13bdf53a67b21257"], [120, "ab6e47d42cec13bdf53a67b21257bd"], [128, "ab6e47d42cec13bdf53a67b21257bddf"]]) {
	const alg = {name: "AES-GCM", iv, tagLength}, encrypted = await s.encrypt(alg, key, plain)
	eq(hex(encrypted), "0388dace60b6a392f328c2b971b2fe78" + tag)
	eq(hex(await s.decrypt(alg, key, encrypted)), hex(plain), String(tagLength))
	const corrupt = new Uint8Array(encrypted).slice(); corrupt[0] ^= 1
	eq(await thrown(() => s.decrypt(alg, key, corrupt)), "OperationError", "bad tag " + tagLength)
}
for (const nonceLength of [8, 16, 20]) {
	const alg = {name: "AES-GCM", iv: new Uint8Array(nonceLength), tagLength: 32}
	const encrypted = await s.encrypt(alg, key, plain)
	eq(hex(await s.decrypt(alg, key, encrypted)), hex(plain), String(nonceLength))
}
`)
}

func TestCryptoDetachedBufferCopy(t *testing.T) {
	runScript(t, nil, `
const s = crypto.subtle, hex = b => Array.from(new Uint8Array(b), v => v.toString(16).padStart(2, "0")).join("")
const key = await s.importKey("raw", new Uint8Array(16), "AES-GCM", false, ["encrypt", "decrypt"])
const plain = new Uint8Array([1, 2, 3])
const encryptAlg = {get name() { if (!plain.buffer.detached) plain.buffer.transfer(); return "AES-GCM" }, iv: new Uint8Array(12)}
const encrypted = await s.encrypt(encryptAlg, key, plain)
eq(encrypted.byteLength, 16, "detached plaintext is copied as empty")
const ciphertext = new Uint8Array([1, 2, 3, 4])
const decryptAlg = {get name() { if (!ciphertext.buffer.detached) ciphertext.buffer.transfer(); return "AES-GCM" }, iv: new Uint8Array(12)}
eq(await thrown(() => s.decrypt(decryptAlg, key, ciphertext)), "OperationError", "detached ciphertext is copied as empty")
const digestData = new Uint8Array([1])
const digestAlg = {get name() { if (!digestData.buffer.detached) digestData.buffer.transfer(); return "SHA-256" }}
eq(hex(await s.digest(digestAlg, digestData)), "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", "detached digest data is copied as empty")
`)
}

func TestForms(t *testing.T) {
	h := &host{}
	p := open(t, h, `<!doctype html><style></style><body><form id=f action="/go" method=post>
<input name=a value="x y" required><input type=checkbox name=c checked><input type=submit name=s value=S>
<input type=file name=up><select name=sel><option>1<option selected>2</select><textarea name=t>a
b</textarea><input type=email name=e><input type=date name=d value=2024-02-29 step=2 min=2024-02-01><input name=p pattern="(?=.*\d)[a-z0-9]+" value=abc></form>`, options_{})
	p.settle()
	p.eval(`const eq = (got, want, what = "") => { const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) log("got " + a + " want " + b + " " + what) }
const f = document.forms[0], [a, c, s, up, sel, t, e, d, p] = f.elements
eq([p.validity.patternMismatch, p.matches(":invalid"), f.matches(":invalid"), f.checkValidity()], [true, true, true, false])
p.value = "a1"
eq([p.validity.valid, f.checkValidity(), p.matches(":valid"), p.matches(":user-valid")], [true, true, true, false])
e.value = "no"; eq(e.validity.typeMismatch, true); e.value = ""
eq([d.valueAsNumber, d.valueAsDate.toISOString(), d.validity.stepMismatch], [1709164800000, "2024-02-29T00:00:00.000Z", false])
d.stepUp(); eq(d.value, "2024-03-02")
d.valueAsDate = new Date(0); eq([d.value, d.validity.rangeUnderflow], ["1970-01-01", true]); d.value = "2024-02-03"
a.value = ""; eq([a.validity.valueMissing, a.validationMessage !== ""], [true, true])
a.setCustomValidity("bad"); eq(a.validationMessage, "bad"); a.setCustomValidity("")
let fired = 0; a.oninvalid = () => fired++; f.requestSubmit(); eq([fired, document.activeElement === a, a.matches(":user-invalid")], [1, true, true])
a.value = "x y"
eq([...new FormData(f)].map(([k, v]) => k + "=" + (v.name ?? v)), ["a=x y", "c=on", "up=", "sel=2", "t=a\r\nb", "e=", "d=2024-02-03", "p=a1"])
f.addEventListener("formdata", ev => ev.formData.append("more", "é"))
f.addEventListener("submit", ev => eq(ev.submitter, s))
s.click()`)
	p.settle()
	p.eval(`f.enctype = "multipart/form-data"; f.submit()`)
	p.settle()
	p.eval(`f.method = "get"; f.acceptCharset = "windows-1252"; f.submit()`)
	p.settle()
	if got := h.take(); got != "" {
		t.Error(got)
	}
	if len(h.nav) != 3 {
		t.Fatalf("navigations: %v", h.nav)
	}
	want := "a=x+y&c=on&s=S&up=&sel=2&t=a%0D%0Ab&e=&d=2024-02-03&p=a1&more=%C3%A9"
	if n := h.nav[0]; n.Method != "POST" || n.ContentType != "application/x-www-form-urlencoded" || n.Body != want {
		t.Errorf("%v", n)
	}
	if n := h.nav[1]; !strings.HasPrefix(n.ContentType, "multipart/form-data; boundary=") || !strings.Contains(n.Body, `name="up"; filename=""`) {
		t.Errorf("%v", n)
	}
	if n := h.nav[2]; n.Method != "GET" || !strings.HasSuffix(n.URL, "&more=%E9") {
		t.Errorf("%v", n)
	}
}

func TestDialogDetails(t *testing.T) {
	p := open(t, nil, `<!doctype html><input id=i><dialog id=d><button>a</button><button autofocus id=b>b</button></dialog><details name=g id=x open></details><details name=g id=y></details>`, options_{}).settle()
	p.eval(`i.focus(); d.showModal(); log(document.activeElement.id); d.close(); log(document.activeElement.id)
y.ontoggle = e => log(e.oldState + ">" + e.newState); y.open = true; log(x.open)`)
	p.settle()
	if got := p.h.take(); got != "b\ni\nfalse\nclosed>open" {
		t.Error(got)
	}
}

func TestSecureContext(t *testing.T) {
	const src = `[isSecureContext, "onpointerrawupdate" in window, "onpointerrawupdate" in document.body, "getCoalescedEvents" in new PointerEvent("x"),
"SubtleCrypto" in window, "subtle" in crypto, "randomUUID" in crypto].join()`
	for url, want := range map[string]string{
		"https://a.test/": "true,true,true,true,true,true,true", "http://a.test/": "false,false,false,false,false,false,false",
		"http://localhost/": "true,true,true,true,true,true,true",
	} {
		q := open(t, nil, `<!doctype html>`, options_{url: url}).settle()
		q.eval("log(" + src + ")")
		if got := q.h.take(); got != want {
			t.Error(url, got)
		}
	}
}

func TestNonce(t *testing.T) {
	const src = `<!doctype html><script nonce=abc>const s = document.querySelector("script"), c = s.cloneNode(true)
const d = document.createElement("script"); d.nonce = "abc"; d.textContent = "log('made', document.querySelector('script:last-of-type').getAttribute('nonce') === '')"
log(s.nonce, s.getAttribute("nonce") === "", c.nonce, document.querySelector("script[nonce=abc]") === null)
document.head.append(d)
const e = c.cloneNode(true); document.head.append(e); log(e.nonce, e.getAttribute("nonce") === "")
s.setAttribute("nonce", "x"); log(s.nonce, s.getAttribute("nonce"))</script>`
	p := open(t, nil, src, options_{policies: []string{"script-src 'nonce-abc'"}}).settle()
	if got := p.h.take(); got != "abc true abc true\nmade false\nabc true\nx x" {
		t.Errorf("%q", got)
	}
	// Without a policy in the response the attribute stays.
	p = open(t, nil, `<!doctype html><p nonce=abc></p><script>log(document.querySelector("p").getAttribute("nonce"))</script>`, options_{}).settle()
	if got := p.h.take(); got != "abc" {
		t.Errorf("%q", got)
	}
}

// A meta element after the first 1024 bytes still says how to read a document,
// unless a script has run.
func TestLateCharset(t *testing.T) {
	pad := "<!--" + strings.Repeat("x", 2000) + "-->"
	const show = `<script>log(document.characterSet, document.title, document.body.textContent.trim().slice(0, 2), document.querySelectorAll("meta").length)</script>`
	for _, c := range []struct{ src, want string }{
		// All ASCII before the meta: the rest is read another way.
		{pad + `<meta charset=utf-8><title>é</title><body>é` + show, "UTF-8 é él 1"},
		// The title was read wrong: the document starts again.
		{`<title>é</title>` + pad + `<meta charset=utf-8><body>é` + show, "UTF-8 é él 1"},
		// A script ran, so what was read stays.
		{`<title>é</title><script></script>` + pad + `<meta charset=utf-8><body>é` + show, "windows-1252 Ã© Ã© 1"},
	} {
		p := open(t, nil, c.src, options_{kind: "text/html"}).settle()
		if got := p.h.take(); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

func TestSlotChange(t *testing.T) {
	const src = `<!doctype html><body><div id=h><b slot=a>b</b></div><script>
const root = h.attachShadow({mode: "open"})
root.innerHTML = "<slot name=a></slot><slot></slot>"
const [a, d] = root.children
root.addEventListener("slotchange", e => log("change", e.target.name || "-", e.target.assignedNodes().map(n => n.nodeName).join("+")))
const tick = () => new Promise(f => setTimeout(f))
;(async () => {
	await tick(); log("moves")
	h.append(document.createElement("i"), document.createElement("u")); await tick()
	h.lastChild.slot = "a"; await tick()
	a.name = "z"; await tick()
	a.name = "a"; await tick()
	h.querySelector("i").remove(); await tick()
	const first = document.createElement("slot"); first.name = "a"; root.prepend(first); await tick()
	first.remove(); await tick()
	d.append("fallback"); await tick()
	log("done", h.firstChild.assignedSlot === a)
})()</script>`
	want := strings.Join([]string{
		"change a B", "moves",
		"change - I+U",
		"change - I", "change a B+U",
		"change z ",
		"change a B+U",
		"change - ",
		"change a B+U", "change a ", // the new first slot, and the old one
		"change a B+U",
		"change - ",
		"done true",
	}, "\n")
	p := open(t, nil, src, options_{}).settle()
	if got := p.h.take(); got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestScriptLines(t *testing.T) {
	const src = "<!doctype html>\n<p>\r\n<script>\nlog(new Error().stack.match(/page.html:(\\d+)/)[1])\n</script>\n<script type=module>log(new Error().stack.match(/:(\\d+):\\d+/)[1])</script>\n<script>\n\nnope()</script>"
	p := open(t, nil, src, options_{}).settle()
	got := p.h.take()
	for _, want := range []string{"4", "page.html:9:", "\n6"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}

// A page may give all objects a toJSON. What the modules send must not change.
func TestPageToJSON(t *testing.T) {
	h := &host{files: map[string]string{"https://a.test/dir/t": "hello"}}
	runScript(t, h, `
const result = r => new Promise((ok, fail) => { r.onsuccess = () => ok(r.result); r.onerror = () => fail(r.error) })
Object.prototype.toJSON = Array.prototype.toJSON = () => "changed"
let text, row, sent, wrapped, own
try {
	text = await (await fetch("t", {headers: {a: "b"}})).text()
	const open = indexedDB.open("json", 1)
	open.onupgradeneeded = () => open.result.createObjectStore("rows").createIndex("i", "a", {multiEntry: true})
	const s = (await result(open)).transaction("rows", "readwrite").objectStore("rows")
	s.put({a: [1, "x"], m: new Map([[1, 2]])}, [1, "k"])
	row = await result(s.index("i").get("x"))
	const {port1, port2} = new MessageChannel
	sent = await new Promise(done => { port2.onmessage = e => done(e.data); port1.postMessage({a: [1]}) })
	const alg = {name: "AES-GCM", iv: new Uint8Array(12)}, c = crypto.subtle
	const key = await c.generateKey({name: "AES-GCM", length: 128}, true, ["encrypt", "decrypt", "wrapKey", "unwrapKey"])
	const w = await c.wrapKey("jwk", key, key, alg)
	wrapped = (await c.unwrapKey("jwk", w, key, alg, "AES-GCM", true, ["encrypt"])).type
	own = await Response.json({}).text()
} finally {
	delete Object.prototype.toJSON
	delete Array.prototype.toJSON
}
eq([text, row.a, row.m.get(1), sent, wrapped, own], ["hello", [1, "x"], 2, {a: [1]}, "secret", '"changed"'])
`)
}
