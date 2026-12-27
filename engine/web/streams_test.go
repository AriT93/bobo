package web

import "testing"

// await runs an async function and gives what it returns.
func (p *page) await(body string) string {
	p.t.Helper()
	p.eval(`globalThis.out = "pending"; (async () => {` + body + `})().then(v => out = String(v), e => out = "threw " + e)`)
	p.settle()
	return p.eval("out")
}

func TestStreams(t *testing.T) {
	p := open(t, nil, "<p>", options_{})
	for _, c := range [][2]string{
		{`const out = []
			const src = new ReadableStream({start(c) { c.enqueue(1); c.enqueue(2); c.close() }})
			const double = new TransformStream({transform(v, c) { c.enqueue(v * 2) }, flush(c) { c.enqueue("end") }})
			await src.pipeThrough(double).pipeTo(new WritableStream({write(v) { out.push(v) }, close() { out.push("closed") }}))
			return out.join()`, "2,4,end,closed"},
		{`const out = []; for await (const v of ReadableStream.from([1, Promise.resolve(2)])) out.push(v); return out.join()`, "1,2"},
		{`let pulls = 0
			const [a, b] = new ReadableStream({pull(c) { if (++pulls > 3) c.close(); else c.enqueue(pulls) }}).tee()
			const all = async s => { const out = []; for await (const v of s) out.push(v); return out.join("") }
			return (await Promise.all([all(a), all(b)])).join()`, "123,123"},
		{`let n = 0
			const src = new ReadableStream({type: "bytes", pull(c) {
				if (c.byobRequest) { const v = c.byobRequest.view; v[0] = ++n; c.byobRequest.respond(1) }
				if (n === 3) c.close()
			}})
			const r = src.getReader({mode: "byob"}), out = []
			let buf = new ArrayBuffer(4)
			for (;;) {
				const {value, done} = await r.read(new Uint8Array(buf))
				if (done) return out.join()
				out.push(value[0]); buf = value.buffer
			}`, "1,2,3"},
		{`const [a, b] = new ReadableStream({type: "bytes", start(c) { c.enqueue(new Uint8Array([1, 2, 3])); c.close() }}).tee()
			const x = await a.getReader().read(), y = await b.getReader({mode: "byob"}).read(new Uint8Array(8))
			return [x.value.join(""), y.value.join("")].join()`, "123,123"},
		{`const w = new WritableStream({write: () => new Promise(() => {})}, new CountQueuingStrategy({highWaterMark: 2})).getWriter()
			w.write(1); const first = w.desiredSize; w.write(2); return [first, w.desiredSize]`, "1,0"},
		{`const c = new AbortController, seen = []
			const p = new ReadableStream({cancel() { seen.push("cancel") }}).pipeTo(new WritableStream({abort() { seen.push("abort") }}), {signal: c.signal})
			c.abort()
			try { await p } catch (e) { seen.push(e.name) }
			return seen.join()`, "abort,cancel,AbortError"},
		{`const r = new Response("héllo"); const rd = r.body.getReader({mode: "byob"}); const {value} = await rd.read(new Uint8Array(100)); return value.length`, "6"},
		{`const r = new Response(new Blob(["ab"]).stream()); const c = r.clone(); return (await r.text()) + (await c.text())`, "abab"},
		{`const e = new TextEncoderStream, d = new TextDecoderStream
			const src = ReadableStream.from(["a\ud83d", "\ude00é"])
			let out = ""; for await (const s of src.pipeThrough(e).pipeThrough(d)) out += s + "|"; return out`, "a|😀é|"},
		{`const text = "hello ".repeat(100000), out = []
			for (const format of ["gzip", "deflate", "deflate-raw"]) {
				const packed = await new Response(new Blob([text]).stream().pipeThrough(new CompressionStream(format))).arrayBuffer()
				const back = new Response(new Blob([packed]).stream().pipeThrough(new DecompressionStream(format)))
				out.push(packed.byteLength < 4000, await back.text() === text)
				for (const bad of [packed.slice(0, -2), new Uint8Array([...new Uint8Array(packed), 0])]) {
					try { await new Response(new Blob([bad]).stream().pipeThrough(new DecompressionStream(format))).arrayBuffer(); out.push("no error") } catch (e) { out.push(e.name) }
				}
			}
			return out.join()`, "true,true,TypeError,TypeError,true,true,TypeError,TypeError,true,true,TypeError,TypeError"},
	} {
		if got := p.await(c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestBodyReuse(t *testing.T) {
	p := open(t, nil, "<p>", options_{})
	got := p.await(`const r = new Response("a"); await r.text()
		const out = []
		try { r.body.getReader() } catch (e) { out.push(e.name) }
		const q = new Request("/", {method: "POST", body: new Response("bc").body, duplex: "half"})
		const moved = new Request(q.clone())
		out.push(await moved.text(), await q.text())
		return out.join()`)
	if got != "TypeError,bc,bc" {
		t.Errorf("got %q", got)
	}
}
