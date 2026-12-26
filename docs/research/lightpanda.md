# Lightpanda 1.0.11 on Linux

Lightpanda works for reading public pages. Use `-engine lightpanda` to try
it. Chrome remains the default. The experimental engine refuses credentials
and local access grants. It exposes only the base session interface.

## Browser tests

I changed the two Chromium allocators to attach to one Lightpanda
`serve` process on a random loopback port. I ran
`GOTOOLCHAIN=go1.27.5 go test -v -count=1 -timeout=240s ./internal/browser` with
`BOBO_TEST_REQUIRE_CHROME=1` and `LIGHTPANDA_DISABLE_TELEMETRY=true`.
The server used its default resource and network settings. It survived
the 85.7 s run. No crash was observed.

Of 62 top-level tests, 47 passed, 14 failed and one skipped
(`TestRootRequiresExplicitNoSandbox`, non-root run). The results include
Go-only tests and tests that exercised Chromium-specific assumptions.

| Failed test | Observation |
|---|---|
| AllocatorDoesNotEnableUnsafeSwiftShader, BackendErrorsGiveNilInterfaces | The temporary switch bypassed the fake or missing executable in both launch paths. |
| BasicAuthProvidedCredentialsLoadPage, BasicAuthRejectedCredentialsRetry, BasicAuthPromptDoesNotConsumeTimeout | The challenge lacked an origin. bobo refused it and the page stayed at 401. |
| BasicAuthCrossOriginSubresourcesAreBlocked | The refusal report had an empty origin. |
| InteractiveControls | The serialized boolean attributes differed. Lightpanda wrote `checked` instead of `checked=""`. |
| LocalAccessBlockedByDefault | The loopback probe succeeded without a grant. |
| ClientHintsNeverHeadless | Lightpanda ignored the Mozilla override and sent its own UA and client hints. |
| AppLinkReported | No application-link event arrived. |
| ProfilePersistsCookies | The next connection lost the cookie. The temporary allocator ignored the profile directory. |
| ResourceBlocking | All four cases got black text. The default server skipped the stylesheet. |
| LoadCapturesServedSourceAndRedactsHeaders | The response used lowercase `x-page`. The original body and rewritten DOM checks passed. |
| ImageSVGIsolation | The screenshot path returned SVG markup instead of an isolated raster. |

The passing tests below omit the common `Test` prefix. All ten JavaScript
fixtures and all five live-change fixtures passed, including hydration,
client routing, lazy content, polling and a hanging request.

- `BasicAuthCancelShowsChallengePage`, `BasicAuthPasswordNotLogged`, `MayPromptOnlyMainFrameDocumentOfChallengerOrigin`, `LoadFreshBypassesChromiumCache`
- `NoStoreResponseIsCacheExcluded`, `RemoteDocuments`, `FeedDetectionUsesResponseNotPath`, `CopyServedFeedBody`
- `FormFieldsFillSubmit`, `Redact`, `SnapshotAfterSubmitNavigation`, `FillFieldRefusesReplacedDocumentOtherOrigin`
- `FillFieldRefusesReplacedDocumentSameOrigin`, `FillFieldRefusesWrongOrigin`, `FillFieldNavigationDuringFill`, `SnapshotWaitsForSlowSubmission`
- `SnapshotNonNavigatingFormFallsBack`, `SubmitReturnsWhenCancelledOnHungPage`, `SubmitClearsStaleMarker`, `SubmitRefusesReplacedDocument`
- `SubmitRefusesInvalidIdentity`, `FieldLabelsSkipControlText`, `JavaScriptHeavyFixtures`, `WaitChangeLivePageFixtures`
- `LocalAccessAllowlist`, `WaitNavigationHoldsUntilLoadFinishes`, `WaitNavigationFallsBackWhenNothingNavigates`, `WaitNavigationSeesAlreadyFinishedNavigation`
- `WaitNavigationHonorsCancel`, `LoadCancelledDuringSettleDoesNotCapture`, `LoadCancelledDuringNavigateThenReload`, `SetPDFLayoutOverridesStartupOption`
- `PopupFollowedAndClosed`, `PopupOnLoadIgnored`, `NestedPopupReported`, `WaitChangeNavigatesAfterApproval`
- `WaitChangeSeesNumberChallenge`, `WaitNavigationTimesOut`, `AppScheme`, `CheckProfileInUse`
- `ResolveProfile`, `AuthWithoutHandler`, `FieldHasNoValueMember`, `FormFieldsNonCredentialValues`
- `FillDoesNotLeakToLogOrListing`, `SeparateTargetsKeepIndependentPagesAndLiveChanges`, `VisibleLoginLaunchFlags`

## Backend and security

Each session starts its own process on a random loopback port. bobo
waits for the server to report readiness before connecting. It stops
and reaps the process on close. The child receives only the telemetry
opt-out in its environment. The process loads stylesheets and uses
Lightpanda's native user agent. Disk caching is disabled and bobo
marks the session private from the start.

- The default server reached a loopback listener through direct navigation,
  localhost, abbreviated IPv4, fetch and WebSocket. With
  `--block-private-networks` the listener saw zero requests. The backend
  always passes that flag. Tests also blocked a private IPv4 listener and
  a redirect from a permitted fixture to a second loopback address.
  The loopback exemption is confined to tests. There is no per-origin
  grant or local permission prompt.
- bobo drops the auth handler and disables auth interception. A main
  document challenge returned 401. A cross-origin script challenged
  the browser and received no Authorization header. Neither prompted.
  bobo rejects URL credentials and blocks intercepted requests with user
  information. It offers no form input or profile support.
- Two concurrent sessions visited the same origin. A repeat visit in
  the first saw its cookie or local storage, while the second started fresh.
- The server reported `Fetch.takeResponseBodyAsStream` missing.
  Lightpanda gives the response a new Fetch ID but keeps the network ID.
  bobo matches on that ID and uses `Fetch.getResponseBody`. It checks
  Content-Length before reading and decoded size afterwards. A chunked
  image over 20 MiB failed and a seven-byte image retained its size.
  PDF and EPUB have a 100 MiB limit. The server also caps HTTP responses
  at 100 MiB. This path buffers the body and can use more memory than
  Chrome's streamed conversion.
- The backend offers no SVG rasterizer, tabs, forms, popup control,
  live-change waits, warm server or visible login. Passing a fixture
  under the temporary allocator alone does not establish support.

## Public pages

One fresh process per engine and URL, Chrome first. Both ran
`bobo -dump -private -no-cache -no-serve -profile "" -engine NAME -timeout 20s -settle 1s URL`
with an empty home directory. The table gives elapsed seconds from launch
to exit, including startup and rendering. The comparison used the
candidate before the binary response ID fix. It compares stdout byte
for byte. The sites could change between requests.

Twelve successful dumps matched exactly. Both engines hit a bot check
on Reuters. A successful exit can still mean little useful content,
as on Codeberg. The maps and video pages yielded only interface text.

| Page | Chrome (s) | Lightpanda (s) | Output |
|---|---:|---:|---|
| [go.dev/doc/effective_go](https://go.dev/doc/effective_go) | 6.83 | 1.34 | Same |
| [docs.python.org/3/tutorial/introduction.html](https://docs.python.org/3/tutorial/introduction.html) | 3.89 | 0.65 | Same |
| [developer.mozilla.org/en-US/docs/Web/JavaScript/Guide/Introduction](https://developer.mozilla.org/en-US/docs/Web/JavaScript/Guide/Introduction) | 4.95 | 1.38 | Same |
| [www.rfc-editor.org/rfc/rfc9110.html](https://www.rfc-editor.org/rfc/rfc9110.html) | 5.39 | 2.03 | Same |
| [www.reuters.com/](https://www.reuters.com/) | 3.64 | 0.69 | Both bot checks, exit 5 |
| [www.bbc.com/news](https://www.bbc.com/news) | 5.80 | 2.15 | Same |
| [news.ycombinator.com/](https://news.ycombinator.com/) | 3.66 | 0.53 | Same |
| [www.theguardian.com/international](https://www.theguardian.com/international) | 5.02 | 1.74 | Extra button and shifted link numbers |
| [en.wikipedia.org/wiki/Hypertext_Transfer_Protocol](https://en.wikipedia.org/wiki/Hypertext_Transfer_Protocol) | 5.64 | 1.62 | Same |
| [en.wikipedia.org/wiki/Terminal_emulator](https://en.wikipedia.org/wiki/Terminal_emulator) | 4.38 | 1.25 | Same |
| [en.wiktionary.org/wiki/browser](https://en.wiktionary.org/wiki/browser) | 4.34 | 1.22 | Different event notice |
| [github.com/chromedp/chromedp](https://github.com/chromedp/chromedp) | 5.84 | 2.96 | Same |
| [gitlab.com/gitlab-org/gitlab](https://gitlab.com/gitlab-org/gitlab) | 5.48 | 2.76 | Lightpanda showed navigation, Chrome showed the project summary |
| [codeberg.org/forgejo/forgejo](https://codeberg.org/forgejo/forgejo) | 8.87 | 1.26 | Lightpanda returned Access denied, exit 0 |
| [www.npmjs.com/package/react](https://www.npmjs.com/package/react) | 4.13 | 1.87 | Chrome bot check, exit 5. Lightpanda showed the package |
| [react.dev/learn](https://react.dev/learn) | 4.22 | 1.43 | Same |
| [www.youtube.com/](https://www.youtube.com/) | 6.96 | 3.61 | Fewer controls and links in Lightpanda |
| [www.google.com/maps](https://www.google.com/maps) | 4.82 | 2.49 | Lightpanda omitted the loading image and added links |
| [www.openstreetmap.org/](https://www.openstreetmap.org/) | 4.46 | 1.99 | Same |
| [example.com/](https://example.com/) | 3.37 | 0.86 | Same |

Median wall time across all 20 attempts was 4.89 s for Chrome and
1.53 s for Lightpanda. The sample includes refusals and bot checks.

## Startup and memory

Five fresh calls to `Backend.Open` per engine, timed to a ready session
before navigation. Chrome took 462, 422, 427, 465 and 450 ms (median
450 ms). Lightpanda took 23, 21, 21, 21 and 21 ms (median 21 ms).
These are process starts with the OS file cache warm.

The public-page sampler missed children started by other Go threads.
I measured memory separately on five fresh dumps of the same local HTML
fixture with 1,000 paragraphs. Only that test build allowed 127.0.0.1.
Every 40 ms I walked all threads' child lists recursively and summed
`Pss` from `/proc/PID/smaps_rollup` for bobo and its descendants.
PSS divides shared pages among their users. The table gives the peak
sample in MiB for each run, rounded to whole MiB.

| Engine | Runs (MiB) | Median (MiB) |
|---|---|---:|
| Chrome | 437, 437, 439, 447, 436 | 437 |
| Lightpanda | 48, 49, 49, 46, 50 | 49 |

The fixture measures a small page. It does not estimate memory for a
large document or a script-heavy site.
