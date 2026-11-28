# Agent evaluation: bobo vs curl (issue #42)

Run 2026-11-27 on the Mac (logen). Two Claude Haiku agents got the same five questions about real pages. Agent A could fetch only with `bobo -dump -json` (bobo `726bca1`'s parent build, before `-select`/`-links-only` existed); agent B only with `curl`. Both could pipe through jq/grep/sed. Token counts are the subagents' totals as reported by Claude Code.

| Question | Page | bobo | curl |
|---|---|---|---|
| 1 Go 1.22 loop variable change | go.dev blog (static) | correct | correct |
| 2 `DefaultMaxHeaderBytes` | pkg.go.dev (static) | correct (`1 << 20`) | correct |
| 3 First commercial typewriter, 1868 | Wikipedia (static) | correct (Sholes and Glidden) | correct |
| 4 First HN story for "bubbletea" | hn.algolia.com (JavaScript-only) | correct, from the page | page empty; answered via the Algolia JSON API it happened to know |
| 5 First DuckDuckGo result | html.duckduckgo.com | correct | not found: the agent's `curl` was blocked by the permission classifier |

| | bobo | curl |
|---|---|---|
| Answered from the page itself | 5/5 | 3/5 |
| Fetch commands | 8 | 10 |
| Tokens | 52.8k | 49.8k |
| Wall time | 49 s | 36 s |

## Findings

- On static pages the two are equal on correctness; curl is faster (no Chromium start) and slightly cheaper in tokens despite raw HTML, because the agent greps narrowly.
- bobo's advantage is JavaScript-rendered pages: it answered from the page, while the curl agent needed out-of-band knowledge of a private API. That does not generalise to pages without a public JSON API.
- bobo's per-call cost (about 1 s here, 2 s on the writerdeck) dominates its wall time. #41 (warm browser) and #36 (several URLs per call) attack exactly this; `-select` / `-links-only` (#34, now merged) should cut tokens on large pages.
- Q5 is confounded by the permission classifier, not by curl itself.

Rerun after #35, #36 and #41 merge, with `-select` used where it helps, to see the token and time effect.
