# Reader-mode extraction quality

Issue #32. Twenty pages taken from the owner's notes were dumped with
`scripts/extraction-score.sh` and scored by hand from the saved dumps.
Scored on 2026-11-27 with the build from this branch. The live web changes,
so treat the scores as a snapshot.

Scale. Good: main content complete and readable, with headings, code and
lists intact. Ok: main content present, with clutter or small losses. Bad:
wrong or missing content, or a fallback that is useless.

## Summary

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
with the title/list sanity check. Current counts: **11 good (55%), 3 ok
(15%), 6 bad (30%)** across all 20 URLs, counting fetch failures as bad.
The completed article/document dumps retain the baseline content and scores.
Fountain Pen Network failed DOM capture with `context deadline exceeded`
(exit 3), and dev.to also failed to load (exit 3); the latter accounts for
the one-good-to-bad change. Stack Overflow and Ask Ubuntu remain empty
(exit 4), and Reddit still serves a bot challenge. These live failures do
not measure extraction quality. The sidebar rejection is covered by an
offline regression fixture, but the live FPN acceptance check could not be
verified in this run. Baseline results above are retained for comparison.

## Failure patterns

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

## Follow-up suggestions

Per the issue, none of these are fixed here. Open one issue per repeated
cause.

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
