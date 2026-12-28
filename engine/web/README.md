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
`SocketHost` does WebSocket connections. IndexedDB uses the same lazy modules
and structured clone as messaging. Without an `IndexedDBHost`, the database
lives only in the page. The broker shares it by origin.

### Streams and bodies

`jsapi/streams.js` follows the Streams Standard, with byte streams. The bodies
of responses and blobs are byte streams, and a response body is read from the
host only when a script asks for it. `compression.go` has gzip, deflate and
deflate-raw from the standard library.

A response that no script reads for 30 seconds is given up, because it holds a
request and a connection. One that has arrived in full is kept.

## Dedicated workers

A worker has its own runtime, realm and loop on a goroutine. The scope uses
the Web IDL exposure `Worker`. The URL and base used by the network code are
private. `Worker` loads on first use. A worker can start another worker, run a
classic or module script, use `importScripts` in a classic script, and exchange
cloned messages, buffers and ports. The two loops exchange strings and port
numbers. A worker never calls into its owner's runtime. The first network
script must be same-origin. Classic imports can load opaque scripts and
module imports use CORS. If an opaque script fails to parse or throws during
evaluation, `importScripts` throws a fresh `NetworkError` at the call site.
Later errors from its callbacks report only `Script error.` without a location
or error object. A transferred readable stream uses a private
message port for pulls and chunks.

The process allows 32 workers, 16 per document and four levels deep. A worker
task has 60 seconds. A message has at most 4 MiB of packed text. At most 1000
messages or 16 MiB wait for a worker. The page and workers share the JavaScript
heap and WebAssembly memory limits. Workers end with their owner. `terminate()` cancels the worker's
context and interrupts its runtime. `close()` lets the current task finish.
After closing the page runtime, `WaitWorkers` waits for cleanup.

A local worker that posts one message used about 1.1 MB of JavaScript heap
in `BenchmarkWorker`. On a Ryzen 5 3550H the median of five runs of 100
starts was 17.8 ms from construction through delivery of the first message.
The cost depends on the loaded APIs and the host.

The page waits for startup, requests and messages. Short worker tasks and
one-shot timers within the settlement horizon also count. An idle worker,
a repeating timer or a long computation can outlive settlement.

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
  that has happened. An observer of sizes or intersections is pinned while it has
  targets, even if nothing else can reach them.

`own_test.go` checks this with a collection at every step.

## Layout

`Layout` in `layout.go` is all that depends on styles and boxes:
`getComputedStyle`, `innerText`, sizes, scrolling, `elementFromPoint`, media
queries and `IntersectionObserver`. `Options.Layout` makes one for the document
of the window, and `Rendered` in `render.go` gives that of `engine/layout`.
Without it an element has no size, is visible, has the styles of its `style`
attribute, and `innerText` is `textContent`.

The layout hears of changes and only does over what they affect, so a script may
change the tree and read a size in a loop. See
[engine/layout](../layout/README.md).

A frame runs the steps of the HTML Standard in its order: resize and scroll
events, media queries, animation frames, `ResizeObserver`, `IntersectionObserver`.
A change, a scroll or a new sheet asks for a frame when an observer has targets.
Nothing scrolls smoothly, so `scrollend` follows `scroll` at once.

A layout stops with the task of the script that asks. A page that is too much
work to lay out gets the answers of a page without layout and one warning.

## Style sheets

`sheets.go` loads the sheets of `style` and `link` elements and their imports,
and tells the layout which apply. The rules are those of the HTML Standard:

- A sheet needs a status of success and the type `text/css`. In quirks mode a
  sheet of the same origin may have another type.
- Scripts after a sheet that the parser found wait for it, unless its media do
  not match. So does the load event, for every sheet.
- A sheet and its imports have 10 s. Then the element gets `error`, and scripts
  go on.
- Of the sheets with a title, the set of the first applies. Alternate sheets are
  loaded and disabled. The `disabled` attribute of a link stops its load.
- `rel=preload` and `modulepreload` fetch nothing. They get `load` at once,
  because many pages turn such a link into a style sheet then.

## CSS object model

`cssom.go` has `styleSheets`, `CSSStyleSheet`, the rule types and `CSS`. The
rules are those of `engine/css/sheet`. The object for a rule is made when a
script asks for it. `insertRule` parses only its text, about 7 us, and a rule at
the end of a sheet does not make the index of the style engine start again. So
frameworks can add thousands. Any other change of a sheet reads all sheets
again at the next question about the layout.

- Equal `style` elements share the compiled rules until a script changes them.
- `adoptedStyleSheets` is an array behind a proxy, since the generator has no
  `ObservableArray`.
- Not there: `@font-feature-values`, `@position-try` and other rules that the
  engine drops, `CSSPageDescriptors` and `CSSFontFaceDescriptors` (descriptors
  can be read, not written), typed OM, and `styleSheets` of documents without a
  window. A link whose sheet failed has no `sheet`.
- URLs in a sheet resolve against the document and not the sheet.

## Images

By default images are not downloaded, since a terminal browser shows few of them and can
ask for those. An `img` with an address that the policy allows gets `load`, is
`complete`, and says that its natural size is that of its `width` and `height`
attributes, or 1 by 1. Pages that wait for images or load them late go on
that way. An `img` with a bad address gets `error`. The layout uses the
attributes and `aspect-ratio` for the size. A page that measures images without
these attributes gets wrong numbers.

With `Options.AllowHeavyResources`, the page selects a source from `picture`,
`srcset`, `sizes` and `src`. It fetches the image and reads its dimensions
in the content process. PNG, JPEG, GIF, WebP, BMP, ICO and SVG are supported.
Layout uses the natural size adjusted for pixel density. An eager image delays
the window load event. A lazy one waits for the viewport. Changing the source
cancels the previous request and rejects its pending `decode()` promises.

The page checks the header and waits for the body to finish. It can miss
damage in the pixel data. SVG uses the root dimensions and viewBox, with a
depth limit of 64 and no DTD. Source sizes support simple lengths and media
conditions. The page allows 1000 requests, six at once per process, each up to
4 MiB and ten seconds. Dimensions are limited to 65535 per side and 100 million
pixels. The page also requests up to 32 font and video resources and releases
their bodies at the headers.

## Limits

| What | Limit |
| --- | --- |
| a task | the host's `TaskLimit`. Parsing, serializing and selectors look at it too |
| events dispatched inside each other | 200 |
| `document.write` inside each other | 21 |
| a script file | 16 MiB |
| modules | 5000 |
| a style sheet | 8 MiB, 10 s with its imports |
| style sheets of a document | 1000 requests, 32 MiB |
| imports | 64 for a sheet, 8 deep |
| media query lists with listeners | 10,000 |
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

- `this` in a sloppy function of a frame is the global object itself and not its
  `WindowProxy`. The storage of windows in one process is brought in line later,
  in a task. A frame has the size of the view and not of its element. A document
  whose process ends gets no `unload` event.
- The policy for `style` attributes (`style-src-attr`) is not applied.
- No shared workers, service workers, worklets or worker animation frames.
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
- Forms: the host supplies files through `Page.SetFiles`. `tooLong` and `tooShort` are always false,
  as there is no typing that they would judge, and so is `badInput`. A GET or
  POST submission ignores `target`.
- No CSS and text modules.
- `selection.modify` does nothing.
- `IntersectionObserver` has no `scrollMargin`, `delay` or `trackVisibility`.
  `ResizeObserver` gives an SVG element no size.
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
