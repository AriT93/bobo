package web

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
	"time"
)

// Streams that do not end, do not move or run in a circle leave the page usable.
func TestStreamsHostile(t *testing.T) {
	for name, body := range map[string]string{
		"endless pipe": `new ReadableStream({pull(c) { c.enqueue(1) }}).pipeTo(new WritableStream)`,
		"pipe loop": `const t = new TransformStream({start(c) { c.enqueue(1) }}, {}, {highWaterMark: 1})
			t.readable.pipeTo(t.writable)`,
		"endless iteration": `(async () => { for await (const v of new ReadableStream({pull(c) { c.enqueue(1) }})) ; })()`,
		"endless body":      `new Response(new ReadableStream({pull(c) { c.enqueue(new Uint8Array(0)) }})).text()`,
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, nil, "<p>", options_{limit: 300 * time.Millisecond})
			p.eval(body)
			p.settle()
			if got := p.await(`return 1 + 1`); got != "2" {
				t.Errorf("after it: %q", got)
			}
		})
	}

	p := open(t, nil, "<p>", options_{})
	for _, c := range [][2]string{
		// A sink that never settles stops the source.
		{`let pulls = 0, writes = 0
			const src = new ReadableStream({pull(c) { pulls++; c.enqueue(1) }})
			src.pipeTo(new WritableStream({write() { writes++; return new Promise(() => {}) }}))
			await new Promise(r => setTimeout(r, 20))
			return [pulls <= 3, writes].join()`, "true,1"},
		// A branch that nobody reads keeps the chunks and does not stop the other.
		{`let n = 0
			const [a, b] = new ReadableStream({pull(c) { c.enqueue(++n) }}).tee()
			const r = a.getReader()
			for (let i = 0; i < 1000; i++) await r.read()
			return n >= 1000 && n < 1005`, "true"},
		{`const r = new Response(new ReadableStream({pull(c) { c.enqueue(new Uint8Array(4 << 20)) }}))
			try { await r.text() } catch (e) { return e.message }`, "the body is too large"},
		{`const w = []
			for (let i = 0; i < 64; i++) w.push(new CompressionStream("gzip").writable.getWriter())
			const all = [...w, new CompressionStream("gzip").writable.getWriter()]
			const s = []
			for (let i = 0; i < 65; i++) {
				const c = new DecompressionStream("gzip")
				const x = c.writable.getWriter()
				c.readable.getReader().read().catch(() => {})
				s.push(x.write(new Uint8Array([31])).then(() => "ok", e => e.message))
			}
			const got = await Promise.all(s)
			return [got.filter(v => v === "ok").length, got[64]].join()`, "64,too many compression streams are open"},
	} {
		if got := p.await(c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestDecompressionBomb(t *testing.T) {
	defer func(n int) { maxInflated = n }(maxInflated)
	maxInflated = 1 << 20
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	z.Write(make([]byte, 4<<20))
	z.Close()
	h := &host{files: map[string]string{"https://a.test/bomb": packed.String()}}
	p := open(t, h, "<p>", options_{})
	got := p.await(`let size = 0
		const r = await fetch("/bomb")
		try { for await (const c of r.body.pipeThrough(new DecompressionStream("gzip"))) size += c.length } catch (e) { return [e.message, size <= 1 << 20] }`)
	if got != "the decompressed data is too large,true" {
		t.Errorf("got %q", got)
	}
}

func TestUnreadResponse(t *testing.T) {
	defer func(d time.Duration) { bodyIdle = d }(bodyIdle)
	bodyIdle = 10 * time.Millisecond
	h := &host{files: map[string]string{"https://a.test/big": strings.Repeat("x", 100)}}
	p := open(t, h, "<p>", options_{})
	got := p.await(`const r = await fetch("/big")
		await new Promise(f => setTimeout(f, 500))
		try { return await r.text() } catch (e) { return e.name }`)
	if got != "TypeError" {
		t.Errorf("got %q", got)
	}
}
