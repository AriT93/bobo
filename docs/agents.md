# Using bobo from an agent

bobo renders a page as text in headless Chromium. Use it for pages that need
JavaScript. For static pages, `curl` is faster (see `docs/agent-eval.md`).

`git:` URLs can inspect local commits, ranges, file history and diffs in read-only mode. Prefer `-json`. `URL` can be a local file. Markdown, Org, PDF, EPUB and source files and
URLs are converted to formatted text. JSON then has `doc_type`.
`-select` and `-links-only` shorten the output. `-page` shows the page view.

```sh
bobo -dump -json URL                      # one page, one JSON object
bobo -dump -format md URL                 # unwrapped Markdown with numbered links
bobo -dump -format html -select main URL  # the DOM after scripts, as HTML
bobo -dump -json -max-chars 4000 URL      # bound each body at a line boundary
bobo -dump -json -select 'main h2' URL    # only matching elements
bobo -dump -links-only URL                # numbered links: "N URL text"
bobo -dump -json -wait-for '#result' URL  # page that renders late
bobo -dump -json -archive auto URL        # try Wayback for failed or empty pages
bobo -dump -json URL1 URL2                # several URLs, one object per line
bobo -dump -json -urls-from FILE          # URLs from a file, or - for stdin
bobo -dump -json -pages 3-5 manual.pdf    # original pages 3 through 5
bobo -dump -json feeds:                  # unread feed entries
bobo -feeds                              # open subscriptions in the TUI
bobo -dump -json -max-age 1h URL          # reuse a recent disk snapshot
bobo -dump -json -offline URL             # read a disk snapshot of any age
bobo -dump -controls URL                  # numbered links and form controls
bobo -dump -json -do 'fill 2=rust; submit 2' URL  # fill a form, dump the result
```

## Output formats

### Experimental Notion export

`bobo -dump -notion URL` can create a page in a Notion data source. Set
`BOBO_NOTION_DATA_SOURCE` to its ID and `BOBO_NOTION_TOKEN` to an internal
connection token in the environment. The dump always asks for confirmation
before sending. `-dry-run` prints the request JSON without sending. The API
uses Notion-Version `2026-12-01` and server-side Markdown v2. This feature is
experimental; share only the intended data source with the connection.

`-format` requires `-dump`. It cannot be combined with `-json`.

- `plain` is the default. Text is wrapped at `-width`. `-links` appends
  the numbered link list.
- Human-readable terminal output removes terminal controls. Raw HTML and
  source exports keep their original bytes when stdout is redirected.
- `md` prints unwrapped Markdown. Links such as `[label][2]` use the
  numbers in JSON `links`. The definitions come at the end. For a
  Markdown document, it prints the original source.
- `html` prints the DOM after scripts ran, before Readability. It is not
  pretty-printed. With `-select`, it prints the outerHTML of each match,
  one per line. No match exits `4`. `-links` and `-links-only` exit `2`.
- `org` prints an Org document and saves it under `BOBO_EXPORT_DIR`. The
  saved path goes to stderr. It takes one URL. `-capture` also opens the
  file with `BOBO_EMACSCLIENT`.
- `obsidian` prints a Web Clipper shaped Markdown note. If `-vault` or
  `BOBO_OBSIDIAN_VAULT` is set, it also creates a note under the vault's
  `Clippings` folder (override with `-vault-folder` or
  `BOBO_OBSIDIAN_FOLDER`). Existing notes are never overwritten.

When the text is empty or wrong, `-format html` shows the DOM after scripts
ran. Read it to choose a `-select` selector. JSON has no HTML field.

## Narrow the output

- `-links-only` prints one `N URL text` line per link. With `-json`,
  `text` is empty. `markdown` and `links` are still filled. Link numbers
  match the full dump in the same view.
- `-select CSS` renders only matching elements. It always uses page view,
  so `mode` is `page`. Link numbers match `-dump -page`, so they can have
  gaps.
- `-wait-for CSS` waits for a selector, up to `-timeout`. It replaces the
  DOM stability wait, so `settled` is `true`. A timeout exits `3`. An
  invalid selector exits `2`. For a PDF or EPUB, bobo checks the converted text.

Neither `-links-only` nor `-select` works with `-format org`.

## Forms and controls

`-controls` lists the page's links and form controls with page view's
numbers. It uses page view. It reads the live page, never the cache.

```
[1] link "About this site" https://example.com/about
[2] text "Search" value="old"
[3] select "Lang" value="en" options=en,de
[4] checkbox "Agree" unchecked
[5] password "Secret"
[6] submit "Go"
```

The type is the input type, `select`, `textarea`, `button` or `link`.
Password values are never shown. `hidden` ends the line of a control with
no visible box. With `-json`, the object gains `controls`.

`-do 'ACTIONS'` loads the page, runs the actions in order in one browser
session, then dumps the final page with the other flags. Separate actions
with `;`. Write `\;` for a literal semicolon.

| Action | Effect |
|---|---|
| `fill N=TEXT` | Replace the text of field N. Password fields refuse. |
| `select N=VALUE` | Choose an option by value, else by label. |
| `check N`, `uncheck N` | Set a checkbox. `check` also picks a radio button. |
| `click N` | Click control N, or open link N. |
| `submit N` | Submit the form that owns control N. |
| `wait CSS` | Wait up to `-timeout` for a selector. |
| `waitnav [DURATION]` | Wait for the next main-frame navigation, or for a popup to open or close. The default is `-wait-login` (`2m`). |

Each number refers to the page as it is when its action runs. After a
click or submit that opens a new page, use that page's numbers. A
malformed action, an unknown number or a wrong control type exits `2`,
and the error quotes the action. A `wait` timeout exits `3`.

`waitnav` is for sign-in pages that go on by themselves, such as an Okta
push page after approval. A timeout exits `3`.

When a `click` or `submit` opens a popup, the next actions apply to the
popup until it closes. Then they apply to the page that opened it. bobo
follows one popup level. A nested popup prints
`bobo: popup ignored: a popup opened another popup` to stderr.

Links to other apps (`com-okta-authenticator:`, `msauth:` and so on) are
not followed. stderr gets `bobo: app link: SCHEME:...` with the scheme and
host or the first 40 characters, never the query. A page that is refused
access to this computer prints `bobo: ORIGIN wants to reach apps on this
computer (Okta FastPass); add it to [sso] local_access to allow it`.

Nothing carries over between calls. Each `-do` starts with a fresh page,
without cookies unless you pass `-profile`. `-do` takes one URL. It
cannot be combined with `-offline`, `-archive` or `-format org`.

## JSON fields

`-dump -json` prints one object. With several URLs, it prints one object
per line, in input order.

| Field | Meaning |
|---|---|
| `url` | The URL as asked, after input normalization. |
| `final_url` | The URL after rewrites and redirects. |
| `title`, `byline` | Strings. Empty when unknown. |
| `mode` | `reader` or `page`. |
| `text` | Plain lines joined by `\n`, at `-width`. Empty with `-links-only`. |
| `links` | Array of `{"n", "url", "text"}` in render order. `[]` when none. |
| `elapsed_ms` | Browser load time in milliseconds. |
| `http_status` | Status of the main response. `0` when unknown. |
| `settled` | `false` if the page still changed at the end of the wait. |
| `blocked` | Present only as `true` on a bot check. |
| `error` | On an empty HTTP 401, 403, 429 or 451 response, the refusal reason. The command exits 4, or 5 when it is a bot check, and includes `http_status`. |
| `next_url`, `prev_url` | Resolved pagination URLs. Each is omitted when absent. |
| `archived_from` | The original URL, when a Wayback snapshot was used. |
| `archive_timestamp` | The snapshot time in UTC, `YYYYMMDDhhmmss`. |
| `site_rule` | The matching rule's `match` or `match_url`. Omitted when no rule matched. |
| `markdown` | The same body as `-format md`. |
| `excerpt`, `site_name`, `lang` | From Readability. Empty when unknown. |
| `published_time` | RFC 3339 time from Readability. Empty when unknown. |
| `word_count` | Words in the full rendered text. |
| `est_tokens` | UTF-8 bytes of the full Markdown divided by four, rounded down. |
| `truncated` | Present only as `true` when either body has more lines. |
| `total_chars` | Characters in the full Markdown. |
| `next_offset` | Offset of the next Markdown chunk. Present when there is more. |
| `text_next_offset` | Offset of the next text chunk. Present when there is more. |
| `canonical_url` | Resolved `<link rel="canonical">`. Omitted when absent. |
| `feeds` | Array of `{"url", "title", "type"}` for RSS, Atom and JSON Feed links. `[]` when none. |
| `doc_type` | `markdown`, `org`, `pdf`, `source`, `man` or `diff` for a converted document. Omitted for HTML. |
| `source_lang` | Language of a source document, such as `go`. |
| `chapters` | Number of readable EPUB chapters. |
| `language` | EPUB language when supplied. |
| `pages` | Total page count of a PDF, even with `-pages`. |
| `cached` | Present only as `true` on a disk cache hit. |
| `fetched_at` | Original capture time, UTC, RFC 3339. |
| `controls` | With `-controls`: array of `{"n", "type", "label"}`, plus `url` for links, `value`, `checked`, `options` (`{"value", "label"}`) and `hidden` when they apply. |
| `diff` | For `doc_type: "diff"`, an object with `files`. Each file has `old_path`, `new_path`, `status`, `added`, `deleted`, `generated`, and `hunks`; each hunk has `header`, `old_start`, `old_lines`, `new_start`, and `new_lines`. |
| `pr` | Present for pull request dumps: `title`, `state`, `author`, `base`, `head`, `commits`, and `versions`. Commit and version entries contain a forge `url` and readable `label`. |

Pagination, the canonical URL and feeds come from the full document. They
are available with `-select` and `-links-only`. For a document, `-page`
returns the source text.

In a multi-URL run, a failed URL gives `{"url", "error"}`, plus
`site_rule` when a rule matched. The run continues.

## Page through long output

Use `-max-chars N` to keep complete lines within N Unicode code points per
body. A single line longer than N is split after its last space within N,
or at N when it has none. For the next call, use the same URL and flags with
`-offset K`. An offset inside a line rounds down to that line's start, except
inside a line longer than N, where it is used as is.

- For plain or Markdown output, take K from the final `[truncated: N of M chars; next -offset K]`
  line. bobo adds a line break before that line, so it is always on its
  own line. Remove the line and the line break before it, then
  concatenate.
- For JSON, follow `next_offset` for `markdown` or `text_next_offset` for
  `text`. Each field has its own cursor. `truncated` appears when either
  field has more lines. `total_chars` is the full Markdown character count.

Increase the cap if the cursor stays at the same offset. The next line is
longer than the cap. Links and metadata describe the full page or
selection, so a Markdown chunk can be resolved using the JSON links.

Paging works for plain, Markdown, HTML and JSON dumps. The cap must be
positive and the offset nonnegative.

## Documents, PDFs and EPUBs

A local `.md`, `.markdown`, `.mdown` or `.org` file is read without
Chromium. A remote document is detected by its content type. Site rules
do not apply to documents. Plain and JSON text show formatted Markdown and
Org at `-width`, without ANSI escapes. For Markdown files, `-format md`
returns the original source.

`man:NAME` and `man:NAME(SECTION)` dump a man page, as do local man page
files. They need `mandoc` or `groff`; without either the dump exits `3`.

EPUBs report `doc_type: "epub"`, `chapters` and the book language when available.

PDFs add `doc_type: "pdf"` and `pages`, the total number of pages. Use
`-pages N` or `-pages N-M` to limit extraction. Page markers keep the
original page numbers. A bad range or `-pages` on a non-PDF exits `2`.
Install Poppler (`poppler-utils` on Linux or `brew install poppler` on
macOS). Missing Poppler exits `3`. Use `-pdf-layout` to keep columns in
tables. The size limit is 100 MiB.

Diff and patch files (`.diff`, `.patch`) render document changes as prose
with word-level markers and code changes with added and removed line markers.
`-dump` prints the readable view, and
`-dump -json` includes the structured `diff.files` data above. A diff piped
to `bobo -dump` works as stdin input. In the interactive view, `]]` and `[[`
move between files, `}` and `{` between hunks, `F` filters the file list,
`s` toggles split/unified layout, and `W` hides or shows whitespace-only
changes. Document files retain `added` and `deleted` line counts and also
include `added_words` and `deleted_words` in `diff.files`. `[diff] palette =
"blue-orange"` selects the alternate colors; `[diff] prose = false` restores
line diffs for documents.

## Cached and offline dumps

A normal dump fetches the page and saves eligible captures. Use `-max-age`
to reuse recent captures, or `-offline` for a cache-only dump. A cache hit
renders the saved page without opening a Chromium context. It goes through
the same site rules, archive fallback, `-format` and paging as a fresh
load.

HTML pages are cached as the captured DOM. Markdown, Org and source code
documents fetched over http(s) are cached as source text and converted
again. PDFs, EPUBs and local files are never cached. An offline miss exits `3` with
`not in cache`. Use `-no-cache` to turn off reads and writes. Profile
sessions and HTTP-authenticated pages are excluded. A `-wait-for` reuses
only a snapshot taken with the same selector.

## Wayback fallback

`-archive auto` tries Wayback after a failed load, HTTP 404 or 410, or an
empty render. `-archive always` goes straight to Wayback. The default is
`off`. `-archive` cannot be combined with `-offline`.

A snapshot adds `archived_from` and `archive_timestamp` to the JSON. If
auto finds no snapshot, stderr reports `no archived copy`. The live
result or error stands. These lookups send the URL to the Wayback Machine.

## Several URLs

`bobo -dump URL1 URL2` or `-urls-from FILE` loads pages one after another
in one browser. `-urls-from -` reads stdin, one URL per line. Blank lines
are ignored. It cannot be combined with URL arguments.

Arguments form a batch only when each is a URL, file or host. Otherwise
they are the words of one search. Without `-json`, a `=== URL ===` line
comes before each page.

## Warm browser daemon

`bobo -serve &` starts Chromium once and answers `-dump` calls over a Unix
socket. Each call then costs the page load, not the browser start.
`-dump` uses the daemon when its socket answers. `-no-serve` skips it.
The daemon exits after `-serve-idle` with no requests (default `10m`).

- The socket is `$XDG_RUNTIME_DIR/bobo/bobo.sock`, else
  `$XDG_STATE_HOME/bobo/run/bobo.sock`. The directory is mode 0700.
- The daemon refuses other users. The client checks the daemon's user too.
- Each live fetch gets a fresh browser context.
- `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` travel with one request. The
  daemon does not keep them.
- Basic auth credentials require HTTPS except for loopback. `BOBO_AUTH_ORIGINS`
  is a comma-separated list of exact origins (`https://host[:port]`) that
  extend credential approval to other batch origins. Listing an exact
  `http://` origin also permits Basic auth there; use this only when the
  transport is trusted. Redirects never add an origin to this list.
- A daemon serves only the `-engine` it was started with. A dump that asks
  for another engine uses a private browser.
- `-chrome`, `-no-sandbox` and `-log` apply to `-serve`, not to the calls
  it serves.
- `-profile` and `-format org` never use the daemon.
- `-dump` does not start the daemon.

Output and exit codes match a private browser.

## Exit codes

| Code | Meaning | Reaction |
|---|---|---|
| 0 | Success | Use the output. |
| 2 | Usage error | Fix the flags. The same call fails again. |
| 3 | Load failure, `-wait-for` timeout, offline cache miss, or other error | Read stderr. For a timeout, retry once with a longer `-timeout`. |
| 4 | No visible content, including an empty HTTP 401, 403, 429 or 451 refusal | For a refusal without a bot check, read the error for the HTTP status. With the bobo engine, try `-engine chrome` if suggested. |
| 5 | Bot check, including an empty HTTP refusal identified as a bot check | Stop. Do not retry or work around it. |

A multi-URL run exits `3` if any URL failed, else `4` if any had no content.

## Config file and search keywords

`bobo -dump -json 'wk: typewriter'` searches Wikipedia. Built-in keywords
are `ddg`, `wk`, `gh`, and `go` (pkg.go.dev). The user's config file
(`~/.config/bobo/config.toml`) can add keywords and change defaults such
as `width`. Flags always win. Add `-config none` for output that does not
depend on that file. `bobo -print-config` shows the values in use. See
[config.md](config.md).

`-center`, `BOBO_CENTER`, and `general.center` apply to interactive reading.
Dump text uses `-width`.

The first matching `[[site]]` entry can rewrite the URL, change the view
or wait, and filter content. Explicit `-page`, `-select`, `-wait-for`,
and `-settle` override the corresponding settings. To use the DOM
stability wait for a site with `wait_for`, pass `-wait-for=` or an
explicit `-settle`.

## Sign-in, secrets, and containers

For the bobo engine, a person can run `bobo -engine bobo -login URL`.
Closing the borrowed browser copies cookies and the starting origin’s
local storage into the bobo profile. Use `bobo -engine bobo -dump -profile default URL`
with that profile. Session cookies last for the first engine session.
Keep the profile private, including any pending `login.json`.

A person can run `bobo -login URL` to sign in in visible Chrome. Close
Chrome, then use `bobo -dump -profile default URL` to load a page with
that session. If `-login` used a custom profile, pass that directory to
`-profile` when dumping. The warm daemon keeps its own temporary profile.
If a one-shot `-dump` finds that another local process holds the configured
persistent profile, bobo uses a temporary profile and prints a stderr note;
signed-in pages then load signed out. An explicit `-profile DIR` or
`-profile default` instead fails fast. Close the other bobo or pass
`-profile ""` to choose a temporary profile yourself.

Password manager login is available through `, a p` in the TUI. See
[Password managers](guide.md#password-managers).

For HTTP basic auth in unattended dumps, set `BOBO_AUTH_USER` and
`BOBO_AUTH_PASS` in the environment, never as arguments. bobo sends them
only to the requested origin, requires HTTPS outside loopback, and never
prints them. A batch defaults to its first origin; list other exact origins
in comma-separated `BOBO_AUTH_ORIGINS` to authorize them. To permit plain
HTTP, list that exact `http://` origin there. Missing or rejected credentials
exit `3`.

`-dump` never reads or writes the TUI's history file.

To leave pages for a person to read later, run `bobo -later URL...`. It
adds them to the TUI's tour and exits 0. It loads nothing.

Run bobo as a non-root user so Chromium can use its sandbox. bobo refuses
to start Chromium as root unless you explicitly pass `-no-sandbox`; that
flag disables Chromium's sandbox and should only be used in a trusted,
isolated environment. Persistent profile directories must be owned by the
current user; bobo makes them private (mode 0700). Diagnostic logs are private files
(mode 0600) and retain at most 1 MiB per bobo process.

## Paste into AGENTS.md or CLAUDE.md

```markdown
## Reading web pages
Use `bobo` for pages that need JavaScript. For static pages, use `curl`.
- Run `bobo -dump -json URL` and parse the JSON.
- For PDFs, use `-pages N-M` for a range and `-pdf-layout` to keep columns.
- Use `markdown` for page structure. Limit it with `-max-chars N` and resume with `-offset` set to `next_offset`.
- Shorten output with `-select CSS` or `-links-only`. Use `-wait-for CSS` for late content.
- Forms: list controls with `-controls`, then run `-do 'fill N=TEXT; submit N'` in one call.
- Exit 4: retry once with `-wait-for CSS` or `-page`.
- Exit 5: stop. Do not get around the check.
- Exit 3: read stderr. Exit 2: fix the flags.
- Basic auth: use `BOBO_AUTH_USER` and `BOBO_AUTH_PASS`. HTTPS is required
  outside loopback; use exact `BOBO_AUTH_ORIGINS` entries for other batch
  origins or an explicitly approved plain HTTP origin. Never print secrets.
- Run as a non-root user. As root, bobo refuses to start Chromium unless `-no-sandbox` is explicit; that disables Chromium's sandbox.
```
