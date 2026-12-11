---
name: bobo
description: Use bobo to read a web page, docs, an article, a PDF or a man page as text; follow links; fill a simple form; or inspect a JavaScript-rendered page. Do not use it for APIs that return JSON (use curl), or sites that need the user's login unless a bobo profile is configured.
---

# Read web pages with bobo

Use `bobo -dump` for terminal-friendly page text. It runs JavaScript and uses
reader mode by default. Use `curl` for JSON APIs. For a site that requires the
user's login, use it only when they have configured a bobo profile; pass
`-profile DIR` on each request.

## Read a page

```sh
bobo -dump https://example.com
bobo -dump -format md https://go.dev/doc/
bobo -dump -json https://example.com
bobo -dump -select 'main h2' https://go.dev/doc/
bobo -dump -wait-for main https://go.dev/doc/
```

Plain text is the default. Markdown is unwrapped and keeps numbered links.
JSON includes `text`, `markdown`, `links`, metadata and the final URL. Use
`-select CSS` to render matching elements in page view. Use `-wait-for CSS`
when content appears late; a timeout is exit 3.

## Follow links

```sh
bobo -dump -links https://example.com
bobo -dump -links-only https://example.com
bobo -dump -do 'click 1' https://example.com
```

Choose a numbered link from the output (or the `links` array in JSON), then
use `-do 'click N'` to follow it, or dump its URL in a new call. Link 1 on
example.com points to `https://iana.org/help/example-domains`.
Link numbers refer to the current view; with `-select`, use the numbers from
that selected view.

## Long pages and documents

```sh
bobo -dump -max-chars 4000 https://go.dev/doc/
bobo -dump -max-chars 4000 -offset 4000 https://go.dev/doc/
bobo -dump -pages 1 https://www.w3.org/WAI/ER/tests/xhtml/testfiles/resources/pdf/dummy.pdf
bobo -dump man:ls
bobo -dump 'man:printf(3)'
```

For plain or Markdown output, take the next offset from the final
`[truncated: ...; next -offset K]` line. For JSON, use `next_offset` for
Markdown or `text_next_offset` for text, with the same flags and URL. PDFs
need Poppler; `-pages N-M` extracts an inclusive page range. Man pages need
`mandoc` or `groff`.

## Forms

List control numbers and types before acting. On the example form, control 1
is the customer name field:

```sh
bobo -dump -controls https://httpbin.org/forms/post
bobo -dump -do 'fill 1=Ada' https://httpbin.org/forms/post
```

Use the actual number and type reported by `-controls`. Actions include
`fill N=TEXT`, `select N=VALUE`, `check N`, `uncheck N`, `click N` and
`submit N`; separate actions with `;`. A submit can send data to the site.
Never use `fill` on a password field; bobo refuses it. Each `-do` starts a
fresh page, so it does not reuse cookies unless `-profile DIR` is given.

## JavaScript, cache and repeated fetches

```sh
bobo -dump -format html -select main https://go.dev/doc/
bobo -dump -archive auto https://example.com
bobo -dump https://example.com
bobo -dump -offline https://example.com
bobo -serve
```

HTML shows the captured DOM after scripts run; inspect it to choose a selector
when extracted text is missing. `-archive auto` tries Wayback after a failed,
404, 410 or empty load. A normal dump saves eligible page captures;
`-offline` reads only a cached capture and exits 3 on a cache miss. PDFs and
local files are not cached. For many fetches, start `bobo -serve` in its own
terminal; subsequent `-dump` calls reuse its warm browser. Stop it when done
with Ctrl-C. `-later URL` only adds the URL to the owner's read-later queue;
agents should not use it as a fetch command.

## Exit codes

- `0`: success; read the output.
- `2`: usage error; correct the flag, value or combination.
- `3`: load failure, selector wait timeout, offline cache miss or other
  error; read stderr and fix the underlying issue before retrying.
- `4`: no visible content or no selector match; inspect the URL/selector,
  then try a relevant `-wait-for CSS` or `-select CSS` once.
- `5`: bot check. Stop and tell the user. Never retry to get around it.
