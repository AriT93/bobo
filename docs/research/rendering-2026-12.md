# News rendering in bobo, December 2026

Keep the Chromium capture and improve the choice of which DOM to render.
Use page view for indexes that explicitly identify themselves as
`CollectionPage`. In the sampled Washington Post homepage, this restored
191 distinct link destinations absent from reader output. The other 11
readable captures kept identical JSON, plain text and Markdown output.
Three captures contained bot-challenge bootstrap HTML without readable
page content.

## Measurements

The baseline was `d08cba3` on December 5, 2026, with standalone Chromium
Headless Shell on Apple Silicon. Each page was opened in a fresh browser
without a profile, site rules or archive fallback. I ran
`bobo -config none -no-serve -dump -json -timeout 20s URL` with an empty
scratch cache. I replayed HTTP 200 captures with `-offline` to collect plain
`-dump`, `-format md`, `-page -json` and `-format html` from the same DOM.
Raw outputs and replay files are under `/tmp/bobo-107-research`.

Counts are words / numbered links. Time is bobo's navigation and DOM
capture time, except for the three exit-4 rows, which show CLI wall time.
The single-page JSON dump omits the response status when it exits 4.
The challenge rows use the separate HTML capture to identify the cause.
Successful rows exited 0, reported no bot check, and settled except NPR.

| Test page | HTTP | Time (ms) | Default before | Page view before | Default after | Observation |
| --- | ---: | ---: | --- | ---: | --- | --- |
| [CNN home](https://www.cnn.com/) | 200 | 3,283 | page 5,383 / 305 | 5,383 / 305 | same | Headlines and sections are present alongside navigation, ads and controls. |
| [CNN article](https://www.cnn.com/2026/12/04/politics/jensen-huang-transcript-takeaways) | 200 | 1,500 | reader 979 / 2 | 2,661 / 213 | same | The prose and subheadings survived. Page view adds navigation and player controls. |
| [NYT home](https://www.nytimes.com/) | — | 3,380 | exit 4 | — | — | Challenge bootstrap DOM. No headlines. |
| [NYT article](https://www.nytimes.com/2024/04/08/science/solar-eclipse-total.html) | — | 1,441 | exit 4 | — | — | Challenge bootstrap DOM. Article and subscription state were unavailable. |
| [Washington Post home](https://www.washingtonpost.com/) | 200 | 3,618 | reader 244 / 35 | 2,776 / 242 | page 2,776 / 242 | Reader chose navigation and account links. The page contains the headlines. |
| [BBC News](https://www.bbc.com/news) | 200 | 1,657 | page 1,922 / 103 | 1,922 / 103 | same | Headlines present. Header navigation adds noise. |
| [Guardian world](https://www.theguardian.com/world) | 200 | 1,267 | page 2,336 / 188 | 2,336 / 188 | same | Headlines and sections present with subscription and edition controls. |
| [Reuters home](https://www.reuters.com/) | — | 1,511 | exit 4 | — | — | Challenge bootstrap DOM. No headlines. |
| [AP climate](https://apnews.com/hub/climate-and-environment) | 200 | 3,098 | reader 59 / 0 | 12,822 / 439 | same | Redirected to the topic page. Reader kept a video strip and missed the headlines. |
| [Construction Physics on Substack](https://www.construction-physics.com/p/why-did-big-pharmaceutical-companies) | 200 | 1,473 | reader 4,966 / 36 | 5,389 / 119 | same | Long post and links present. Page view also includes newsletter controls. |
| [Medium post](https://zephoria.medium.com/what-if-failure-is-the-plan-2f219ea1cd62) | 200 | 2,741 | reader 3,327 / 15 | 3,506 / 76 | same | Essay present with author and reading-time text. Site navigation removed. |
| [Wikipedia](https://en.wikipedia.org/wiki/Solar_eclipse) | 200 | 833 | reader 10,840 / 584 | 12,037 / 868 | same | Article and references retained. |
| [GitHub README](https://github.com/chromedp/chromedp/blob/master/README.md) | 200 | 1,601 | reader 3,026 / 70 | 3,606 / 159 | same | Redirected to the main branch. README and code samples retained. |
| [Hacker News](https://news.ycombinator.com/) | 200 | 490 | page 610 / 169 | 610 / 169 | same | Stories and comment links present. Some titles are clipped by table layout at width 80. |
| [NPR News](https://www.npr.org/sections/news/) | 200 | 3,560 | reader 1,952 / 110 | 4,221 / 236 | same | Only part of the index survives extraction. DOM did not settle before the capture. |

Initial Guardian and Substack URLs returned 404. I replaced them with the
Guardian section and a Substack post linked from the site's error page.
The 12 successful captures were replayed with both builds. Explicit page
view remained byte-identical across all 12. The Washington Post number
rose from 35 to 242 link entries. Some entries share a destination.
Median CLI process time over 11 alternating offline runs on that capture
was 47.7 ms before and 54.7 ms after. This includes process startup, cache
read and formatting a larger output. The change adds no browser work.

## Causes

- **Extraction.** Washington Post, AP and NPR had the relevant links in
  their captured DOM. Washington Post declares `CollectionPage` for its
  homepage. AP declares `WebPage` and uses `og:type=website`. NPR labels
  its section `og:type=article`. Wikipedia uses `og:type=website` for an
  article, so Open Graph type by itself is a weak signal.
- **Late content.** NPR was the only successful unsettled capture. The
  links missing from its reader view were already present in page view.
  The corpus provides no confirmed example of an article body appearing
  only after scrolling.
- **Consent and subscription.** The captured pages have subscription
  controls. I could read the sampled CNN, Medium and Substack articles.
  CNN marked parts of the article as restricted in its JSON-LD. The
  sample provides no confirmed case of a missing body caused by a
  consent overlay or subscription gate.
- **Bot detection.** Both NYT captures and Reuters returned CAPTCHA
  bootstrap markup with no article or index text. bobo reported exit 4
  instead of exit 5. After identifying the markup I stopped fetching
  those pages. More extraction passes on the captured DOM would still
  lack the publisher's content.
- **Structured body and alternate formats.** CNN published
  `NewsArticle.articleBody` alongside usable linked DOM prose. Open
  Graph supplied titles and summaries on several captures. No sampled
  successful page advertised `rel=amphtml`, and no print variant was
  tested. AP, Guardian, Substack, NPR, Wikipedia and Hacker News
  advertised feeds. A feed is useful for discovery, with full article
  availability varying by publisher.

## Approaches

| Approach | Quality | Speed and implementation |
| --- | --- | --- |
| Improve extraction on the captured DOM | Keep Readability for article markup, links and headings. Prefer a declared collection for an index and use scoped site rules for exceptions. Test `articleBody` as a candidate before promoting it, since it often loses markup or duplicates usable DOM prose. A second scoring pass could select a better subtree when the body is already present. | A selector or scoring pass runs in Go and works offline. Per-site waits or bounded scrolling add browser time and need page-specific evidence. Consent prompts need an explicit user decision about any action. |
| Build a layout-based reader | `DOMSnapshot.captureSnapshot` provides layout bounds, selected computed styles and a DOM mapping. These can expose fixed/sticky overlays and help order text. A reading-order pass still needs to handle columns, links and ordinary below-the-fold paragraphs. | One more CDP capture and a potentially large payload. Requires rules for viewport size, overflow, nested frames and mapping layout runs to document structure. A capture cannot supply publisher text that the browser never received. |
| Use the accessibility tree | `Accessibility.getFullAXTree` gives roles, names, text and landmark structure. Those signals might separate navigation from the main region. Text can appear in both names and descendants, and output quality depends on page semantics. Links and code blocks would still need DOM context. | Requires CDP data and tests for roles, ignored nodes and frames. A landmark hint in the existing extractor is a smaller experiment than an AX-only renderer. |

Browsh uses Firefox and its own extension for live terminal rendering.
Carbonyl uses Chromium to paint site layout into a terminal. Both
prioritize visual fidelity, and their output is a different quality
target from bobo's numbered article links and Markdown. Chawan owns its
HTML/CSS layout and emits terminal text, with a wider maintenance scope
than reading order over an existing Chromium DOM. I did not benchmark
their speed or visual quality on this corpus.
[Browsh architecture](https://www.brow.sh/docs/introduction/),
[Carbonyl source](https://github.com/fathyb/carbonyl),
[Chawan source](https://sr.ht/~bptato/chawan/).

## First slice

Reader mode falls back to the existing page renderer when JSON-LD in the
head declares a `CollectionPage` whose URL matches the final page URL.
Top-level entries, arrays and `@graph` entries can make the declaration.
A collection nested in an article's related metadata leaves the article
in reader mode. Explicit selectors and recognized forum posts keep
precedence. Results use the same capture in the TUI, private dumps,
daemon dumps and offline replays.

The current site-rule mechanism covers AP and NPR without generalizing
from their inconsistent metadata. These two rules were tested against the
saved captures. AP rendered 4,467 words / 97 links and NPR rendered
3,127 words / 173 links. Both retained more headline links than reader
mode with less navigation than full page view.

```toml
[[site]]
match_url = '^https://apnews\.com/(hub/)?climate-and-environment/?$'
select = 'main'

[[site]]
match_url = '^https://www\.npr\.org/sections/news/?$'
select = 'main'
```

## Follow-up issue drafts

1. **Report challenge-only captures as blocked.** Use offline fixtures
   for a challenge bootstrap with no visible text and for an ordinary
   page with an embedded CAPTCHA widget. Check that only the challenge
   page gets exit 5 and a blocked JSON record.
2. **Compare marked article bodies against Readability.** Build a
   fixture set with genuinely missing prose and compare same-page DOM
   `articleBody`, public structured text and a second scoring pass.
   Score headings, links, duplication, and the result on teasers and
   restricted pages. Measure extraction time on saved captures.
3. **Measure deferred capture and ordering separately.** First reproduce
   missing body text after normal settle with a local lazy-load page.
   Compare a site-rule wait with a bounded scroll and re-capture. Use
   offline multi-column, overlay and landmarks fixtures to see whether
   layout bounds or AX landmarks resolve a residual failure worth the
   CDP cost.
