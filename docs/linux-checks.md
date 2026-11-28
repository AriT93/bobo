# Linux checks (tyrion)

Run 2026-11-27 on branch `onepassword` (commit f2542d3 plus this file).

## Environment

| | |
|---|---|
| Host | tyrion, Linux 7.0.0-44-generic x86_64, 8 CPUs, 29 GiB RAM |
| Go | go1.26.8 linux/amd64 |
| Chrome | Google Chrome 158.0.8127.88 (`/usr/bin/google-chrome`, new headless) |
| op | 2.31.1 |
| 1Password state | **not signed in**: `op whoami` reports `cannot connect to 1Password app, make sure it is running` |

## Build

```sh
go build -o bobo .      # ok
go vet ./...            # clean
go test ./...           # all pass (browser tests use headless Chrome; secrets/ui use fakes)
```

## `-dump` against a JS_OK data URL

`docs/PLAN.md` refers to a `JS_OK` data URL "from the README", but the
README on this branch has none. I used this equivalent page, which only
shows `JS_OK` if the script ran:

```
data:text/html,<body><p id=x>loading</p><script>document.getElementById("x").textContent="JS_OK"</script></body>
```

```sh
./bobo -dump 'data:text/html,<body><p id=x>loading</p><script>document.getElementById("x").textContent="JS_OK"</script></body>'
```

Output contained `JS_OK` in all runs (script executed). Stderr:
`bobo: page view, 1 lines, 0 links, ~360ms`.

## Timings

Six consecutive `-dump` runs, wall clock for the whole process (Chrome
start, load, settle, shutdown), measured with a small `/proc` sampler
(30 ms interval, helper script not committed):

| Run | Wall | Load (reported) |
|---|---|---|
| 1 | 1.05 s | 364 ms |
| 2 | 1.03 s | 357 ms |
| 3 | 1.07 s | 369 ms |
| 4 | 1.03 s | 345 ms |
| 5 | 1.04 s | 368 ms |
| 6 | 1.01 s | 353 ms |

Cold vs warm, in one process (`browser.New` then three `Load`s, 2 s settle window):

| Step | Time |
|---|---|
| Browser start (cold, `browser.New`) | 468 ms |
| Load 1 (first navigation) | 348 ms |
| Load 2 / Load 3 (warm tab) | 340 ms / 344 ms |

Notes:

- Cold = first navigation after the process started; warm = later
  navigations on the reused tab. The warm saving is small because about
  300 ms of each load is the settle detector (two stable 150 ms samples).
- "Cold" per-process runs were not colder than the rest: Chrome binaries
  were already in the OS page cache, and I did not have root to drop
  caches. A true cold boot on the writerdeck will be slower on first
  start.

## Peak memory of the Chrome process tree

Sampled every 30 ms across the six `-dump` runs (bobo plus all descendant
processes):

| Metric | Peak |
|---|---|
| Sum of VmRSS | 1280 to 1288 MiB |
| Sum of PSS (shared pages split fairly) | 403 to 407 MiB |
| Processes in the tree | 16 |

RSS over-counts shared libraries and GPU/zygote mappings; PSS (~405 MiB)
is the better figure for real memory pressure. The writerdeck proxy
should treat roughly 400 MiB as the budget for one tab, and more with
heavy pages.

## 1Password CLI, live

Only `op --version` and `op whoami` were run against the real CLI. It is
installed but not signed in here (desktop app not running), so no real
item lookup or fill was exercised live. The `secrets` package and the TUI
flow are covered with a fake `op` and a fake browser; the form layer is
covered against live headless Chrome with a local test server.

## Writerdeck (ethel)

Run 2026-11-27 with `scripts/measure.sh -n 3` (issue #31), bobo `0.0.0-58-g041cf3d`.

| | |
|---|---|
| Host | ethel: Intel MacBook, Ubuntu 26.04.1 LTS, 4 CPUs, 7.3 GiB RAM (6.0 GiB available idle), kmscon console, `emacs -nw` server running |
| Chrome | Google Chrome 158.0.8127.88 (`google-chrome-stable` .deb, sandbox on) |
| Display | none: no X11 or Wayland; Chrome's headless Ozone backend |

Each row is a full `bobo -dump -json` process. Wall includes Chromium start and shutdown; load is bobo's `elapsed_ms` (navigation, settle wait, capture). Memory is the peak over bobo and its whole Chromium tree, sampled every 50 ms. Run 1 of the first page is the coldest run (page cache not dropped; that needs root).

| Page | Wall ms (3 runs) | Load ms | Peak PSS MiB | Peak RSS MiB | Max emacsclient ms |
|---|---|---|---|---|---|
| https://go.dev/blog/go1.22 | 1860, 1780, 1830 | 1249, 1190, 1183 | 478, 464, 480 | 1430, 1443, 1469 | 20 |
| https://en.wikipedia.org/wiki/Typewriter | 2300, 2140, 2230 | 1576, 1508, 1504 | 536, 549, 548 | 1530, 1507, 1541 | 20 |
| https://pkg.go.dev/net/http | 2600, 2220, 2190 | 1909, 1520, 1583 | 424, 408, 410 | 1511, 1517, 1515 | 20 |

### Go / no-go

Budget from #31: page in under 2 s, PSS under 500 MiB, Emacs stays responsive.

- **Interactive TUI: go.** The browser stays running between pages, so a page costs the load column: 1.2–1.9 s, inside the budget. Emacs answered within 20 ms throughout every load. Peak PSS (0.4–0.55 GiB) fits easily in 6 GiB available.
- **`-dump` per call: marginal.** Each call starts Chromium, so wall time is 1.8–2.6 s and heavier pages miss the 2 s budget by up to 0.6 s. This supports #33 (block images, fonts and media in Chromium) and #41 (reuse a warm browser).
- **Memory: slightly over on heavy pages.** Wikipedia peaks at about 550 MiB PSS, over the 500 MiB budget; #33 should bring it under. RSS (1.4–1.5 GiB) double-counts shared pages and overstates real use.
- Loads are about 1.3x tyrion's on the same pages (go.dev ~0.9 s there).

### Setup notes

- **Ubuntu 23.10+ AppArmor:** Chrome for Testing / Chrome Headless Shell unpacked into the home directory fails with "No usable sandbox!", because unprivileged user namespaces need an AppArmor profile. The `google-chrome-stable` .deb (or the `chromium` snap) installs one. Do not use `-no-sandbox` to work around this.
- No display server is needed. The Chrome package pulls in GTK/X11 libraries, but nothing starts X or Wayland, and kmscon is unaffected.

## Resource blocking comparison (#33, logen)

Measured 2026-11-27 on **logen**, Darwin 27.2.0 arm64, Go 1.27.4,
Google Chrome 158.0.8127.88. This is the available development Mac,
not the writerdeck. The same binary was run with
`-dump -json -block-resources=false` (before) and
`-dump -json -block-resources=true` (after), alternating three pairs
of fresh Chromium processes. The default settle window was unchanged.

The image-heavy page was served over loopback with Python's
ThreadingHTTPServer: one paragraph and 40 eager `img` elements with
distinct URLs, each returning the same 1024×768 RGB PNG of seeded random
pixels (Python Random(33), zlib compression), about 90 MiB of total image
responses. All responses used `Cache-Control: no-store`. No external
network or image service was involved. Load is the JSON `elapsed_ms`.
Memory is the peak sum of RSS for bobo and its descendants, sampled with
`ps -axo pid=,ppid=,rss=` approximately every 50 ms.

| Blocking | Load ms (3 runs) | Peak RSS MiB (3 runs) | Peak PSS MiB |
|---|---|---|---|
| Off (before) | 516, 433, 460 | 1081.5, 1146.6, 1075.5 | unavailable |
| On (after, default) | 420, 329, 358 | 964.6, 926.7, 946.9 | unavailable |

Median load decreased from 460 to 358 ms (22%); median peak RSS decreased
from 1081.5 to 946.9 MiB (12%). RSS double-counts shared pages and is
**not PSS**. macOS does not provide the Linux `smaps_rollup` PSS metric
used by `scripts/measure.sh`, and the local Docker daemon was unavailable.
Consequently the requested before/after PSS measurement remains unverified;
these RSS results cannot establish the deck's 500 MiB PSS budget.

Human follow-up on the writerdeck: run
`scripts/measure.sh -n 3 https://en.wikipedia.org/wiki/Typewriter`
with the new default, then compare against a wrapper executable passed
via `-b` that invokes the same bobo binary with
`-block-resources=false "$@"`. Record peak PSS and load time for both.

### After #33 (resource blocking), same pages, bobo `0.0.0-73-gb892e38`

| Page | Wall ms | Load ms | Peak PSS MiB | Peak RSS MiB | Max emacsclient ms |
|---|---|---|---|---|---|
| go.dev blog | 2060, 1910, 1880 | 1318, 1162, 1193 | 451, 451, 451 | 1363, 1362, 1370 | 10 |
| Wikipedia Typewriter | 2570, 2410, 2110 | 1835, 1759, 1463 | 541, 557, 514 | 1466, 1484, 1434 | 10 |
| pkg.go.dev net/http | 2190, 2270, 2140 | 1527, 1666, 1502 | 486, 500, 486 | 1406, 1422, 1409 | 10 |

No meaningful win on the deck: RSS fell 5-7%, load time is within noise, PSS is mixed (pkg.go.dev up ~18%). Blocking pauses every request through the Fetch domain to decide, which costs a DevTools round trip per script and stylesheet. Follow-up: intercept only Image/Media/Font requests (Fetch request patterns by resource type) and measure again.

### Warm browser daemon (#41) on ethel, bobo `0.0.0-91-g77c9048`

Five sequential `bobo -dump -json https://go.dev/blog/go1.22`, wall ms:

| Mode | Calls | Mean |
|---|---|---|
| `-no-serve` (Chromium per call) | 1917, 1804, 1929, 1856, 1694 | 1840 |
| with `bobo -serve` running | 1506, 1540, 1431, 1447, 1421 | 1469 |

About 370 ms (20%) saved per call on the deck (about 700 ms on the M4 Mac), past the 300 ms gate in #41. The socket was `srw-------` in `$XDG_RUNTIME_DIR/bobo`. The remaining ~1.4 s is page load and settle; `-wait-for` or a shorter `-settle` is the next lever for agents.


## Narrow Fetch patterns (#49, tyrion)

Measured 2026-11-27 on tyrion (Linux 7.0.0-44, 8 CPUs, Chrome 158.0.8127.88) with `scripts/measure.sh -n 3`; **no code change is shipped** because the experiment failed on both counts below. The deck (ethel) still needs a rerun by the maintainer; the "narrow" binary for it can be rebuilt from the notes below.

### Finding 1: Chrome needs the catch-all for auth

Chromium raises auth challenges only for requests that Fetch pauses, and fixes the handling mode when Fetch is first enabled.

- `Fetch.enable{handleAuthRequests:true, patterns:[Image,Media,Font]}`: main-document auth never fires (`net::ERR_INVALID_AUTH_CREDENTIALS`); prompt, retry, timeout, password-not-logged and cancel tests fail.
- Adding `Document` fixes main-document auth, but a cross-origin script or stylesheet answering 401 is then never paused, so no challenge event arrives. `TestBasicAuthCrossOriginSubresourcesAreBlocked` hangs 20 s and the "blocked" report (#28) is lost. Adding `Script` passes that test but still leaves stylesheets, XHR and fetch able to hang the same way.
- `handleAuthRequests:false` with typed patterns: a 401 document fails with `ERR_INVALID_AUTH_CREDENTIALS` instead of showing the 401 page (`TestAuthWithoutHandler`).
- Lazy escalation (start narrow, re-enable Fetch catch-all with `handleAuthRequests:true` after the first `ERR_INVALID_AUTH_CREDENTIALS`, reload): `EventAuthRequired` never fires after the second `Fetch.enable`, with or without `Fetch.disable` in between or an `about:blank` hop. Only a new tab/target would probably work.

### Finding 2: narrow patterns do not measurably help

Narrow = Fetch enabled with only Image/Media/Font patterns (auth broken, measurement only). Before = current main behaviour (catch-all).

Before (catch-all), bobo built from `feat/49-fetch-patterns` base `4e30cfc`:

| URL | Run | Wall ms | Load ms | Peak PSS MiB | Peak RSS MiB | Max emacsclient ms | Exit |
|---|---|---|---|---|---|---|---|
| https://go.dev/blog/go1.22 | 1 | 1960 | 1233 | 453 | 1387 | n/a | 0 |
| https://go.dev/blog/go1.22 | 2 | 1960 | 1215 | 459 | 1387 | n/a | 0 |
| https://go.dev/blog/go1.22 | 3 | 1950 | 1191 | 463 | 1392 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 1 | 2460 | 1595 | 502 | 1440 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 2 | 2360 | 1543 | 519 | 1456 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 3 | 2330 | 1535 | 509 | 1449 | n/a | 0 |
| https://pkg.go.dev/net/http | 1 | 2510 | 1655 | 500 | 1441 | n/a | 0 |
| https://pkg.go.dev/net/http | 2 | 2440 | 1621 | 495 | 1441 | n/a | 0 |
| https://pkg.go.dev/net/http | 3 | 2310 | 1505 | 493 | 1435 | n/a | 0 |

After (narrow patterns, no auth handling; not shippable):

| URL | Run | Wall ms | Load ms | Peak PSS MiB | Peak RSS MiB | Max emacsclient ms | Exit |
|---|---|---|---|---|---|---|---|
| https://go.dev/blog/go1.22 | 1 | 2010 | 1237 | 457 | 1396 | n/a | 0 |
| https://go.dev/blog/go1.22 | 2 | 1880 | 1165 | 453 | 1387 | n/a | 0 |
| https://go.dev/blog/go1.22 | 3 | 1980 | 1203 | 474 | 1394 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 1 | 2300 | 1459 | 503 | 1440 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 2 | 2360 | 1521 | 519 | 1456 | n/a | 0 |
| https://en.wikipedia.org/wiki/Typewriter | 3 | 2300 | 1463 | 523 | 1464 | n/a | 0 |
| https://pkg.go.dev/net/http | 1 | 2560 | 1720 | 508 | 1457 | n/a | 0 |
| https://pkg.go.dev/net/http | 2 | 2400 | 1580 | 492 | 1431 | n/a | 0 |
| https://pkg.go.dev/net/http | 3 | 2630 | 1808 | 498 | 1445 | n/a | 0 |

Load and PSS are within run-to-run noise on all three pages (go.dev load 1191-1233 vs 1165-1237 ms; Wikipedia 1535-1595 vs 1459-1521 ms; pkg.go.dev 1505-1655 vs 1580-1808 ms, PSS 493-500 vs 492-508 MiB). The per-request round trip is therefore not the main cost on tyrion; the #33 "no win" result is not explained by catch-all pausing. Acceptance needs a measured win on at least two pages, and there is none even in the best case, so the catch-all stays.

Suggested next steps if the deck still looks different: rerun both designs on ethel (the narrow variant is only about 10 lines: `Patterns` on `fetch.Enable` in `enableFetch`), and look elsewhere for the Wikipedia memory (e.g. `--blink-settings=imagesEnabled=false`, `--disable-features`, fewer renderer processes).
