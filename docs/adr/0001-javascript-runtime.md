# 0001. JavaScript runtime for bobo-engine

Accepted for the engine prototype, 2026-12-26.

## Context and decision

A daily-use terminal browser needs a JavaScript runtime that can keep a DOM wrapper alive across visits from Go and collect cycles involving event listeners. The engine process must support pure Go releases. A page can execute arbitrary code, so the engine also needs a way to stop scripts and bound allocations.

Use **modernc.org/libquickjs** for the prototype. Both candidates passed the lifetime probes. QuickJS also loaded an ES module with top-level await, stopped a large allocation and ran the DOM loop faster. Its native class hooks let us express the listener edge directly to the collector.

Goja offers a simpler Go object model, lower startup cost and lower idle RSS. Its collector handled the tested cycles naturally. It lacks a per-runtime heap cap and the module support needed here. C QuickJS was a speed reference. It would require cgo in the release build.

## Wrapper lifetime

The spike in `spike/js` (branch `220-js-spike`) uses a Go tree with integer node IDs. JavaScript class bodies call host functions for accessors and methods. A live collection looks up the current children by index or name. QuickJS uses a native exotic property callback and goja uses a Proxy. Both return the same wrapper for a given attached node.

Appending a child pins its wrapper in a Go map. QuickJS holds a duplicated value and marks the listener array from the native class. The finalizer releases that array and removes the node. Goja keeps the listener array on the wrapper and queues node IDs for removal with Go cleanup callbacks. The cleanup captures bookkeeping only.

Each run created a document and one attached element. A local variable set an expando on the element and went out of scope. After each batch of 100,000 temporary elements, the test collected and read the expando through the live collection. It then created 10,000 detached elements with listeners closing over their own element. The test allowed up to 20 collection attempts for asynchronous cleanup.

| Engine | Short-lived freed | Cycles freed | Early frees observed | Freed after close |
| --- | ---: | ---: | ---: | ---: |
| QuickJS | 1,000,000 | 10,000 | 0 | 1,010,002 |
| Goja | 1,000,000 | 10,000 | 0 | 1,010,002 |

An earlier goja run retained one temporary wrapper until the next evaluation. The loop returned its last object as the script completion value. Ending the script with a scalar removed that retention. Both engines released every wrapper at teardown.

Process RSS and Go live heap in MiB from one run, sampled after collection. The footprint test ran first in the same process. QuickJS allocations through libc largely fall outside Go heap accounting. RSS includes allocator reuse and both engines.

| Point | QuickJS heap | QuickJS RSS | Goja heap | Goja RSS |
| --- | ---: | ---: | ---: | ---: |
| Start | 3.49 | 42.93 | 0.86 | 40.28 |
| 500,000 | 3.91 | 42.61 | 1.35 | 28.57 |
| 1,000,000 | 1.26 | 42.52 | 1.43 | 28.72 |
| After cycles | 1.74 | 42.54 | 1.22 | 29.05 |
| After close | — | 42.54 | — | 26.86 |

The counts show no surviving wrappers in this workload. The tree has no removal or reparenting and pins every appended child until close. A detached subtree with pinned descendants could retain its ancestors through closures. The tests cover JS cycles through a host wrapper, with Go node records holding IDs only. They leave mixed ownership across independently rooted Go objects open.

## Limits and language

Both runtimes interrupted an infinite loop with a deadline and an external interrupt. Both returned errors for deep recursion and a throwing getter. A panicking host callback became a catchable JS exception. A race-detector run exercised 32 parallel runtimes per engine with 100 listener cycles each. Each runtime had one owner.

QuickJS rejected a 64 MiB ArrayBuffer under an 8 MiB limit. Goja reported the limit as unsupported, so the test skipped the allocation there. The QuickJS limit covers engine allocations. Go DOM storage, host work and external buffers need separate budgets. A process limit remains important for both engines.

| Probe | QuickJS | Goja |
| --- | --- | --- |
| ES module, loader and top-level await | Passed | Unsupported |
| Promise continuation | Passed | Passed |
| Async generator | Passed | Syntax error |
| Public and private class fields | Passed | Passed |
| RegExp lookbehind and named group | Passed | Passed |
| WeakRef | Constructor present | Undefined |
| Proxy and BigInt | Passed | Passed |
| Intl and Temporal | Undefined | Undefined |

These are individual probes. Module resolution, rejection tracking, browser task ordering and full language compatibility need broader coverage. QuickJS drains pending jobs explicitly. Goja drains them on return from evaluation.

## Speed and footprint

Linux amd64, Ryzen 5 3550H, Go 1.27.5. The nested module pins libquickjs 0.16.0 and goja aa887c09d6ec. The C reference used QuickJS 2025-09-13 built with GCC at O2. Mean milliseconds per operation over 20 iterations. Each script ran once in a fresh runtime, timing parse and evaluation. Startup includes DOM setup and close. The C reference timed evaluation only and had no DOM.

| Workload | libquickjs | Goja | C QuickJS |
| --- | ---: | ---: | ---: |
| Startup | 0.81 | 0.24 | — |
| Sum 100,000 integers | 8.44 | 26.51 | 5.77 |
| Sort 10,000 numbers | 14.86 | 59.97 | 5.27 |
| 10,000 RegExp tests | 12.73 | 57.65 | 13.87 |
| 10,000 indexed DOM reads and a named lookup | 8.97 | 64.11 | — |
| jQuery 3.7.1, 87,533 bytes | 27.98 | 142.04 | 17.42 |
| Lodash 4.17.21, 73,015 bytes | 29.69 | 53.75 | 18.12 |

The bundles ran in a CommonJS wrapper. jQuery returned its factory because the tiny DOM lacks the browser APIs it expects. Lodash initialized its exports. The measurements include no application workload. Results varied between runs and the reference ran separately. The DOM loop measures these particular bindings, including string conversions and Proxy overhead.

Holding 100 idle runtimes with the DOM installed increased RSS by about 221 KiB per QuickJS instance and 49 KiB per goja instance. Go heap deltas were about 3 and 27 KiB respectively. These estimates depend on allocator state and run order. We have no arm64 timings or real page traces.

## Consequences and review

Keep the translated ABI, callback addresses and value ownership inside the adapter. The spike uses 64-bit value layouts and a runtime registry. A race build caught a class definition passed through a Go stack address. Allocating it in libc TLS storage fixed that failure. Review the callback ABI and teardown order on both target architectures before shipping.

Give attached nodes explicit roots and release them when ownership ends. Test removal, document replacement, listener removal, detached subtrees and repeated navigation under memory pressure. The prototype exposes internal hooks to scripts and assumes trusted callers. Production bindings need private state, receiver checks and failure handling for allocation and conversion.

For Wasm, a wazero memory read can provide a byte slice for goja's ArrayBuffer. The QuickJS spike copies bytes. A shared view would require an external buffer with a lifetime tied to the Wasm instance and a safe backing address for the translated runtime. Memory growth can invalidate views. Start with copies and validate ownership, growth, detachment and synchronization before sharing. This path was untested.

Revisit the choice if real pages retain wrappers after navigation, the translated ABI proves fragile, or idle memory and startup dominate on arm64. Goja becomes more attractive if it gains module support and we can enforce isolation at the process boundary.

## Reproduction

The spike is kept on the branch `220-js-spike` (commit 9a3d6ad), not on main. Check it out and run from `spike/js` with Go 1.27.5. The downloaded files are local fixtures. Missing bundles skip their benchmarks.

```sh
curl -fLsS -o jquery.js https://code.jquery.com/jquery-3.7.1.min.js
curl -fLsS -o lodash.js https://cdn.jsdelivr.net/npm/lodash@4.17.21/lodash.min.js
GOTOOLCHAIN=go1.27.5 go test -v -run 'TestFeatures|TestFootprint|TestGC' -bench BenchmarkVM -benchtime=20x -count=1
GOTOOLCHAIN=go1.27.5 go test -race -run 'TestParallel|TestModule|TestRuntime' -count=1
curl -fLsS -o quickjs.tar.xz https://bellard.org/quickjs/quickjs-2025-09-13-2.tar.xz
tar -xf quickjs.tar.xz
make -C quickjs-2025-09-13 -j4 libquickjs.a
GOTOOLCHAIN=go1.27.5 go test -tags reference -bench BenchmarkReference -benchtime=20x -run '^$'
```
