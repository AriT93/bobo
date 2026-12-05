# Using bobo from an agent

bobo renders a page as text in headless Chromium. Use it for pages that need
JavaScript. For static pages, `curl` is faster (see `docs/agent-eval.md`).

Prefer `-json`. `URL` can be a local file. `-select` and `-links-only` shorten
the output. `-page` shows the page view.

```sh
bobo -dump -json URL                      # one page, one JSON object
bobo -dump -json -select 'main h2' URL    # only matching elements
bobo -dump -links-only URL                # numbered links: "N URL text"
bobo -dump -json -wait-for '#result' URL  # page that renders late
bobo -dump -json URL1 URL2                # several URLs, one object per line
bobo -dump -json -urls-from FILE          # URLs from a file, or - for stdin
bobo -dump -json -max-age 1h URL          # reuse a recent disk snapshot
bobo -dump -json -offline URL             # read a disk snapshot of any age
```

## JSON fields

`url` (as asked), `final_url`, `title`, `byline`, `mode` (`reader` or `page`),
`text` (lines joined by `\n`), `links` (`{"n", "url", "text"}`), `elapsed_ms`,
`http_status`, `settled` (`false` if the page still changed at the end of the
wait), `blocked` (`true` only on a bot check), and `next_url` and `prev_url`
(resolved pagination URLs, omitted individually when absent). Pagination
comes from the full document and is available with `-select` and
`-links-only`. `cached` appears only as `true` on a disk cache hit.
`fetched_at` is the original DOM capture time (UTC, RFC 3339).
In a multi-URL run, a failed URL gives `{"url", "error"}`.

## Cached and offline dumps

A normal dump fetches the page and saves eligible captures. Use `-max-age`
to reuse recent captures, or `-offline` for a cache-only dump. A cache hit
renders the saved HTML without opening a Chromium context. An offline
miss exits `3` with `not in cache`. Use `-no-cache` to disable reads and
writes. Profile sessions and HTTP-authenticated pages are excluded.
The daemon applies these flags per request.

## Exit codes

| Code | Meaning | Reaction |
|---|---|---|
| 0 | Success | Use the output. |
| 2 | Usage error | Fix the flags. The same call fails again. |
| 3 | Load failure, `-wait-for` timeout, offline cache miss, or other error | Read stderr. For a timeout, retry once with a longer `-timeout`. |
| 4 | No visible content | Retry once with `-wait-for CSS` or `-page`. Then treat the page as empty. |
| 5 | Bot check | Stop. Do not retry or work around it. |

A multi-URL run exits `3` if any URL failed, else `4` if any had no content.

## Sign-in, secrets, and containers

For HTTP basic auth, set `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` in the
environment, never as arguments. bobo sends them only to the URL's origin
and never prints them. Missing or rejected credentials exit `3`.

As root, add `-no-sandbox`. `bobo -serve &` keeps a browser warm for `-dump`
calls and exits after 10 idle minutes. `-no-serve` forces a private browser.

## Paste into AGENTS.md or CLAUDE.md

```markdown
## Reading web pages
Use `bobo` for pages that need JavaScript. For static pages, use `curl`.
- Run `bobo -dump -json URL` and parse the JSON.
- Shorten output with `-select CSS` or `-links-only`. Use `-wait-for CSS` for late content.
- Exit 4: retry once with `-wait-for CSS` or `-page`.
- Exit 5: stop. Do not get around the check.
- Exit 3: read stderr. Exit 2: fix the flags.
- Basic auth: use `BOBO_AUTH_USER` and `BOBO_AUTH_PASS`. Never print them.
- As root, add `-no-sandbox`.
```
