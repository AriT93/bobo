# engine/web

The document, the window and the event loop of a page. It joins `engine/dom`,
`engine/html`, `engine/css` and `engine/js`, and knows no network: a `Host`
fetches scripts, keeps cookies and hears of navigations. `engine/content` is
that host in the content process.

```go
p, err := web.New(web.Options{Host: host})
go p.Loop.Run(ctx)
loaded := p.Load(web.Source{URL: u, ContentType: t, Body: body})
p.Settle(ctx, loaded, 400*time.Millisecond)
// in a task of the loop
html, err := p.Serialize(false)
```

## Design

- `idl/` has the interfaces, taken from the standards. `go generate` writes the
  Go interfaces (`api`) and what scripts see (`binding`). `assert.go` lists the
  types that implement them.
- One Go type, `node`, implements most node interfaces. The binding checks the
  class of the receiver before it calls Go, so a wrong or foreign object is a
  `TypeError`.
- Attributes that only reflect a content attribute are generated from
  `Reflect...` in the IDL.
- The loop feeds the parser in small tasks. A script stops the parser until it
  has run. `script.go` prepares and orders scripts, `load.go` does the rest of
  the life of a document.
- Modules are compiled when they arrive, and their imports are fetched next.
  `import()` of a module that is not there yet waits, and the page with it.
- CSS properties are named properties of a style, not 1000 accessors. This keeps
  the start of a page at about 1.5 ms and 0.8 MB of JavaScript heap.

## Web APIs

Fetch, streams, `Blob`, `FormData`, `XMLHttpRequest`, encodings, messaging,
user timing, Web Crypto, `WebSocket` and `EventSource` are JavaScript in
`jsapi/`, not IDL. Each module is compiled when a page first uses one of its
globals, so they cost a page that uses none of them little. The host functions
they call are in `webapi.go`, `crypto.go`, `submit.go` and `sockets.go`, and the
functions that the modules keep are taken before the first script. Buffers are
on the JavaScript heap and count toward its limit. A `Host` that also is a
`SocketHost` does WebSocket connections.

### Streams and bodies

`jsapi/streams.js` follows the Streams Standard, with byte streams. The bodies
of responses and blobs are byte streams, and a response body is read from the
host only when a script asks for it. `compression.go` has gzip, deflate and
deflate-raw from the standard library.

A response that no script reads for 30 seconds is given up, because it holds a
request and a connection. One that has arrived in full is kept.

## Forms

`form.go` has the state of controls, `values.go` typed values and constraint
validation, `submit.go` the entry list and submission. A submission is a
`Navigation` with the body and its content type. `engine/content` sends a body
of up to 16 MiB to the broker. A larger one is left out, and opening the
navigation fails with an error that says so.

## Ownership

- A node has one wrapper for as long as a script can reach its tree. A wrapper
  that a script changed or refers to keeps the whole tree of the node, and the
  tree keeps such wrappers. Trees include template contents and shadow roots.
- Listeners, observers, filters and handlers belong to the object they were
  given to. So a cycle through a node and a closure is garbage like any other.
- What Go must keep for later, such as an observer with records, is pinned until
  that has happened.

`own_test.go` checks this with a collection at every step.

## Layout

`Layout` in `layout.go` is all that depends on styles and boxes:
`getComputedStyle`, `innerText`, sizes, scrolling, `elementFromPoint` and
`IntersectionObserver`. `Options.Layout` makes one for the document of the
window. Without it an element has no size, is visible, has the styles of its
`style` attribute, and `innerText` is `textContent`. Its methods are those of
`layout.View` but for the type of a rectangle.

## Limits

| What | Limit |
| --- | --- |
| a task | the host's `TaskLimit`. Parsing, serializing and selectors look at it too |
| events dispatched inside each other | 200 |
| `document.write` inside each other | 21 |
| a script file | 16 MiB |
| modules | 5000 |
| a storage area | 5 MiB |
| a response or stream read at once | 64 MiB |
| compression streams open | 64 |
| one `DecompressionStream` gives | 256 MiB |
| `EventSource` objects open | 16; an event is at most 4 MiB |
| WebSockets open | 32; a message at most 4 MiB, 16 MiB unsent |

Trees and parsers use no recursion. Nodes count toward the memory limit of the
runtime. A panic in a host function ends the script and is told to `OnPanic`.

## What the content security policy is worth here

This process enforces inline scripts, handlers, `eval`, WebAssembly and `meta`
policies. That protects an honest page from injected markup. It does nothing
once an attacker controls the process. The broker enforces the policy of the
response for requests, whatever happens here. It does not know `meta` policies.

## Gaps

- No frames: an `iframe` has no window and does not load. `window.open` returns
  null. Style sheets and images do not load either and have no `sheet` or events.
- No workers or `Intl`.
- Streams cannot be transferred with `postMessage`. There is no `owning` type
  and no Brotli. A stream body of `fetch` is read in full before it is sent.
- `XMLHttpRequest` reports upload progress only at its end, and listeners on
  `upload` do not force a preflight.
- `blob:` URLs work in `fetch` and `XMLHttpRequest`, not as the address of a
  script or module. A header value above U+007F is sent as UTF-8. The
  `referrer` of a request is ignored.
- Web Crypto has no Ed25519 or X25519. RSA keys have at most 4096 bits to
  generate. `structuredClone` refuses objects with a `toStringTag` of their own.
- WebSocket has no extensions, so no compression. `EventSource` sends
  `Last-Event-ID` with a preflight when it goes to another origin.
- Forms: no files can be chosen, so file inputs are always empty. `tooLong` and `tooShort` are always false,
  as there is no typing that they would judge, and so is `badInput`. A GET or
  POST submission ignores `target`.
- No CSS object model but for style declarations. No CSS and text modules.
- `ResizeObserver` and `selection.modify` do nothing. `IntersectionObserver`
  answers once.
- No scoped custom element registries. Template contents belong to the document
  and not to an inert one.
- A late `meta` charset counts in the first 64 KB of a document and before its
  first script.
- The scripts of an XML document run after all of it was parsed.
- A URL imported as both JavaScript and JSON fails.
- Lines of inline scripts are those of the document as it came, so
  `document.write` shifts them. Columns count from the start of the script on its
  first line.
- `Intl` is small. Numbers, plural rules and collation follow the locale as far
  as `golang.org/x/text` does. Words and date orders are those of en, de, fr and
  es, with en for the rest (en-CA, sv and lt have ISO dates), and each format
  says so in `resolvedOptions().locale`. Numbers use the digits of CLDR 32.
  There are no eras but AD and BC, no other calendars, no long names of time
  zones or currencies, no `Segmenter`, `DisplayNames` or `Locale`, and
  `toLocaleUpperCase` does not know the locale.
- Sorting by locale is quick for ASCII strings in the languages that the table
  in `collation.go` knows; other strings go through `golang.org/x/text/collate`,
  several times slower. `ignorePunctuation` and `caseFirst` do
  nothing.
- With no storage host, storage ends with the page.
