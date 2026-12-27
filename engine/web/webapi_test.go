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
