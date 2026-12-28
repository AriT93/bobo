# engine/wasm

The [WebAssembly JavaScript API](https://webassembly.github.io/spec/js-api/)
for scripts of [engine/js](../js/README.md). [wazero](https://wazero.io) runs
the modules. Both are plain Go, without cgo.

```go
e, _ := wasm.New(rt, wasm.Options{Loop: loop, Response: response})
rt.Do(ctx, func() error { return e.Install(realm) }) // defines WebAssembly
```

One `Engine` serves all realms of a runtime. The page and its workers share
a `Budget` for memories and tables across engines. `Options.Response` turns the
argument of the streaming functions into a content type, a status and a reader.
Fetch can supply it later. Without it those functions do not exist.

## The problem with wazero

Scripts and instances share memories, tables, globals and functions. wazero
1.12.0 has no public way to do that:

- A host module exports functions only.
- The table API looks functions up, and only by exact signature.
- A function has no identity, and a reference is a number.

There are two parts to the answer, and neither needs a fork.

**Reflection** (`native.go`). The `api.Module` of an instance is a pointer to a
struct with exported fields. Reflection may read them and may make new structs
of the same type. So for each import we build a small instance that exports
just the one object, and wazero's public import resolver returns it. The
importing instance then uses the very same memory, table or global. A memory,
table or global that a script makes comes from an instance of an empty module.
Reading function references needs `unsafe` in one function, `funcKey`.

This depends on names inside wazero. It is not a stable interface. `TestNative`
uses all of it with both of wazero's engines. Run it for every update of wazero.

**Rewriting** (`binary.go`, `rewrite.go`). We parse each module and hand wazero
a changed version:

- Each import gets a module name of its own.
- The start function is taken out. We call it when the objects are ready.
- Function entries and loops count down a counter, the fuel. At zero they ask
  whether the script has to stop.
- `ref.func` reads a table that we add. wazero's compiler allocates memory for
  each `ref.func` that runs and frees it with the instance only.
- An added element segment shows whether the ones before it fitted. wazero
  ignores those that do not.

The parser checks all indexes against the original module, so a module cannot
name what we added. wazero validates the rest.

## Stopping a module

wazero can stop modules itself with `WithCloseOnContextDone`. We do not use it.
It closes the instance for good. It checks in loops only, so `fib(42)` ran for
a second past its deadline in the compiler and for 42 in the interpreter. A
loop of 3 million rounds took 60 ms instead of 3 ms.

The fuel costs this, on an Apple M4:

| Code | wazero | with fuel |
| --- | --- | --- |
| empty loop, 3 million rounds | 1.4 ms | 2.2 ms |
| sum over memory, 3 million rounds | 2.0 ms | 5.9 ms |
| `fib(27)` | 0.93 ms | 0.95 ms |

A call from a script takes about 270 ns. In the tests modules stopped within
5 ms of the deadline. One that keeps growing a table took up to 85 ms, on amd64
under emulation. The instance stays usable.

## Ownership

| Object | Lives as long as |
| --- | --- |
| linear memory | the instance's memory object or an ArrayBuffer over it |
| instance | its wrapper, its functions, or what it exports or fills |
| imported objects and script functions | the importing instance |
| a value held as `externref` | a table or global of a live instance has its handle |

- A linear memory is a mapping outside of Go's heap. It reserves its maximum
  and never moves. The mapping goes when Go finds that nothing holds it.
- When a memory grows, the old ArrayBuffer is detached before the module or a
  script goes on. Scripts cannot detach it.
- wazero keeps function references as plain numbers that Go's collector does
  not see. Objects between which such references can move form a group, and the
  wrappers of a group die together. Groups only grow.
- An instance gets its wrapper before wazero fills an imported table with its
  functions. So these stay valid even if the instantiation fails.
- An `externref` is a number. The values are in one hidden object per engine.
  Numbers that no table or global holds are used again.
- When memory is short, both collectors run before an allocation fails.

## Hostile modules

| Limit | Value |
| --- | --- |
| module size | `MaxModule`, 64 MiB |
| functions | `MaxFunctions`, 200,000 |
| all memories and tables together | `MaxMemory`, 1 GiB |
| one memory | 32,767 pages, as a QuickJS buffer ends at 2 GiB |
| tables | 100 per module, 10,000,000 elements together |
| locals | 50,000 per function, 5,000,000 per module |
| elements in segments | 2,000,000 |
| calls inside each other through scripts | `MaxDepth`, 1000, or 100 in the interpreter |
| stacks of those calls | 128 MiB |
| work to compile | `MaxComplexity` |

A module past a limit gives a CompileError or a RangeError. Deep recursion
gives a RangeError that scripts can catch. Counts in a module are checked
against its size before anything is allocated.

`MaxComplexity` exists because the time of wazero's compiler grows with the
square of the blocks in a function. 20,000 `if` blocks in 60 KB took 9 seconds.
The script stops at its deadline. Workers pass their cancellation context
through decoding and compilation. An operation already inside the compiler can
continue until it returns. One module compiles at a time. A
module can have several such functions and thousands that are just below the
limit, so it can take minutes. `Engine.Compiling` tells how long the current work
has taken. End the process if that is too much.

### Compiler or interpreter

The default is the compiler, on amd64 and arm64. Elsewhere, and with
`Options.Interpreter`, it is the interpreter.

The compiler turns bytes from a page into native code in this process. A mistake
in its code generation can let a module read or write any memory of the process.
Neither Go nor this package would notice. The interpreter does not have this
risk, but it is many times slower. The process that runs the compiler needs a
sandbox and must hold nothing that a page may not see. A page in a strict mode
can use the interpreter.

## Gaps

Missing features:

- **Exceptions** (`Tag`, `Exception`, `JSTag`). wazero 1.12.0 has them as an
  experiment. By its source, an exception that a module keeps in a local or
  table is a Go pointer that Go's collector does not see, so it can be used
  after it is freed. Its values cannot be read from outside either. The feature
  is off.
- Shared memory and atomics. `memory.wait` could block forever.
- Tail calls, relaxed SIMD, several memories, 64-bit memories, garbage
  collected types and typed function references.
- `toFixedLengthBuffer` and `toResizableBuffer`, type reflection (`type()`,
  `WebAssembly.Function`), string builtins, promise integration and modules as
  ES modules.

Differences from the standard:

- A `memory.grow` by zero inside a module does not detach the buffer. In a
  script it does.
- wazero writes data segments before element segments. After a failed
  instantiation an imported table lacks elements that the standard would have
  written.
- The realm of an imported function's results is that of the instance.

Leaks and uncounted memory:

- A cycle through a value in an `externref` table can last as long as anything
  else uses `externref`.
- Handles made during one long call of a module are freed only after it.
- A module can grow a table by up to 80 MB before that is counted, at the end of
  the call.
- Machine code and wazero's own data do not count towards `MaxMemory`.

## Tests

`go test ./engine/wasm` runs all tests with both engines. The API tests of WPT
run with `go run ./internal/tools/conformance -path wasm/jsapi`. See
[conformance.md](../../docs/conformance.md).
`go test -fuzz FuzzModule ./engine/wasm` mutates modules, then compiles and
runs them.
