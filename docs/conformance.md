# Conformance scoreboard

Pinned upstream test suites run against the engine parts bobo uses or may use.
The committed baseline records how many tests pass. A check fails when that
number drops, and also when it rises until the gain is recorded. So it can only
go up.

| Suite | Tests | Against | CI |
|---|---|---|---|
| `wpt-tree-construction` | WPT `html/syntax/parsing/resources/*.dat` | `engine/html`, `golang.org/x/net/html` | every push |
| `wpt-url-parse`, `-setters`, `-toascii` | WPT `url/resources/*.json` | `engine/url` | every push |
| `wpt-encoding-labels`, `-index`, `-chars`, `-cases` | the data in WPT `encoding/` | `engine/encoding`, `engine/url` | every push |
| `wpt-wasm-jsapi` | WPT `wasm/jsapi/**/*.any.js` | `engine/wasm` | every push |
| `wpt-css-grid`, `wpt-css-flexbox`, `-tables`, `-sizing`, `wpt-css2-*` | the WPT CSS tests that call `checkLayout` | `engine/layout` | every push |
| `wpt-css-cssom`, `wpt-css-cssom-view`, `wpt-*-observer` | the WPT directories of these names | `engine/web` | with `-pages` |
| `wpt-innertext` | WPT `the-innertext-and-outertext-properties/` | `engine/layout` | every push |
| `wpt-acid3` | WPT `acid/acid3` | `engine/broker` | every push |
| `wpt-*/engine-broker` | WPT frames, windows, origins, sandboxing, messaging, IndexedDB and DOM | `engine/broker` | every push |
| `wpt-IndexedDB` | WPT `IndexedDB/` | `engine/web` | every push |
| `wpt-webstorage` | WPT `webstorage/` | `engine/web` | every push |
| `wpt-dom-*`, `wpt-html-*` | WPT `dom/`, `html/dom`, `html/syntax`, `html/semantics/scripting-1` | `engine/web` | every push, but for the slow ones |
| `wpt-fetch-api-*`, `wpt-xhr-*` and others | the directories of the web APIs, see below | `engine/web` | every push, but for the slow ones |
| `test262`, `test262-core` | test262 `test/` | QuickJS (`modernc.org/libquickjs`) | path filtered or manual |

`test262-core` is `test262` without intl402 and Temporal.

The code is in `internal/conformance`. Nothing in it is part of a release.

## Run

```sh
go run ./internal/tools/conformance            # WPT suites
cd internal/conformance/quickjs && go run -mod=mod .   # test262
```

The first run fetches the pinned commits with a shallow, sparse `git fetch`.
They go to `bobo-conformance` in the user cache directory, or to
`$CONFORMANCE_CACHE`. The commit is verified, and a modified checkout is
rejected.

Both commands take these flags:

| Flag | Effect |
|---|---|
| `-check` | fail if the results differ from the baseline |
| `-update` | write the results to the baseline |
| `-v` | print each failure and why |
| `-path SUBSTRING` | only matching test files or IDs (repeatable) |
| `-feature NAME` | only test262 tests with the feature (repeatable) |
| `-skip-feature NAME` | leave out test262 tests with the feature (repeatable) |
| `-indexeddb` | WPT command: only the IndexedDB pages |
| `-webstorage` | WPT command: only the Web Storage pages |
| `-frames` | WPT command, only the broker suites |
| `-worker-tests` | WPT dedicated workers, with slow suites when combined with `-pages` |
| `-pages` | WPT command: only the tests that load as a page, with the slow ones |
| `-workers N` | parallel test262 tests (default: CPU count) |
| `-timeout D` | limit for one test262 test (default: 30s) |

A filtered run only reports. It cannot check or update.
The WPT command also takes `-url-adapter NAME`.

## Page corpus

`internal/corpus` keeps original pages and snapshots captured from Chrome.
The test loads the saved DOM through the bobo engine and compares the serialized
DOM, reader text and page text. For the DOM comparison it parses both captures
with `x/net/html`, removes doctypes and executable script elements, and compares
JSON-LD scripts as data. Bobo's handoff keeps the doctype and removes executable
scripts and event-handler attributes; it preserves scripts whose trimmed,
case-insensitive `type` is `application/ld+json`. Chrome's
`documentElement.outerHTML` omits the doctype and retains scripts. The snapshots
keep Chrome's original output. A unit test checks that an attribute, missing
element or text change remains visible after normalization. The comparison does
not need Chrome. Refresh snapshots with:

```sh
GOTOOLCHAIN=go1.27.5 go test ./internal/corpus -run TestCorpus -update
```

For private pages, set `BOBO_CORPUS` to a directory of `.html` files. The test
loads each file locally and expects a matching `<file>.html.json` snapshot next
to it. Run the same `-update` command with `BOBO_CORPUS=/path/to/pages` to create
those private snapshots. They remain outside the repository. Keep saved pages private when their contents
belong to another publisher.

## Baseline

`internal/conformance/baseline.json` holds suite, commit, passed and total.
`internal/conformance/expected/` lists the tests that fail, one per line.

`-check` fails when:

- a pass count drops,
- a total or a pinned commit differs from the baseline,
- a test fails that is not on the list, which catches a regression that new
  passes would hide in the count, or
- a test on the list passes. The gain has to be recorded before it counts.

For an improvement, the message gives the command to run. Commit what it
writes. After any update, read the diff of `expected/`: an added line is a test
that stopped passing.

Tests in `internal/conformance/varies.txt` give different results on different
platforms. They always count as failing, so the baseline is the same
everywhere. Add one only with the reason.

## Encoding tests

The WPT encoding tests run in a browser. These suites read their data instead,
without JavaScript: the label table, the index files, the generated character
pages, and the inputs and expected outputs that the scripts write out. Tests
that compute their expectations in script are left out. The checkout is
separate from the other WPT directories, as `wpt-encoding-<commit>`.

## WebAssembly tests

These tests are scripts. They run on `engine/js` with a small `testharness.js`
of our own and without a browser. Each file gets its own runtime. The first case
of a file says whether its scripts ran at all. Left out are the tests in HTML
files, `esm-integration` and `idlharness`. Tests of proposals that the engine
lacks are part of the total. The checkout is `wpt-wasm-<commit>`.

## Layout tests

These run `engine/layout` without script or a browser, in a viewport of 800 by
600. A CSS test that calls `checkLayout` states its expectations in `data-*`
attributes, which Go reads. Each asserted element is one test. A file with any
other script is left out, and so are reference tests. Text is measured like the
Ahem font, with glyphs of 1em. The `innerText` suite runs the cases that
`getter-tests.js` passes to `testText` and `testTextInSVG` as literals. The
checkout is `wpt-layout-<commit>`.

The grid suite includes subgrid and vertical writing modes. It skips the
experimental grid lanes (masonry) directory.
The grid definition and parsing scripts run with `-pages` in the CSSOM checkout.

## Tests that load as a page

These are the HTML, XML, `.window.js` and `.any.js` files that use
`testharness.js`. Each gets a page of `engine/web` in this process with a server
in memory, and WPT's own `testharness.js`. The first case of a file says whether
the harness was content.

`-pages` runs only these, with the slow directories: `dom/events`, `html/dom`,
`html/semantics/scripting-1`, `html/semantics/embedded-content/the-img-element`,
`css/cssom`, `css/cssom-view`, `resize-observer`,
`intersection-observer`, `xhr`, `encoding`, `webmessaging`, `WebCryptoAPI`,
`html/semantics/forms`, `websockets` and `eventsource`. Run `-pages -check` after
a change to the engine. The test262 workflow also runs it in a separate
job on changes to the conformance files or workflow, and on manual runs.
The full page run takes about 17 to 20 minutes on eight cores here.

The directories of the web APIs (`fetch/api`, `xhr`, `FileAPI`, `encoding`,
`structured-clone`, `webmessaging`, `WebCryptoAPI`, `html/semantics/forms`,
`websockets` and `eventsource`) are in the checkout
`wpt-apis-<commit>`. Their tests use the `fetch` of the engine against small Go
versions of the most used Python handlers in `wpt/apis.go`, and a WebSocket
that echoes. That runs the API and not the rules of requests, which are tested in
`engine/fetch` and `engine/broker`. Left out are the legacy multi-byte encoding
tests and the Web Crypto algorithms that are drafts.

- A test that waits for something that cannot come any more is told so at once.
- Files for Python do not run, and `pipe` has `header`, `status` and `trickle`.
- There are no frames and no `testdriver`. Pages have a layout of 800 by 600. DOM files selected for the broker suite by the source rule below do not run here.
  When a file stops early for that, the subtests it did not reach are not in the
  total.
- Left out are `NodeList-static-length-getter-tampered`, which makes 50 million
  steps, reference tests and crash tests.

The checkout is `wpt-dom-<commit>`, about 60 MB, and `wpt-cssom-<commit>` for the
last four.

## Frames through the broker

Run `go run ./internal/tools/conformance -frames -check`. The default check
includes these suites. The checkout is `wpt-frames-http-<commit>`. See
[the runner](../internal/conformance/wpt/README.md) for selection and limits.

The DOM source rule below assigns frame-using files from `dom/` only to
`wpt-dom/engine-broker`. The baseline totals above describe the prior frame
selection; the DOM section below gives the new measured counts.

### DOM file ownership and counts

The ownership rule is the `frameUse` expression in `frames.go`: a runnable
test file under `dom/` whose source mentions an iframe, cross-realm behavior,
`window.open`, `contentWindow`, `contentDocument` or a `frame` element belongs
to `wpt-dom/engine-broker`. It is removed from its `engine-web` page suite.
Files the broker cannot serve (HTTPS, HTTP/2, Python handlers, testdriver and
crash tests) are outside the rule and remain subject to the existing selection.
The decision follows source and runner capability, not test results. The 95
files listed below are counted once, in the broker suite.

| Page suite | Cases before | Cases after |
|---|---:|---:|
| `dom/abort` | 43 | 39 |
| `dom/collections` | 72 | 72 |
| `dom/events` | 1,081 | 1,013 |
| `dom/lists` | 194 | 18 |
| `dom/nodes` | 11,510 | 9,607 |
| `dom/ranges` | 44,778 | 40,580 |
| `dom/traversal` | 1,628 | 1,617 |
| **Page suite total** | **59,306** | **52,946** |
| `wpt-dom/engine-broker` | 4,759 | 9,039 |
| **All DOM suites** | **64,065** | **61,985** |

The 95 files in the inventory remain represented after the move: each is
eligible in exactly one suite. Some were eligible in both suites before the
change, and files such as Observable tests were only in the broker selection.
Case totals reflect the harness cases each runner reaches in its browsing
context. When a file stops early, the frame runner counts its harness result.

Broker-owned files (all other `dom/` files stay in their existing suite):

```text
dom/abort/abort-signal-timeout.html
dom/abort/reason-constructor.html
dom/events/Event-dispatch-throwing-multiple-globals.html
dom/events/Event-timestamp-cross-realm-getter.html
dom/events/EventListener-addEventListener.sub.window.js
dom/events/EventListener-handleEvent-cross-realm.html
dom/events/EventListener-incumbent-global-1.sub.html
dom/events/EventListener-incumbent-global-2.sub.html
dom/events/event-global-extra.window.js
dom/events/event-global-is-still-set-when-coercing-beforeunload-result.html
dom/events/event-global-is-still-set-when-reporting-exception-onerror.html
dom/events/event-listener-not-fully-active-adopted-node.html
dom/events/event-listener-not-fully-active-callback.html
dom/events/event-listener-not-fully-active-navigated.html
dom/events/event-listener-not-fully-active-target.html
dom/events/scrolling/save-iframe-scroll-offset-when-display-none.html
dom/events/scrolling/scroll-event-fired-to-iframe.html
dom/lists/DOMTokenList-coverage-for-attributes.html
dom/nodes/DOMImplementation-createDocument-no-browsing-context.html
dom/nodes/DOMImplementation-createHTMLDocument-with-saved-implementation.html
dom/nodes/Document-base-url-not-live.window.js
dom/nodes/Document-characterSet-normalization-1.html
dom/nodes/Document-characterSet-normalization-2.html
dom/nodes/Document-cloneNode-about-base-url-relative.window.js
dom/nodes/Document-cloneNode-about-base-url.window.js
dom/nodes/Document-cloneNode-base-url.window.js
dom/nodes/Document-cloneNode-srcdoc-base-url.window.js
dom/nodes/Document-contentType/contentType/contenttype_bmp.html
dom/nodes/Document-contentType/contentType/contenttype_css.html
dom/nodes/Document-contentType/contentType/contenttype_datauri_02.html
dom/nodes/Document-contentType/contentType/contenttype_gif.html
dom/nodes/Document-contentType/contentType/contenttype_html.html
dom/nodes/Document-contentType/contentType/contenttype_javascripturi.html
dom/nodes/Document-contentType/contentType/contenttype_jpg.html
dom/nodes/Document-contentType/contentType/contenttype_png.html
dom/nodes/Document-contentType/contentType/contenttype_txt.html
dom/nodes/Document-contentType/contentType/contenttype_xml.html
dom/nodes/Document-createElement.html
dom/nodes/Document-createElementNS.html
dom/nodes/Element-getElementsByTagName-change-document-HTMLNess.html
dom/nodes/Element-matches.html
dom/nodes/Element-webkitMatchesSelector.html
dom/nodes/MutationObserver-cross-realm-callback-report-exception.html
dom/nodes/Node-appendChild.html
dom/nodes/Node-cloneNode.html
dom/nodes/Node-isConnected.html
dom/nodes/Node-isEqualNode-xhtml.xhtml
dom/nodes/Node-parentNode.html
dom/nodes/Node-removeChild.html
dom/nodes/ParentNode-querySelector-All.html
dom/nodes/attach-shadow-realm-after-adoption.html
dom/nodes/attr-identity-preserved-across-gc.html
dom/nodes/attr-realm-preserved-across-adoption-cases.html
dom/nodes/attr-realm-preserved-across-adoption.html
dom/nodes/attributes.html
dom/nodes/create-element-realm-after-adoption.html
dom/nodes/getElementsByClassName-30.htm
dom/nodes/getElementsByClassName-31.htm
dom/nodes/insertion-removing-steps/Node-appendChild-script-and-iframe.html
dom/nodes/insertion-removing-steps/frame-post-connection-steps.html
dom/nodes/insertion-removing-steps/insertion-removing-steps-iframe.window.js
dom/nodes/moveBefore/Node-moveBefore.html
dom/nodes/moveBefore/css-transition-cross-document.html
dom/nodes/moveBefore/iframe-document-preserve.window.js
dom/nodes/moveBefore/moveBefore-into-disconnecting-subtree-iframe.tentative.html
dom/nodes/moveBefore/moveBefore-shadow-root.html
dom/nodes/moveBefore/moveBefore-source-in-picture.html
dom/nodes/moveBefore/throws-exception.html
dom/nodes/namespaced-attribute-mutations.html
dom/nodes/node-creation-realm.html
dom/nodes/node-realm-adoption-after-frame-removal.html
dom/nodes/node-realm-mixed-across-adoption.html
dom/nodes/node-realm-preserved-across-adoption.html
dom/nodes/node-realm-preserved-across-frameless-adoption.html
dom/nodes/node-realm-preserved-across-gc.html
dom/nodes/query-target-in-load-event.html
dom/nodes/remove-and-adopt-thcrash.html
dom/observable/tentative/observable-constructor.window.js
dom/observable/tentative/observable-event-target-incumbent.html
dom/observable/tentative/observable-event-target-window-realm.window.js
dom/observable/tentative/observable-forEach.window.js
dom/observable/tentative/observable-from-iterable-abort-incumbent.html
dom/observable/tentative/observable-from.window.js
dom/observable/tentative/observable-map.window.js
dom/observable/tentative/observable-takeUntil.window.js
dom/ranges/Range-cloneContents.html
dom/ranges/Range-deleteContents.html
dom/ranges/Range-extractContents-dynamic-end.html
dom/ranges/Range-extractContents.html
dom/ranges/Range-insertNode.html
dom/ranges/Range-surroundContents.html
dom/ranges/tentative/OpaqueRange-offset.html
dom/traversal/TreeWalker-acceptNode-filter-cross-realm-null-browsing-context.html
dom/traversal/TreeWalker-acceptNode-filter-cross-realm.html
dom/traversal/TreeWalker-realm.html
```

The new DOM broker run has 324 failures: 187 in `Range-insertNode.html` for
cross-document insertion and resulting tree/range positions, and 11 in
`OpaqueRange-offset.html` because `createValueRange` is missing on inputs and
textareas. The other 126 are 66 DOM node cases (realm preservation across
adoption, cross-origin frame access, `moveBefore`, content types and related
node behavior), 34 event dispatch/global and listener lifecycle cases, 17
Observable API or event-target cases, 6 TreeWalker cross-realm filter cases,
2 DOMTokenList cases and 1 AbortSignal timeout case. These are current
failures, not suite-selection failures.

## Acid3

The default check serves `acid/acid3/test.html` from the pinned WPT checkout
through the same broker and loopback server. The page runs its own array and
reports each result to its parent. The runner requires all 100 messages in
order, numbered 00 through 99. It counts the result of each test, ignoring
the page's animation speed and rendering. The resource checks retry in the
page until the files load. The checkout is `wpt-acid-<commit>`.

| Test | Cause |
| --- | --- |
| 46 | The iframe's media queries use the outer viewport instead of its changing size. |
| 69 | The SVG object never fires load, so the group of seven loads never completes. |
| 74, 79 | An object containing SVG has no contentDocument. |
| 75 | The SVGRectElement interface is missing. |
| 77 | SVG text lacks getNumberOfChars(). |

## Counting

A test262 file is one test. It passes only if it passes in every mode it must
run in: sloppy and strict, or one of them when its flags say so. Negative tests
must fail in the stated phase with the stated error type. A timeout or an
engine panic is a failure.

The QuickJS adapter follows
[ADR 0001](adr/0001-javascript-runtime.md). Each test gets its own runtime with
a 256 MiB memory limit and the runner's time limit. It has ES and JSON modules
and the `$262` host object, including agents. No test is skipped.

The URL suites compare the properties each test lists, including
`searchParams`.

Each `.dat` test runs with scripting enabled unless it says `#script-off`.
`engine-html` must also give the same tree when the input arrives one byte at a
time. The `scripted_` files need their scripts run: for `engine-html` the runner
carries out the few DOM calls they make, and x/net/html runs none.

## Update a pinned commit

1. Change the commit in `internal/conformance/pins.go`.
2. Run both commands with `-update`.
3. Commit the pins, the baseline and the expected lists together.

## Add a URL parser

Add a file to `internal/conformance/wpt` that implements `URLParser`, and
`URLSetter` if it has setters. Register it from `init`:

```go
func init() { registerURL("name", parser{}) }
```

Run with `-update` to add its entries. `whatwg.go` is an example.

## Add a JavaScript engine

Implement `conformance.JSEngine` and write a `main` that calls
`conformance.RunTest262`, as `internal/conformance/quickjs` does. Give an engine
with its own dependencies its own module, so they stay out of bobo's `go.mod`.
Return `conformance.ErrUnsupported` for missing features, and `*JSError` for
errors thrown by the code under test. Add a CI step for it.

## Add a suite

1. Pin its repository in `pins.go`.
2. Return a `conformance.Report` from it, with a suite name of the form
   `suite/implementation` and a single-line ID per test.
3. Call it from a command that uses `conformance.Main`.
4. Test the runner with small hand-written fixtures. Do not commit suite files.

## WebDriver

These commands are untested. Use a full WPT checkout with its hosts
configured and wptrunner installed. The Ladybird adapter starts a
standalone WebDriver executable with `--port` and uses the generic
WebDriver testharness executor. Here that executable runs bobo-engine.
Start with an HTTP test, since the driver uses the system trust store.

From the bobo root, with the WPT checkout at `../wpt`:

```sh
bin=$(mktemp -d)
GOTOOLCHAIN=go1.27.5 go build -o "$bin/bobo-engine" ./cmd/bobo-engine
GOTOOLCHAIN=go1.27.5 go build -o "$bin/webdriver" ./internal/tools/webdriver
cd ../wpt
./wpt run --webdriver-binary "$bin/webdriver" --test-type=testharness \
  ladybird dom/nodes/Node-appendChild.html
```

For a standalone session run `"$bin/webdriver" --port 4444`.
The [driver README](../internal/tools/webdriver/README.md) lists limits.
