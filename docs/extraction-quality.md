# Reader-mode extraction quality

## JavaScript-heavy pages

Offline fixtures served by `httptest` model delayed React hydration and a
second render, a `pushState` route, IntersectionObserver content and an
infinite list, and a page polling every 500 ms. All captures use local HTML;
no network requests are made. Timings vary by host.

| Fixture | Before this change | After this change |
|---|---|---|
| Static text with no post-load mutations | Fixed wait was about 0.45 s | Returns immediately once load has completed |
| Hydration at 700 ms, re-render at 1300 ms | Text absent; captured the empty root at about 0.45 s | Second render present at about 1.8 s (2 s settle cap) |
| `pushState` route after link click | Action snapshot included swapped text and URL after about 2.1 s; no route status | Route change event is recognized, swapped text and URL recaptured, and status says “client-side navigation captured” |
| IntersectionObserver body and appended list item | Both pieces absent; no scrolling during load | Both pieces present after at most 1.8 s of bounded scrolling |
| 500 ms overlapping long-poll requests | Text present; fixed settle ended after about 0.45 s | Recapture during an active request completed in 57 ms without network-idle waiting |

The fixture tests pass. The `scripts/extraction-score.sh` live run on
2026-12-07 returned **12 good, 3 ok, 5 bad** (60% / 15% / 25%), the same
counts as the original baseline. The pages have changed: Reddit still showed
a humanity challenge, FPN still selected its recent-activity sidebar, and
the FTC page still showed only its introduction. Several pages took longer
than their recorded baseline, so this run does not show a live score change
from the offline capture improvements.

The mutation observer is installed before page scripts run. A page with no
text mutation after `load` is already quiet and returns immediately. An empty
app root with scripts keeps a bounded 1.5 second hydration window so delayed
React-style renders are not mistaken for a finished page.

The scroll pass runs only when the initial visible text is under 1,200
characters and there is evidence of lazy content: a below-fold lazy image or
iframe, a page-created IntersectionObserver, or document height growth after
one probe scroll. It uses at most eight additional steps and 1.8 seconds,
then returns to the top. Site `wait_for` rules remain the precise override:
they wait for the chosen selector instead of DOM quiet or automatic scrolling.

## Ordinary-page timing comparison

Measured with `scripts/compare-main-timings.sh`, three `-private -dump
-json` runs per URL, reporting the median `elapsed_ms`. Main was built from
`origin/main`; branch was built from this revision. The output is bobo's page
load time, not process startup time.

| URL | main median ms | branch median ms | delta ms |
|---|---:|---:|---:|
| https://example.com | 547 | 401 | -146 |
| https://en.wikipedia.org/wiki/Typewriter | 1687 | 1518 | -169 |
| https://go.dev/blog/go1.22 | 1259 | 1107 | -152 |
| https://react.dev/learn | 2233 | 1351 | -882 |
| https://news.ycombinator.com | 594 | 452 | -142 |

These single-session medians show no slowdown on the five sampled pages. Live
site response times vary, so rerun the script to compare on another machine.

Issue #32. Twenty pages taken from the owner's notes were dumped with
`scripts/extraction-score.sh` and scored by hand from the saved dumps.
Scored on 2026-11-27 with the build from this branch. The live web changes,
so treat the scores as a snapshot.

Scale. Good: main content complete and readable, with headings, code and
lists intact. Ok: main content present, with clutter or small losses. Bad:
wrong or missing content, or a fallback that is useless.

## Baseline summary

12 good (60%), 3 ok (15%), 5 bad (25%). Total 100%.

The cheapest-experiment bar (8 of 10 good) holds for articles, docs and
blogs. It fails for forums, Q&A sites and database-style index pages.

| Page type | Good | Ok | Bad |
|---|---|---|---|
| Blog, essay, encyclopedia (7) | 7 | 0 | 0 |
| Docs, manuals, docs index (6) | 4 | 2 | 0 |
| GitHub README (1) | 1 | 0 | 0 |
| Forum, Q&A (4) | 0 | 0 | 4 |
| Review with comments (1) | 0 | 1 | 0 |
| Index / listing (1) | 0 | 0 | 1 |

## Results

| URL | Mode | Lines | Links | Elapsed ms | Exit | Score | Note |
|---|---|---|---|---|---|---|---|
| https://en.wikipedia.org/wiki/Third_man_factor | reader | 93 | 58 | 884 | 0 | good | Article, quote block and references complete |
| https://github.com/langchain-ai/langchain-mcp-adapters | reader | 315 | 10 | 1538 | 0 | good | README with code blocks intact |
| https://stackoverflow.com/questions/66216033/compiling-js-via-webpacker-results-in-sasserror-expected/66252220#66252220 | - | - | - | - | 4 | bad | exit 4 no content, also empty in page view |
| https://www.reddit.com/r/emacs/comments/icjaie/orgprotocol_users_is_there_a_way_to_disable/ | page | 7 | 6 | 1024 | 0 | bad | "Prove your humanity" bot challenge captured, page-mode fallback useless |
| https://www.fountainpennetwork.com/forum/topic/372733-pilot-823-and-wing-sung-699-compatibility/ | reader | 181 | 63 | 2710 | 0 | bad | Reader returned a recent-activity sidebar; the thread posts are missing |
| https://martinfowler.com/articles/2025-nature-abstraction.html | reader | 54 | 2 | 1199 | 0 | good | Complete essay with figure caption |
| https://oremacs.com/2015/01/27/my-refactoring-workflow/ | reader | 122 | 5 | 1699 | 0 | good | Headings and code intact; title is truncated |
| https://irreal.org/blog/?p=3638 | reader | 32 | 6 | 1321 | 0 | good | Complete post; byline reads "Posted on" |
| https://shopify.engineering/improving-the-developer-experience-with-ruby-lsp | reader | 431 | 26 | 3079 | 0 | good | Complete with headings and lists |
| https://code.claude.com/docs/en/slash-commands | reader | 1924 | 123 | 1413 | 0 | good | Redirected to /skills; long doc complete with headings |
| https://orgmode.org/manual/Template-elements.html | reader | 240 | 0 | 1379 | 0 | good | Definition lists readable; no links kept |
| https://backstage.io/docs/features/software-catalog/software-catalog-api/ | reader | 839 | 7 | 1794 | 0 | good | Complete API doc with code |
| https://developer.harness.io/docs/platform/templates/use-a-template/ | reader | 203 | 3 | 3063 | 0 | ok | Body present; the "Before you begin" list is empty |
| https://docs.langchain.com/oss/javascript/langgraph/streaming | reader | 977 | 8 | 2743 | 0 | ok | Prose and code fine; the stream-modes table loses its structure |
| https://langchain-ai.github.io/langgraphjs/ | reader | 82 | 18 | 1001 | 0 | good | Redirected to docs overview; complete |
| https://www.tomshardware.com/desktops/mini-pcs/gmktec-evo-x2-ai-mini-pc-review | reader | 143 | 5 | 30208 | 0 | ok | Review present with video player text and comments; load took 30s |
| https://dev.to/st0012/from-byebug-to-rubydebug-339g | reader | 244 | 10 | 1633 | 0 | good | Complete post |
| https://zephoria.medium.com/what-if-failure-is-the-plan-2f219ea1cd62 | reader | 346 | 15 | 2064 | 0 | good | Complete essay with image placeholders |
| https://askubuntu.com/questions/1493528/ubuntu-always-restarts-on-shutdown | - | - | - | - | 4 | bad | exit 4 no content, also empty in page view |
| https://www.ftc.gov/legal-library/browse/early-termination-notices | reader | 13 | 3 | 1739 | 0 | bad | Intro paragraph only; the searchable table is missing |

Elapsed time is bobo's own page load time. Lines counts lines of dumped text.

## Issue #46 rescore (2026-11-27)

Ran `BOBO=/tmp/bobo-46 scripts/extraction-score.sh --out .extraction/46`
with the title/list sanity check. That run’s counts: **11 good (55%), 3 ok
(15%), 6 bad (30%)** across all 20 URLs, counting fetch failures as bad.
The completed article/document dumps retain the baseline content and scores.
Fountain Pen Network failed DOM capture with `context deadline exceeded`
(exit 3), and dev.to also failed to load (exit 3); the latter accounts for
the one-good-to-bad change. Stack Overflow and Ask Ubuntu remain empty
(exit 4), and Reddit still serves a bot challenge. These live failures do
not measure extraction quality. The sidebar rejection is covered by an
offline regression fixture, but the live FPN acceptance check could not be
verified in this run. Baseline results above are retained for comparison.

## Issue #47 rescore (2026-11-27)

Ran `BOBO=/tmp/bobo-47-checked scripts/extraction-score.sh --out .extraction/47-checked`
after the post extraction changes. **12 good (60%), 4 ok (20%), 4 bad
(20%)**. Completed blog/article/docs dumps retain their baseline content;
Medium also retains its original article presentation after restricting the
sibling heuristic to block containers rather than paragraphs. The FTC page
now includes twenty notices instead of just its introduction (ok, since
search/filter controls are omitted). The dev.to fetch recovered.

The four forum/Q&A URLs still cannot demonstrate the requested two-site
improvement: FPN times out during DOM capture, Stack Overflow and Ask Ubuntu
return empty captures, and Reddit serves a bot challenge. No claim of live
forum improvement is made. Offline fixtures verify all posts in document
order for Discourse, Invision, phpBB and StackExchange-style HTML, including
short replies, nested microdata without duplication, author/date metadata,
separators, links, Org rendering and unchanged page-mode DOM. Ordinary
articles, repeated paragraphs, hidden content and sidebar cards are covered
by negative fixtures. Browser capture and bot-check changes remain out of
scope.

| URL | Mode | Lines | Links | Elapsed ms | Exit | Score | Note |
|---|---|---|---|---|---|---|---|
| https://en.wikipedia.org/wiki/Third_man_factor | reader | 93 | 58 | 634 | 0 | good | Article, quote block and references complete |
| https://github.com/langchain-ai/langchain-mcp-adapters | reader | 315 | 10 | 1617 | 0 | good | README with code blocks intact |
| https://stackoverflow.com/questions/66216033/compiling-js-via-webpacker-results-in-sasserror-expected/66252220#66252220 | - | - | - | - | 4 | bad | exit 4 no content, also empty in page view |
| https://www.reddit.com/r/emacs/comments/icjaie/orgprotocol_users_is_there_a_way_to_disable/ | page | 7 | 6 | 1223 | 0 | bad | "Prove your humanity" bot challenge captured, page-mode fallback useless |
| https://www.fountainpennetwork.com/forum/topic/372733-pilot-823-and-wing-sung-699-compatibility/ | - | - | - | - | 3 | bad | DOM capture timed out (exit 3); extraction could not be evaluated |
| https://martinfowler.com/articles/2025-nature-abstraction.html | reader | 54 | 2 | 996 | 0 | good | Complete essay with figure caption |
| https://oremacs.com/2015/01/27/my-refactoring-workflow/ | reader | 122 | 5 | 1210 | 0 | good | Headings and code intact; title is truncated |
| https://irreal.org/blog/?p=3638 | reader | 32 | 6 | 1141 | 0 | good | Complete post; byline reads "Posted on" |
| https://shopify.engineering/improving-the-developer-experience-with-ruby-lsp | reader | 431 | 26 | 1599 | 0 | good | Complete with headings and lists |
| https://code.claude.com/docs/en/slash-commands | reader | 1924 | 123 | 1545 | 0 | good | Redirected to /skills; long doc complete with headings |
| https://orgmode.org/manual/Template-elements.html | reader | 240 | 0 | 1252 | 0 | good | Definition lists readable; no links kept |
| https://backstage.io/docs/features/software-catalog/software-catalog-api/ | reader | 839 | 7 | 1664 | 0 | good | Complete API doc with code |
| https://developer.harness.io/docs/platform/templates/use-a-template/ | reader | 203 | 3 | 2976 | 0 | ok | Body present; the "Before you begin" list is empty |
| https://docs.langchain.com/oss/javascript/langgraph/streaming | reader | 977 | 8 | 2019 | 0 | ok | Prose and code fine; the stream-modes table loses its structure |
| https://langchain-ai.github.io/langgraphjs/ | reader | 82 | 18 | 796 | 0 | good | Redirected to docs overview; complete |
| https://www.tomshardware.com/desktops/mini-pcs/gmktec-evo-x2-ai-mini-pc-review | reader | 143 | 5 | 30127 | 0 | ok | Review present with video player text and comments; load took 30s |
| https://dev.to/st0012/from-byebug-to-rubydebug-339g | reader | 244 | 10 | 1431 | 0 | good | Complete post; transient #46 load failure did not recur |
| https://zephoria.medium.com/what-if-failure-is-the-plan-2f219ea1cd62 | reader | 346 | 15 | 1489 | 0 | good | Complete essay with image placeholders |
| https://askubuntu.com/questions/1493528/ubuntu-always-restarts-on-shutdown | - | - | - | - | 4 | bad | exit 4 no content, also empty in page view |
| https://www.ftc.gov/legal-library/browse/early-termination-notices | reader | 304 | 21 | 1435 | 0 | ok | Twenty notices now present in order; search/filter controls omitted |

## Issue #47 live recheck (2026-12-05)

Ran `BOBO=/tmp/bobo-wrapper scripts/extraction-score.sh --out
/tmp/score47-nosandbox --scores testdata/extraction-scores.txt` with the
current branch build and Chrome `-no-sandbox`. The wrapper only supplies
that flag; the script's URL list and scoring notes are unchanged. The
result is **12 good, 4 ok, 4 bad** (60% / 20% / 20%), the same counts as
the 2026-11-27 run. Counts are not directly comparable row by row because
the sites have changed. Wikipedia, GitHub, Stack Overflow, Reddit, FTC,
and several other pages changed length or challenge state. Stack
Overflow, Reddit and Ask Ubuntu now report bot-check exit 5; FPN timed
out (exit 3). FTC again showed only the introduction. The full table and
raw dumps are in `/tmp/score47-nosandbox.md` and `/tmp/score47-nosandbox/`
on the research machine; they are intentionally not committed.

Live post-order checks used a fresh headless Chrome on December 5:

| Site | URL | Result |
|---|---|---|
| Discourse Meta | `https://meta.discourse.org/t/welcome-to-meta-discourse/1` (redirected to `/t/new-to-discourse-start-here/1`) | Reader mode, exit 0, 3,314 ms, 1,958 characters; welcome-topic prose and sections rendered. This is a single post, so it does not prove multi-post ordering. |
| Python Discourse | `https://discuss.python.org/` | Homepage loads, but prior candidate topic `/t/welcome-to-discourse-python-org/12` is missing/private and renders a 404 page. No thread order verified. |
| phpBB community | `https://www.phpbb.com/community/viewtopic.php?t=2638371` | Cloudflare “Just a moment...” challenge; exit 5. No thread order verified. |

The recheck does not meet #47's requirement for two live forum/Q&A
improvements and ordered posts. Discourse was readable, but only one
post; Python's candidate was stale and phpBB blocked headless capture.
Keep #47 open pending a live multi-post thread on at least two sites.

## Issue #47 GitHub Discussion update (2026-12-07)

Fetched the public Bubble Tea v2 discussion with `curl`, saved a trimmed
HTML fixture, and verified a fresh headless Chrome dump. The discussion
opens in reader mode with its opening post and replies in document order;
nested replies are indented. The fixture keeps three top-level replies and
two nested replies. The post detector also handles GitHub issue/PR comment
containers and repeated comment wrappers under different parents. Existing
forum fixtures and ordinary article checks still pass.

Ran `BOBO=/tmp/bobo-47 BOBO_CHROME=/tmp/bobo-chrome-no-sandbox
scripts/extraction-score.sh --out /tmp/bobo-47-extraction
--scores testdata/extraction-scores.txt`. The scores are **12 good, 3 ok,
5 bad** (60% / 15% / 25%). This is a live snapshot; site content and
challenge behavior can change.

Stack Overflow, Reddit and Ask Ubuntu still block headless Chrome on this
run and were reported as bot-check exit 5. Fountain Pen Network loaded but
the reader selected its recent-activity sidebar instead of the thread.
The FTC page showed only its introduction; its table was missing. The
phpBB community also showed a Cloudflare challenge in the December 5 live
check above.

| URL | Mode | Lines | Links | Elapsed ms | Exit | Score | Note |
|---|---|---:|---:|---:|---:|---|---|
| https://en.wikipedia.org/wiki/Third_man_factor | reader | 91 | 58 | 1393 | 0 | good | Article, quote block and references complete |
| https://github.com/langchain-ai/langchain-mcp-adapters | reader | 310 | 10 | 2641 | 0 | good | README with code blocks intact |
| https://stackoverflow.com/questions/66216033/compiling-js-via-webpacker-results-in-sasserror-expected/66252220#66252220 | blocked | - | - | - | 5 | bad | Headless bot check |
| https://www.reddit.com/r/emacs/comments/icjaie/orgprotocol_users_is_there_a_way_to_disable/ | blocked | - | - | - | 5 | bad | “Prove your humanity” challenge |
| https://www.fountainpennetwork.com/forum/topic/372733-pilot-823-and-wing-sung-699-compatibility/ | reader | 209 | 50 | 19804 | 0 | bad | Recent-activity sidebar; thread posts missing |
| https://martinfowler.com/articles/2025-nature-abstraction.html | reader | 54 | 2 | 1147 | 0 | good | Complete essay with figure caption |
| https://oremacs.com/2015/01/27/my-refactoring-workflow/ | reader | 120 | 5 | 1782 | 0 | good | Headings and code intact; title truncated |
| https://irreal.org/blog/?p=3638 | reader | 32 | 6 | 1395 | 0 | good | Complete post; byline reads “Posted on” |
| https://shopify.engineering/improving-the-developer-experience-with-ruby-lsp | reader | 431 | 26 | 3190 | 0 | good | Complete with headings and lists |
| https://code.claude.com/docs/en/slash-commands | reader | 1592 | 127 | 3043 | 0 | good | Redirected to /skills; long doc complete |
| https://orgmode.org/manual/Template-elements.html | reader | 240 | 0 | 1332 | 0 | good | Definition lists readable; no links kept |
| https://backstage.io/docs/features/software-catalog/software-catalog-api/ | reader | 833 | 7 | 2850 | 0 | good | Complete API doc with code |
| https://developer.harness.io/docs/platform/templates/use-a-template/ | reader | 203 | 3 | 5735 | 0 | ok | “Before you begin” list is empty |
| https://docs.langchain.com/oss/javascript/langgraph/streaming | reader | 977 | 8 | 2720 | 0 | ok | Stream-modes table loses its structure |
| https://langchain-ai.github.io/langgraphjs/ | reader | 82 | 18 | 1959 | 0 | good | Redirected to docs overview; complete |
| https://www.tomshardware.com/desktops/mini-pcs/gmktec-evo-x2-ai-mini-pc-review | reader | 124 | 5 | 9028 | 0 | ok | Review present with video-player text and comments |
| https://dev.to/st0012/from-byebug-to-rubydebug-339g | reader | 256 | 10 | 1785 | 0 | good | Complete post |
| https://zephoria.medium.com/what-if-failure-is-the-plan-2f219ea1cd62 | reader | 346 | 15 | 3759 | 0 | good | Complete essay with image placeholders |
| https://askubuntu.com/questions/1493528/ubuntu-always-restarts-on-shutdown | blocked | - | - | - | 5 | bad | Headless bot check |
| https://www.ftc.gov/legal-library/browse/early-termination-notices | reader | 331 | 21 | 2354 | 0 | bad | Intro paragraph only; searchable table missing |

## Baseline failure patterns

1. Bot challenges and empty captures (3 bad: Stack Overflow, Ask
   Ubuntu, Reddit). Stack
   Overflow and Ask Ubuntu return exit 4 "no content" in both reader and page
   view, so the captured DOM is empty. Reddit returns its "Prove your
   humanity" page, which reader mode renders as if it were the article. The
   cause is likely headless Chromium being fingerprinted and challenged. This
   was not confirmed against the raw responses.
2. Wrong region chosen on forum pages (FPN). Readability picked the
   "recent activity" sidebar list (many short items) over the thread. The
   thread posts are not in the output at all. Forum markup has many small
   comment blocks, which scores well as dense text. Nothing checks that the
   title words appear in the result.
3. Content that arrives after load, or in collapsed controls (FTC table,
   Harness "Before you begin", streaming table). The FTC table is rendered by
   script after the settle window or loaded through an API call. The Harness
   list probably sits in a tab or accordion that is not expanded. The table in
   the LangChain page is flattened by the text renderer: cells are joined with
   a bar and rows wrap, so columns cannot be read.

Smaller issues that did not change a score: byline is "Posted on" on Irreal,
the oremacs title is cut at "(or emacs", Tom's Hardware keeps video-player
shortcut text and the comment thread, and the Tom's Hardware load took 30
seconds (the default timeout).

## Original follow-up suggestions

The title/list sanity check (#46) and post extraction (#47) are now
implemented. The original suggestions below are retained as context; live
verification remains limited by the capture failures described above.

- Detect challenge pages. Match known titles and text ("Prove your humanity",
  "Just a moment", "Verify you are human") and exit with a distinct code and
  message instead of rendering the challenge. Also try a non-headless
  user-agent string and compare. Where: `internal/browser` after `Load`, and
  `internal/reader.Parse`.
- Add an extraction sanity check. If the extracted article shares no words
  with the page `<title>`/`<h1>`, or is mostly short list items, retry with
  the next candidate or fall back to page view. Where: `reader.Parse`, after
  Readability and before the `minArticleRunes` length check, which only
  measures length.
- Forum pages: score posts by site markup. Try `article`, `[itemprop=text]`
  and common post selectors before Readability. Where: `reader.Parse`.
- Wait for content, not time. Poll until the DOM text stops growing or a
  `-wait SELECTOR` is present, instead of a fixed 2s settle. Consider
  clicking collapsed `details`/tab controls. Where: `Load` in
  `internal/browser/browser.go`.
- Render tables as aligned columns. Where: the table case in the renderer
  under `internal/render`.
- Re-run this script after each change and compare the counts.
