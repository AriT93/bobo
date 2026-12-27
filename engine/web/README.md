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
- No `XMLHttpRequest`, `Headers`, `Request`, `FormData`, `Blob`, `FileReader`,
  `MessageChannel`, `WebSocket`, workers, or `Intl`.
- `fetch` and `console` come from `engine/content`, which has a reduced form.
- No CSS object model but for style declarations. No CSS and text modules.
- `ResizeObserver` and `selection.modify` do nothing. `IntersectionObserver`
  answers once.
- No constraint validation, so `:valid` and `:invalid` do not follow the state.
- `slotchange` is never fired. Finding the slot of a node walks the shadow tree,
  so doing it for each insertion needs an index first.
- No scoped custom element registries. Template contents belong to the document
  and not to an inert one.
- A `charset` in a late `meta` does not restart the parser.
- The scripts of an XML document run after all of it was parsed.
- A URL imported as both JavaScript and JSON fails.
- Lines of inline scripts count from the start of the script.
- The `nonce` attribute is not hidden.
- Storage ends with the page.
- `Realm.Secure` is always true.
