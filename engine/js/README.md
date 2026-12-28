# engine/js

A small Go API over QuickJS (`modernc.org/libquickjs`, C translated to Go). It
gives a page its JavaScript runtime, connects Go objects to scripts and runs
the event loop. It follows [ADR 0001](../../docs/adr/0001-javascript-runtime.md).

```go
r, _ := js.New(js.Options{MemoryLimit: 256 << 20})
defer r.Close()
r.Do(ctx, func() error { // scripts stop when ctx ends
	rl, _ := r.NewRealm()
	rl.Install(nodeClass)
	v, err := rl.Eval("page.js", src)
	...
	return r.Checkpoint() // promise jobs
})
```

## Threads

A runtime has no goroutine of its own. All use goes through `Do`, which gives
one caller exclusive use and returns `ErrBusy` to a second one. `Loop` is the
usual caller. These may be called from any goroutine: `Close`, `Loop.Post`,
`Begin`, `RequestRender`, `Interrupt` and `WaitSettled`. The Go garbage
collector may also drop a `Ref` at any time. That is queued until the next `Do`.

## Values

A `Value` belongs to a scope: a call of a host function, `Scope` or `Do`. The
scope owns one reference for each Value and drops it at the end. Host code never
frees anything. Every use checks that the scope is still open, so a late use is
an error and not a use after free. Numbers, booleans, null and undefined belong
to no scope.

A `Ref` keeps a value for longer. It has an owner, a wrapped Go object, or is a
root. It ends when it is released, when its owner dies or when Go drops the
`*Ref`. A Ref for the same owner and object is the same pointer, so host code
can compare listeners with `==`.

## Wrappers and garbage

`Realm.Wrap` gives the one wrapper of a Go pointer, in every realm. Properties
that a script sets on it stay for as long as the wrapper lives.

What keeps what alive:

| From | To | How |
| --- | --- | --- |
| wrapper | its Go object | strong Go pointer in the runtime's table |
| wrapper | values of Refs that the object owns | reported to the QuickJS collector by the class's mark hook |
| wrapper | wrappers that the object names in `TraceJS` | the same, added for each collection |
| wrapper | the realm it was made in | hidden function of the realm |
| host | a wrapper and all it reaches | `Pin` until `Unpin` |
| Go pointer elsewhere | nothing | |

The table and the Go heap are not roots. A wrapper holds a reference to itself,
so counting references never frees it. Only a collection does, when neither a
script nor a pinned object reaches it.

Edges between Go objects are not stored. Before a collection the runtime asks
each wrapped object that implements `Tracer`:

- `Group(key)`: the members of a group live and die together. A DOM node gives
  the root of its tree. Then a script that holds one node keeps the properties
  of all of them, and moving a subtree needs no bookkeeping.
- `Keep(target)`: a one-way edge to a wrapped object or to a group. A live
  collection keeps the tree it shows.

The runtime turns each group into a ring of counted references and each `Keep`
into one. The mark hook reports them, QuickJS collects as usual, and the
references are taken away again. The cost is one call per wrapped object,
whatever the size of the tree.

So a detached tree whose listeners close over its nodes is garbage once no
script holds it: group ring, listener edges and closures are all visible to one
collector. The nodes' Go memory goes when the Go collector finds that the table
no longer has them.

Rules for host objects:

- Pin what is alive for reasons that neither a script nor the tree shows: the
  document, a running request. Without a pin the wrapper, its extra properties
  and the object's Refs go away, although Go still has the object. `Wrap` then
  makes a new wrapper.
- `TraceJS` must report every edge, also through Go objects without a wrapper.
  `Trace` is an alias of an interface, so a DOM can implement it without
  importing this package.
  It must not change anything or use the runtime.
- Never hold a `Value` or a root Ref in an object that a script can reach. Use
  a Ref with that object as owner. Give values that a host function needs to
  `NewFunction` as `keep`.

This departs from the spike in ADR 0001 in two ways. The spike pinned each child
that was appended, which keeps detached subtrees alive. Here only roots are
pinned. The spike let QuickJS start collections. Here the runtime does, since it
must add the edges first. The C allocator callback notices that the heap has
grown and makes the engine poll at its next call or loop, where it is safe.

## Memory of the host

`NewArrayBuffer` and `Bytes` copy. `NewExternalBuffer` makes an ArrayBuffer over
memory that the host owns, such as the linear memory of a WebAssembly instance.

- The runtime holds the `keep` value of the buffer until it is detached or
  collected or the runtime closes. The host must not unmap the memory while
  anything holds `keep`, or its scripts use freed memory.
- The host ends the use with `DetachExternalBuffer`, for example before the
  memory moves. Views have length zero after that.
- Scripts cannot detach such a buffer: `transfer` throws a TypeError, as the
  detach key of the ECMAScript Standard asks for. The realm's own
  `transfer` methods are host functions for this reason.
- The memory must not be in Go's heap. The translated engine turns integers into
  pointers, which the checks of `go build -race` do not allow for Go memory.

`Realm.SetCached` stores a value for as long as the realm lives. A package keeps
the constructors that it made for a realm there. `Options.StressGC` collects at
every poll, for tests of packages that wrap objects.

`NewFunctionFor` attaches a Go value to a function, and `FunctionData` reads it.
`Contain` is for host functions that call scripts through foreign code that
recovers panics. It keeps such code from hiding a failure of the engine.

## Realms

`NewRealm` makes a global environment. `SetGlobal` makes its global object the
wrapper of a Go object, such as a window. After `Release` a realm lives as long
as a script holds any function or wrapper from it. Host code can ask `Alive`.

`SetOuter` and `Direct` make an object of the host's choice, such as a proxy, stand
for the global object of one realm after another. That is what a WindowProxy needs.
Scripts of such a realm get it as `this` at the top and wherever a host function
returns the window. `Runtime.Caller` tells the realm of the script that called, as
for the source of a message.

## Errors

A Go error returned from a host function is thrown. `Error` gives the native
error types. An error with `ThrowJS` picks its own value. Other errors become a
plain `Error` with their text, so do not return secrets. A caught exception is
an `*Exception` with name, message and stack, read without running a getter or
a proxy trap. Returned again in the same scope, it throws the same value.

A panic of a host function becomes an error in the script and is given to
`OnPanic`. A panic in the engine itself makes the runtime unusable: `Do` returns
`ErrBroken` and only `Close` works.

An interrupt cannot be caught by scripts. It also stops them if a host function
between two scripts drops the error.

## Memory

Each runtime has its own C heap. `Close` drops that heap whole and runs no
engine code, so nothing leaks after an interrupt, an out-of-memory error or a
damaged heap. `Close` during `Do`, also from a host function, takes effect when
`Do` returns. The limit covers the JavaScript heap only.
When more than half of it is in use after a collection, the runtime also runs a
Go collection to find Refs that nothing uses. An allocation that does not fit
fails at once, even if garbage could make room, since the engine cannot collect
in the middle of an operation. Go objects, timers
beyond their count and module sources need limits of their own.

`Budget` counts live allocations of several runtimes against one limit. The
allocator releases its charge on free or when a runtime discards its heap.
The worker compares its own limit as well. `LoopOptions.Parent` lets a page
wait for its workers' pending work without running their tasks.

## Hostile scripts

Host code uses the original `Promise.prototype.then`, error prototypes and
`Symbol`, saved when the realm was made. A receiver is checked by the wrapper's
class, which scripts cannot forge. Wrappers have no hidden properties.

Upstream leaves a freed context in its lists if memory runs out in
`JS_NewContext`. `NewRealm` works around it by lifting the limit for a moment.

## Event loop

`Loop` runs tasks in order of arrival, with `Prefer` for sources that go first.
After each task and each callback there is a microtask checkpoint. Then
unhandled rejections go to `OnRejection`. Timers follow the nesting clamp of
the HTML Standard. `Render` runs at most once per frame if asked for.
`TaskLimit` interrupts a runaway script. `WaitSettled` tells when the page is
idle. `ManualClock` drives timers in tests. Callbacks that Go calls itself
should be followed by `Runtime.Checkpoint`, which does nothing while a script is
on the stack.

## Limits on scripts

- **Stack.** The engine bounds its own frames. Host functions that call each
  other take none, so `invoke` stops at 2,000 of them inside each other. Both
  throw the same `InternalError: stack overflow`, which scripts can catch.
  `TestDepth` measures the Go stack for 25 kinds of recursion. The worst takes
  about 8 KB for each level and 10 MB in all. A host function may use up to
  400 KB of stack itself before 2,000 levels reach the 1 GB where Go ends the
  process. Goroutine stacks are Go's own, so this holds on Windows too.
- **Memory.** `MemoryLimit` counts all blocks of the engine. Scripts get an
  `InternalError: out of memory`. The engine has bugs after a failed allocation,
  for example in the class parser. `Do` turns the memory fault into a panic and
  returns `ErrBroken`, so the page is lost but not the process.
- **Time.** When the context of `Do` ends, scripts stop at the next function
  call or loop jump. The built-in functions under Gaps loop without either.
  Failing their next allocation would stop some, but then every timeout could hit
  the bugs above. So call `Overdue` from another goroutine to see them. It tells
  how long ago the running `Do` had to stop. If that passes a few seconds, end
  the process: nothing else stops the goroutine.

## Gaps

- These loop inside the engine and cannot be interrupted if the length is huge
  (`new Array(2 ** 32 - 1)`, or any object with a large `length`) and the
  elements are holes or cheap to read:
  - `Array.prototype`: `indexOf`, `lastIndexOf`, `includes`, `join`,
    `toString`, `toLocaleString`, `reverse`, `copyWithin`, `concat`, `slice`,
    `splice`, `shift`, `unshift`, `sort`, `flat`, and over holes also `forEach`,
    `map`, `some`, `reduce` and the others that skip holes;
  - `String.raw`, and `drop` of an array iterator;
  - spread, `Array.from`, `JSON.stringify` and `toArray` of an array iterator,
    but these end at the memory limit;
  - the parser, on many megabytes of source;
  - `indexOf`, `fill`, `sort` and the like of typed arrays, one call at a time.
    They are bounded by the size of the array, but a loop that calls them asks
    for an interrupt only once in many calls.
- `**` on BigInts leaks up to 128 KB in the engine when the result is too large.
  The memory limit counts it and `Close` frees it.
- No Intl and no Temporal, as in QuickJS.
- A WeakMap value that refers to its own key keeps the entry alive as long as
  the map. This is a limit of QuickJS.
- Module loading is synchronous. The loader may block, which stops the loop.
  `CompileModule` lists the imports of a module, so that a host can load them in
  advance. The module map uses the URL without the type attribute.
- Scripts have no line offset, so inline scripts report lines from 1.
- A global object cannot have indexed or named properties itself (an object in its
  prototype chain can, with `WritableNames`).
- In a realm with an outer object, `this` in a sloppy function called without a
  receiver is the global object itself, and also at the top of a script after
  `ForbidEval`. It is not `===` to `window` then.
- With `OverrideBuiltins` an own property that was defined before the name
  existed still wins.
- `SharedArrayBuffer` exists. A host that is not cross-origin isolated should
  delete it.
- A host function called by a script of another realm runs in its own realm.
- 64-bit platforms only.
