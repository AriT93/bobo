# WPT runners

The conformance command uses the pinned checkouts in ../pins.go. See
[the scoreboard](../../../docs/conformance.md) for flags and results.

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
