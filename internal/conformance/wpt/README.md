# WPT runners

`-reftests` runs match and mismatch links from the pinned CSS layout paths in
an 800 by 600 viewport. Use `-path` to narrow it; `-reftest-out DIR` writes
failure PNGs (up to 50). The run is separate from the short conformance check.
It waits for load, pending work, `TestRendered` and `reftest-wait`, then two
animation frames before painting. Blank, unsupported and skipped pages are
counted separately from pass and fail. Reference pixels use a four-entry cache
per worker; test pages are painted once.

The conformance command uses the pinned checkouts in ../pins.go. See
[the scoreboard](../../../docs/conformance.md) for flags and results.

## Workers

The runner uses the pinned `workers/` checkout and the dedicated worker
variants of page suites. A generated page starts the worker. For `.any.js` the
worker imports the harness, the metadata scripts and the test. For
`.worker.js` the runner uses the script itself. The harness sends completion
to the page by `postMessage`. The runner gives a busy child task time to report
even on a machine running the race detector.

`-worker-tests` runs the short worker pages and DOM abort tests. Add `-pages`
for the slow worker pages and the other worker variants. Some tests need
Python handlers, multiple origins, or APIs the engine lacks.

The short run on four cores passed 579 of 612 worker cases and 39 of 39 DOM
abort cases. The remaining 33 cases cover these gaps.

| Cause | Cases |
| --- | ---: |
| Shared workers, including same-site cookies | 9 |
| Frames, other origins and multiple globals | 5 |
| Redirect handler in the test server | 4 |
| Structured clone and canvas image data | 3 |
| Performance resource timing | 3 |
| SharedArrayBuffer | 2 |
| User agent data | 2 |
| Interval timers and harness completion | 2 |
| Nested import error provenance | 1 |
| Worker animation frames | 1 |
| URL encoding from the document charset | 1 |

The broader run includes these additional failures. Counts are individual
harness cases, including a case for the harness itself. The expected files
list each one. Several failures in a file can have the same cause.

| Suite | Failures | Main gaps |
| --- | ---: | --- |
| Slow worker pages | 434 | Shared workers, module loading, server handlers and event handling |
| IndexedDB | 336 | Transaction timing, value cloning, storage and event ordering |
| HTML DOM and scripting | 146 | Script errors, event handling and document-only features |
| Fetch | 742 | Cache API, request and response semantics, redirects and server handlers |
| XHR | 102 | Timing, abort, response types and redirects |
| File API | 40 | Blob operations, object URLs and reader conversions |
| Encoding | 84 | Buffer types, including shared buffers, and encoding edge cases |
| Structured clone and messaging | 14 | Transfer, cloning and message port behavior |
| Web Crypto | 2199 | Curves, key import and export, key generation |
| WebSocket | 84 | WebSocketStream, handshake and connection behavior |
| EventSource | 11 | Event streams, parsing and redirects |
| Streams | 20 | Readable and writable stream behavior and IDL tests |
| Compression | 90 | Brotli, shared buffers and stream errors |

The worker runner uses the same exclusions as the page runner, including
draft crypto algorithms. Of the Fetch failures, 253 concern CORS, 189
requests, 156 redirects, 81 basic fetch behavior, 24 aborts, 12 bodies,
11 credentials, 9 headers, 6 responses and 1 IDL test. The slow worker
failures include 280 cases mentioning shared workers, 73 other module
and policy cases, 47 worker semantics cases, 21 interface and event cases,
5 base URL cases and 8 other cases.

## Frames

The broker suites use the command itself as the content executable. Each
test has a fresh broker and private client. The broker starts sandboxed
processes by origin and applies its usual popup rules. The runner adopts
popups and closes them when asked.

Two HTTP listeners use ephemeral loopback ports. The client's resolver
maps web-platform.test, its www, www1 and www2 subdomains, and
not-web-platform.test to loopback. The proxy callback rejects every other
host, port and scheme. The server shares the page runner's files, templates,
headers, pipe directives and testharness result format. The report script
sends JSON in console messages. It adds no product API.

At most four pages run at once, with up to eight processes per broker,
256 MiB per group and 64 MiB each for JavaScript and WebAssembly. Each
page has 30 seconds. Interrupt and termination cancel the run and close
the brokers and servers.

The windows, origin, sandboxing and iframe suites run HTTP harness pages.
For DOM, IndexedDB and messaging the source must mention frames, windows
or cross-realm use. The runner skips HTTPS, HTTP/2, testdriver, crash tests
and Python endpoints, including the dispatcher and iframe stash helpers.
Other resources are served as files.

The broad run took over three minutes on four cores. The slow groups in
frames.go include popup and navigation tests waiting for user activation,
agent clusters, lazy loading, range and observable tests, and cases waiting
for a message or load that never comes. The selected run took under two
minutes. The IndexedDB origin isolation page sometimes runs before the
body exists. Both the harness and the assertion are discounted in varies.txt.
