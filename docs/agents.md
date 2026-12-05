# Using bobo from an agent

bobo renders a page as text in headless Chromium. Use it for pages that need
JavaScript. For static pages, `curl` is faster (see `docs/agent-eval.md`).

Prefer `-json`. `URL` can be a local file. Markdown and Org files and
URLs are converted to formatted text; JSON then has `doc_type`.
`-select` and `-links-only` shorten the output. `-page` shows the page view.

```sh
bobo -dump -json URL                      # one page, one JSON object
bobo -dump -format md URL                 # unwrapped Markdown with numbered links
bobo -dump -format html -select main URL  # the DOM after scripts, as HTML
bobo -dump -json -max-chars 4000 URL       # bound each body at a line boundary
bobo -dump -json -select 'main h2' URL    # only matching elements
bobo -dump -links-only URL                # numbered links: "N URL text"
bobo -dump -json -wait-for '#result' URL  # page that renders late
bobo -dump -json -archive auto URL       # try Wayback for failed or empty pages
bobo -dump -json URL1 URL2                # several URLs, one object per line
bobo -dump -json -urls-from FILE          # URLs from a file, or - for stdin
bobo -dump -json -pages 3-5 manual.pdf    # original pages 3 through 5
bobo -dump -json -max-age 1h URL          # reuse a recent disk snapshot
bobo -dump -json -offline URL             # read a disk snapshot of any age
```

When the text is empty or wrong, `-format html` shows the DOM after scripts
ran. Read it to choose a `-select` selector. With `-select`, it prints the
outerHTML of each match, and no match exits 4. JSON has no HTML field.

## JSON fields

`url` (as asked), `final_url`, `title`, `byline`, `mode` (`reader` or `page`),
`text` (lines joined by `\n`), `links` (`{"n", "url", "text"}`), `elapsed_ms`,
`http_status`, `settled` (`false` if the page still changed at the end of the
wait), `blocked` (`true` only on a bot check), and `next_url` and `prev_url`
(resolved pagination URLs, omitted individually when absent),
`canonical_url` (resolved `<link rel="canonical">`, omitted when absent),
`feeds` (`{"url", "title", "type"}` for each RSS, Atom or JSON Feed
link, `[]` when none), and `doc_type` (`markdown` or `org`; omitted for
HTML). For a document, `-page` returns the source text. Pagination, the canonical URL and feeds come from
the full document and are available with `-select` and `-links-only`.
`cached` appears only as `true` on a disk cache hit. `fetched_at` is the
original capture time (UTC, RFC 3339).
In a multi-URL run, a failed URL gives `{"url", "error"}`.

PDFs add `doc_type: "pdf"` and `pages`, the total number of pages. Use
`-pages N` or `-pages N-M` to limit extraction. A bad range or `-pages` on a
non-PDF exits `2`. Install Poppler (`poppler-utils` on Linux or
`brew install poppler` on macOS). Missing Poppler exits `3`. Use
`-pdf-layout` to preserve columns in tables.

## Cached and offline dumps

A normal dump fetches the page and saves eligible captures. Use `-max-age`
to reuse recent captures, or `-offline` for a cache-only dump. A cache hit
renders the saved page without opening a Chromium context, through the
same site rules, archive fallback, `-format` and paging as a fresh load.
HTML pages are cached as the captured DOM; Markdown and Org documents
fetched over http(s) are cached as source text and converted again. PDFs
and local files are never cached. An offline miss exits `3` with
`not in cache`. Use `-no-cache` to disable reads and writes. Profile
sessions and HTTP-authenticated pages are excluded. The daemon applies
these flags per request.

`-archive auto` also tries Wayback after HTTP 404 or 410. `-archive always`
goes directly to Wayback. The default is `off`. A snapshot adds
`archived_from` (original URL) and `archive_timestamp` (UTC capture time)
to the JSON. If auto finds no snapshot, stderr reports `no archived copy`
and the live result or error stands. The optional `site_rule` field names
the matching `[[site]]` rule. `url` keeps the requested URL and `final_url`
reflects any rewrite and redirects.

`markdown` contains the same body as `-format md`. A reference such as
`[text][2]` uses `n: 2` from `links`. Link definitions are at the end.
For a Markdown document, `markdown` and `-format md` are its original
source.
`excerpt`, `site_name`, `lang`, and `published_time` come from Readability
and are empty when unknown. The publication timestamp uses RFC 3339.
`word_count` counts whitespace-separated words in the full rendered text.
`est_tokens` estimates the full Markdown token count by dividing its UTF-8
byte length by four and rounding down.

## Page through long output

Use `-max-chars N` to keep complete lines within N Unicode code points per
body. For the next call, use the same URL and flags with `-offset K`. An
offset inside a line rounds down to that line's start.

- For plain or Markdown output, take K from the final `[truncated: N of M chars; next -offset K]`
  line. Remove that line before concatenating output.
- For JSON, follow `next_offset` for `markdown` or `text_next_offset` for
  `text`. Each field has its own cursor. `truncated` appears when either
  field has more lines. `total_chars` is the full Markdown character count.

Increase the cap if the cursor stays at the same offset. The next line is
longer than the cap. Links and metadata describe the full page or
selection, so a Markdown chunk can be resolved using the JSON links.

## Exit codes

| Code | Meaning | Reaction |
|---|---|---|
| 0 | Success | Use the output. |
| 2 | Usage error | Fix the flags. The same call fails again. |
| 3 | Load failure, `-wait-for` timeout, offline cache miss, or other error | Read stderr. For a timeout, retry once with a longer `-timeout`. |
| 4 | No visible content | Retry once with `-wait-for CSS` or `-page`. Then treat the page as empty. |
| 5 | Bot check | Stop. Do not retry or work around it. |

A multi-URL run exits `3` if any URL failed, else `4` if any had no content.

## Config file and search keywords

`bobo -dump -json 'wk: typewriter'` searches Wikipedia. Built-in keywords
are `ddg`, `wk`, `gh`, and `go` (pkg.go.dev). The user's config file
(`~/.config/bobo/config.toml`) can add keywords and change defaults such
as `width`. Flags always win. Add `-config none` for output that does not
depend on that file. `bobo -print-config` shows the values in use.

`-center`, `BOBO_CENTER`, and `general.center` apply to interactive reading.
Dump text uses `-width`.

The first matching `[[site]]` entry can rewrite the URL, change the view
or wait, and filter content. Explicit `-page`, `-select`, `-wait-for`,
and `-settle` override the corresponding settings. To use the DOM
stability wait for a site with `wait_for`, pass `-wait-for=` or an
explicit `-settle`.

## Sign-in, secrets, and containers

For HTTP basic auth, set `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` in the
environment, never as arguments. bobo sends them only to the URL's origin
and never prints them. Missing or rejected credentials exit `3`.

`-dump` never reads or writes the TUI's history file.

To leave pages for a person to read later, run `bobo -later URL...`. It
adds them to the TUI's tour and exits 0. It loads nothing.

As root, add `-no-sandbox`. `bobo -serve &` keeps a browser warm for `-dump`
calls and exits after 10 idle minutes. `-no-serve` forces a private browser.

## Paste into AGENTS.md or CLAUDE.md

```markdown
## Reading web pages
Use `bobo` for pages that need JavaScript. For static pages, use `curl`.
- Run `bobo -dump -json URL` and parse the JSON.
- For PDFs, use `-pages N-M` for a range and `-pdf-layout` to keep columns.
- Use `markdown` for page structure. Limit it with `-max-chars N` and resume with `-offset` set to `next_offset`.
- Shorten output with `-select CSS` or `-links-only`. Use `-wait-for CSS` for late content.
- Exit 4: retry once with `-wait-for CSS` or `-page`.
- Exit 5: stop. Do not get around the check.
- Exit 3: read stderr. Exit 2: fix the flags.
- Basic auth: use `BOBO_AUTH_USER` and `BOBO_AUTH_PASS`. Never print them.
- As root, add `-no-sandbox`.
```
