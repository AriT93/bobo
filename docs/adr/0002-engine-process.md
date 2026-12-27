# 0002. Processes of bobo-engine

Accepted for the engine prototype, 2026-12-26. Not yet connected to bobo's `-engine`.

## Context

The engine runs scripts from any site. wazero compiles WebAssembly from a page to native code, so a mistake in its compiler gives a page the whole process. QuickJS has loops that nothing can stop and bugs after a failed allocation. So page content needs a process that holds nothing of value and that can be killed.

bobo must work without the engine and must not grow by it.

## Decision

Three kinds of processes, two programs:

```
bobo ──pipes── bobo-engine broker ──pipes── bobo-engine content   (page 1)
                 cookies, fetch      └─pipes── bobo-engine content   (page 2)
```

- **Content process.** Runs the scripts of one page and later its DOM and frames. It is confined: no network, no files, no processes. It has two pipes, an error output and no secrets.
- **Broker.** One for each bobo. Trusted. It holds the cookies, does every request with `engine/fetch`, applies the local network rules and watches the content processes.
- **bobo.** Imports `internal/engineproc` and `engine/ipc`, which are small and need nothing of the engine. It finds `bobo-engine` on `PATH` and needs the same version of it.

The broker is not in bobo, because `engine/fetch` and what will follow (storage, CSP) are part of the engine. The price is one more process and one more hop. The broker decides everything that depends on who asks.

One process for each page, not for each site. Tabs of one site do not share one. Later, windows that can script each other must share a process. Frames of other origins are in the process of their page for now, so a page can attack its own frames.

### What crosses the boundaries

Both connections use the protocol of `engine/ipc`: frames with a length limit, JSON for messages, raw bytes with credit for bodies.

| From | To | What |
| --- | --- | --- |
| bobo | broker | open, evaluate, close a page |
| broker | bobo | results, console, the reason why a page is gone |
| broker | content | scripts, filtered responses, pings |
| content | broker | console, results, requests |

A request from a content process names a URL, a method, headers and the options of `fetch()`. It cannot name an origin, a site or an address space. There are no such fields, and an unknown field ends the process. The broker takes them from the document that it loaded itself.

### What a content process can do when an attacker controls all of it

- See and change everything in its page.
- Send any request that a script of the page could send, with the cookies that such a request gets, and read what CORS lets the page read.
- Return false results and console text to bobo, within the limits.
- Use a processor and memory up to the limit.
- Attack the kernel through about 45 system calls on Linux, or what the sandbox of macOS leaves open.
- Attack the decoder in the broker, which is why that is small, strict and fuzzed.

It cannot read `HttpOnly` cookies, other pages, files or the environment, reach the local network without a grant, or learn why a request failed.

A rule that only the content process enforces is no protection. CSP, for example, has to be checked in the broker.

## Cost

Apple M4, macOS 27, release build, 30 pages:

| | with sandbox | without |
| --- | ---: | ---: |
| `about:blank` until ready, median | 11 ms | 6 ms |
| memory of an idle page | 6.3 MB | 6.3 MB |
| after a small WebAssembly module | 7.5 MB | 7.7 MB |
| a script and its result | 33 µs | 33 µs |

The first start after a build took 0.2 s, as macOS checks a new program. This is cheap enough for one process per page and needs no pool of spare processes. Linux is not measured yet.

`bobo-engine` is 13.6 MB. bobo does not change.

With the DOM and its bindings a page starts in 13 to 20 ms with the sandbox, a small idle page takes 12 MB, and `bobo-engine` is 19.4 MB.

## No sandbox, no page

If the content process finds that it can still open files or use the network, no page starts. `-allow-no-sandbox` is for development. That is the state of Windows today. See [engine/broker](../../engine/broker/README.md) for each platform.

## Alternatives

- **Broker in bobo.** One process less, but bobo would carry the engine's network stack next to its own.
- **One content process for all pages.** Saves 6 MB for each page. A loop or a crash would take all pages along, and one page could read the others.
- **Interpreter instead of compiler for WebAssembly.** Removes the largest risk, but it is many times slower. It stays possible as a strict mode.
- **cgo or a helper in C for the sandbox.** Not needed.
