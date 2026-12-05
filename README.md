# bobo

A keyboard-driven terminal browser that opens pages in reader mode.
JavaScript runs by default in headless Chromium. Readability extracts
the article. A page view keeps navigation and link lists for search
results and indexes.

Built for the writerdeck (Ubuntu Server + kmscon), and also for
multiplexer panes and SSH sessions. No display server is needed.

## Requirements

- Go 1.26+
- Chromium or Google Chrome. Auto-detected, or set `BOBO_CHROME`, or
  pass `-chrome PATH`. Chrome Headless Shell also works.
- For PDF support on the Linux deck, install `poppler-utils`
  (`sudo apt install poppler-utils`). On macOS, run `brew install poppler`.

## Build and run

```sh
go build -o bobo .
./bobo https://go.dev/blog/go1.22
./bobo                       # start empty, press o to open
./bobo rust borrow checker   # anything that isn't a URL or file is a search
./bobo -dump -links URL      # render to stdout, no TUI
./bobo -dump -format md URL  # unwrapped Markdown with numbered link references
./bobo -dump -format html URL  # the DOM after scripts, as HTML
./bobo -dump -links-only URL # only the numbered links
./bobo -dump -select 'main h2' URL  # only matching elements
```

Smoke test that JavaScript runs (prints `JS_OK`):

```sh
./bobo -dump -page 'data:text/html,<p id=x>before</p><script>document.getElementById("x").textContent="JS_OK"</script>'
```

Run as root (e.g. in a container) with `-no-sandbox`.

On Ubuntu 23.10 and later, install Chrome or Chromium from a package
(`google-chrome-stable` .deb, or the `chromium` snap). A Chrome for Testing or
Headless Shell build unpacked into your home directory has no AppArmor profile
and fails with "No usable sandbox!". Measured deck performance is in
`docs/linux-checks.md`; `scripts/measure.sh` reproduces it.
Browser diagnostics go to `-log FILE` or `$BOBO_LOG`; they are
discarded otherwise so they cannot corrupt the screen.

## Markdown and Org

bobo renders Markdown and Org documents as formatted pages, with
headings, lists, tables, code blocks and numbered links.

```sh
./bobo README.md
./bobo ~/Documents/org-roam/some-note.org
./bobo -dump -json https://raw.githubusercontent.com/OWNER/REPO/main/README.md
```

A local `.md`, `.markdown`, `.mdown` or `.org` file is read directly,
up to 20 MiB, without Chromium. A remote page is a document when its
response is `text/markdown`, `text/x-markdown`, `text/x-org` or
`text/org`, or `text/plain` with one of those extensions. Chromium
still loads it, so cookies, `-profile` and basic auth apply. bobo
takes the response body from Chromium. A page served as HTML stays
HTML, such as a README on github.com.

Documents skip Readability: the whole document is shown. `r` switches
to the source text and back. `-dump -page` prints the source.
`-dump -format md` of a Markdown document prints its original source.
Site rules apply to web pages only, not to these documents.

Markdown follows GitHub rules: tables, task lists, strikethrough and
autolinks. YAML front matter is hidden; its `title` and `author` become
the title and byline. Raw HTML is shown as text.

In Org, `#+title` is the title, `#+author` the byline, and `#+filetags`
appear under the title. Property drawers are hidden. `#+INCLUDE` does
not read files. `file:` links open the linked file in bobo, so you can
browse a notes folder. An `id:` link in a local file opens the `.org`
file under the same directory that has that `:ID:` property (first 5000
files, scanned once per run). Unresolved `id:` and `roam:` links show
as text. LaTeX shows as source.

## Emacs

`contrib/emacs/bobo.el` reads pages in an Emacs buffer (`M-x bobo`), with
link buttons, history, `browse-url` integration and org-roam capture. It
calls `bobo -dump -json` and needs Emacs 29+. See `contrib/emacs/README.md`.

## Packages

On macOS, run `./packaging/macos/build-pkg.sh` with Go 1.26+ and the
Xcode Command Line Tools installed. It builds a universal Apple Silicon
and Intel installer at `dist/bobo-<version>.pkg`, plus the universal
binary at `dist/bobo-<version>`. The installer requires macOS 12 or later
and installs `/usr/local/bin/bobo`. Google Chrome or Chromium must be
installed separately.

The version comes from `git describe --tags --always --dirty`, with a
leading `v` removed (fallback `0.0.0-dev`). Installer receipts use the
numeric `major.minor.patch` prefix, or `0.0.0` for untagged builds; the
binary reports the full version.

Set both `BIN_SIGN_IDENTITY` (Developer ID Application) and
`PKG_SIGN_IDENTITY` (Developer ID Installer) to sign with hardened runtime
and produce a signed installer. Otherwise the script builds unsigned.
Notarization is a separate release step; example `xcrun notarytool` and
stapling commands are in the build script.

The build verifies both architectures, lists and expands the package,
and runs the binary with `-version`; it does not install the package.
To uninstall an installed copy, run
`sudo ./packaging/macos/uninstall.sh`. This removes the binary and forgets
the `org.turetzky.bobo` receipt.

## Agents

Coding agents can use bobo. [docs/agents.md](docs/agents.md) has command
patterns, exit codes, and a block for AGENTS.md or CLAUDE.md.

## Keys

| Key | Action |
|---|---|
| `o` / `O` / `ctrl+l` | Open URL (`O`, `ctrl+l` prefill the current URL); up/down or tab pick a history match |
| `H`, backspace / `L` | Back / forward (cached, no reload) |
| `R` / `r` | Fetch a fresh copy (online) / toggle reader and page view (a site rule can limit the view to selected elements; Markdown, Org: formatted and source) |
| `A` | Open the closest Wayback copy of the selected link or current page |
| `j k`, arrows | Scroll a line |
| space / `b` | Page down / up |
| `ctrl+d` / `ctrl+u` | Half page |
| `g` / `G` | Top / bottom |
| `+` / `-` / `=` | Widen / narrow by four columns / reset to the startup width |
| `c` | Toggle the centered text column |
| `tab` / `shift+tab` (`]` `[`) | Select next / previous link or control |
| `]]` / `[[` | Follow the document’s next / previous page or jump to a PDF page heading |
| enter | Open the selected link or control |
| `f` or a digit | Follow by number or filter by link text or URL |
| `E` | Export current view as Org, with publication date and site when known |
| `C` | Export as Org and open it in Emacs (needs `BOBO_EMACSCLIENT`) |
| `\` | Toggle the source view of the captured DOM (see Page source) |
| `S` | Save the captured DOM as HTML; asks for the path |
| `y` | Copy selected link or page URL (OSC 52) |
| `i` | Page info and feeds; in it, `y` or `s` then a number copies or subscribes to a feed |
| `t` | Queue links to read later: `3`, `3-5`, `3,7` or `*` (see Tour) |
| `.` | Open the next tour item and remove it from the tour |
| `x` | Open selected link or page URL with `$BOBO_OPENER` (see below) |
| `\|` | Pipe the view, or the visual selection, to a shell command |
| `!` then `1`–`9` | Run a command from `[commands]` in the config file |
| `v` / `V` | Start character / whole-line visual selection; repeat or Esc cancels |
| `h j k l`, `w b e`, `0 $` | Move visual cursor by character, line, word, or to line edges |
| `gg` / `G`, `ctrl+d/u`, `/` | Extend selection to top/bottom, by half page, or via find |
| `y` / `Y` / `M` in visual mode | Yank text / Org quote / Markdown quote (OSC 52) |
| `a` in visual mode | Append the selection as an Org quote to the inbox file (see Org inbox) |
| `P` | Log in with 1Password (see below) |
| `/`, `n`, `N` | Find, next, previous |
| `?` / `q` | Help / quit |

## Reading width

The interactive text column starts at `-width` (80 by default).
Use `+` and `-` to adjust it between 40 columns and the pane width.
Narrower panes use their full width. `=` restores the startup width.
bobo keeps your place when the text reflows and clears any visual selection.
Wide tables can extend past the text column to the right.

Use `-center`, `BOBO_CENTER=1`, or `center = true` under
`[general]` to start with centered text. `c` toggles it while reading.
`-center=false` overrides the environment and config. Centering applies
to the interactive view.

## Pagination and link filtering

A single `]` or `[` selects a link immediately. Repeat the same bracket
within 500 ms to follow the document’s next or previous page. bobo looks
for head link relations, then anchor relations, class or ID, and finally
labels such as “Next page” or “Previous”. Within each step it prefers a
URL on the same origin. Pagination works in reader and page views.

For PDFs, `]]` and `[[` jump between page headings. The status line shows
the document's page count.

Press `f` and type a link or control number, or type text to filter the
list by a case-insensitive substring of the label or URL. Tab and Down
select the next match. Shift+Tab and Up select the previous match.
Enter opens the selected match, even when only one matches. Esc cancels.

## History

bobo remembers the pages you open in the TUI and where you stopped
reading. The file is `$XDG_STATE_HOME/bobo/history.tsv` (default
`~/.local/state/bobo/history.tsv`), mode 0600 in a 0700 directory. Each
line is `unix_ts<TAB>url<TAB>title<TAB>line<TAB>anchor`. Past 5000 lines,
bobo keeps only the newest line per URL when it starts.

- `o`: as you type, up to 8 history matches appear below the prompt,
  newest first. Every word must appear in the title or URL. Up/down or
  tab select one; enter opens it, or the typed text when none is selected.
- Reopening a page jumps to where you left it. The status line shows
  `resumed at 42%`. The position is found by its text, so it survives a
  change of width. `g` goes to the top.
- `bobo -history` prints `time URL title`, newest first. `bobo -history-clear`
  deletes the file.

Privacy:

- Only pages opened in the TUI are recorded. `-dump` never reads or writes
  history.
- URLs with a user name or password (`https://user:pw@host/`) are never
  recorded.
- `-private` or `BOBO_PRIVATE=1` turns history off: nothing is read or
  written. `-private=false` overrides the variable.

## Tour

The tour is a read-later queue. Queue links now and read them one by one
later, oldest first. The file is `$XDG_STATE_HOME/bobo/tour.tsv` (default
`~/.local/state/bobo/tour.tsv`), mode 0600 in a 0700 directory.

- `t` asks for links: a number (`3`), a range (`3-5`), a list (`3,7` or
  `1 4-6`), or `*` for every link on the page. The status line shows
  `queued 3 (tour: 7)`. A URL already in the tour is not added again.
  Form controls are skipped.
- `.` opens the next item and removes it from the tour. The status bar
  shows `tour 7` while the tour is not empty.
- `bobo -later URL...` adds URLs and exits. `bobo -later -urls-from FILE`
  reads one URL per line (`-` for stdin).
- `bobo -tour` starts the TUI at the next item.
- `bobo -tour-list` prints `URL title`, next first. `bobo -tour-clear`
  deletes the file.

Each change is one appended line, so `-later` can add items while the TUI
runs. URLs with a user name or password are not queued. `-private` does
not affect the tour: you add to it on purpose.

## Selecting and pasting text

`v` or `V` starts at the first character of the first visible body line.
The highlighted selection includes the cursor character; the cursor is
underlined. Move backward or forward with the visual keys above. `y`, `Y`,
or `M` copies and exits visual mode, reporting the format and character
count. Org and Markdown quotes include the page title and source URL.
Copies use the document's plain text, with its displayed line breaks and
no terminal escape codes. Numbered link markers are removed by default;
start bobo with `-yank-markers` to retain them. A document rerender (such
as a resize or view change) clears the selection.

Bracketed paste inserts at the cursor in URL, find, form, and authentication
text prompts. Newlines become spaces in single-line fields; textareas keep
newlines. With no prompt open, pasting an absolute `http://` or `https://`
URL opens it and reports the URL in the status line. Other text produces a
hint to open a text prompt first.

## SSH and tmux

bobo works over SSH with no display. It does not need `DISPLAY` or
`WAYLAND_DISPLAY`.

`y` copies with OSC 52, so the text goes to the clipboard of the terminal
you connect from. Inside tmux, tmux must pass the sequence on. Add this to
`tmux.conf`:

```
set -g set-clipboard on
```

Without it, the status line warns that the copy may not reach your
terminal. bobo checks the setting once, on the first copy in a session.

## Page forms

In page view (`r`), controls share the link numbering. Select one with
Tab or its number and press Enter. Text inputs open a prefilled editor:
Enter fills and submits; Ctrl+S fills without submitting. Password and
recognized credential fields start empty, and passwords are masked.
Textareas accept newlines; use Ctrl+Enter to submit or Ctrl+S to fill only.
Select controls open an option picker (arrows, Enter); checkboxes, radio
buttons, and buttons activate on Enter. Esc cancels editing.

Actions refresh the page, adding history when the URL changes. Reload (`R`)
before using controls on a cached history page or a replaced document.

## Search

Input that is not a URL, file, or host becomes a search. The default
engine is the DuckDuckGo HTML endpoint, which works without JavaScript.
Pick another engine with `-search URL`, `$BOBO_SEARCH`, or `default`
under `[search]` in the config file (see Configuration). The value must
be an absolute `http` or `https` URL with exactly one `%s`, which is
replaced by the URL-escaped query. An invalid value is a usage error
(exit `2`).

```sh
./bobo -search 'https://html.duckduckgo.com/html/?q=%s' rust borrow checker
BOBO_SEARCH='https://search.example.org/search?q=%s' ./bobo go generics
./bobo -search 'https://search.brave.com/search?q=%s' rust borrow checker
```

A SearXNG instance usually exposes `/search?q=%s`. Use the address of
your own instance, or a public one you trust. Brave Search uses
`https://search.brave.com/search?q=%s`. Search result pages can change
or add bot checks, so check an engine with `-dump` before relying on it.

Google search does not work from headless Chromium. Google returns an
"unusual traffic" check page to automated browsers. bobo does not try to
get around that check. If a page looks like a bot check, bobo shows a
status hint suggesting another engine.

## Search keywords

Type `NAME: query` to search one site. `wk: typewriter` searches
Wikipedia. `wk:` alone opens the site. This works in the `o` prompt, on
the command line, and with `-dump`. The space after the colon is
required, so `wk:typewriter` is a normal search.

| Keyword | Searches |
|---|---|
| `ddg` | DuckDuckGo (HTML) |
| `wk` | English Wikipedia |
| `gh` | GitHub |
| `go` | pkg.go.dev |

Only configured names are keywords, so `http:`, `mailto:` and
`host:port` are never taken as keywords. Add, change or remove keywords
in the config file.

```sh
./bobo wk: typewriter
./bobo -dump -json 'go: chromedp'
```

## Configuration

bobo reads `$XDG_CONFIG_HOME/bobo/config.toml`
(`~/.config/bobo/config.toml` by default). The file is optional. Pick
another file with `-config PATH` or `$BOBO_CONFIG`. `-config none`
turns the file off.

A flag beats an environment variable, which beats the config file,
which beats the default. `bobo -print-config` prints the values in use
and where each came from, then exits.

An invalid value in the file is a usage error (exit `2`); the message
names the file and the key. An unknown key prints a warning and is
ignored. A leading `~/` in `profile`, `export_dir` and `inbox` means your home
directory.

Full example (also in `contrib/config.example.toml`):

```toml
# bobo config file. Copy to ~/.config/bobo/config.toml
# ($XDG_CONFIG_HOME/bobo/config.toml). Every key is optional.
# A flag beats an environment variable, which beats this file.
# Run `bobo -print-config` to see the values in use and where each came from.

[general]
images = "auto"        # auto, on, or off; -images, $BOBO_IMAGES
colors = "auto"        # auto, truecolor, 256, 16, or none; -colors, $BOBO_COLORS
width = 80             # maximum text width; -width
center = false         # center the interactive text column; -center / BOBO_CENTER
profile = ""           # cookie directory, "default", or "" for none; -profile
export_dir = "~/org/web"   # where E and -format org save; $BOBO_EXPORT_DIR
emacsclient = "emacsclient" # command for C and -capture; $BOBO_EMACSCLIENT
pdf_layout = false     # keep PDF columns; -pdf-layout, $BOBO_PDF_LAYOUT
opener = "xdg-open"    # command for x; $BOBO_OPENER
subscribe = ""         # command for s in page info, feed URL in $1; $BOBO_SUBSCRIBE_CMD
inbox = "~/org/inbox.org"   # where visual-mode a appends; $BOBO_INBOX
inbox_via_emacs = false     # append through emacsclient --eval

[search]
# Input that is not a URL, file, or host. One %s gets the query.
default = "https://html.duckduckgo.com/html/?q=%s"   # -search, $BOBO_SEARCH

[search.keywords]
# Type "wk: typewriter" to search Wikipedia. "wk:" alone opens the site.
# Built in: ddg, wk, gh, go. Set one to "" to remove it.
so = "https://stackoverflow.com/search?q=%s"
mdn = "https://developer.mozilla.org/en-US/search?q=%s"
gh = ""

[cache]
max_age = "30m"        # reuse disk snapshots this long (default 1h in the TUI, 0 for -dump); -max-age, $BOBO_MAX_AGE
max_size = "200MB"     # evict the oldest snapshots above this size; $BOBO_CACHE_MAX_SIZE

[commands]
# Press ! and the digit. input is text (the view), selection, or none.
# {url}, {title}, and {file} (a temp file with the input) are quoted for sh.
1 = { name = "speak", run = "piper -m en_US-amy-medium --output-raw | aplay -r 22050 -f S16_LE", input = "selection" }
2 = { name = "mpv", run = "mpv {url}", input = "none" }
3 = { name = "edit", run = "${EDITOR:-vi} {file}", interactive = true }
```

### Per-site rules

Add `[[site]]` tables to `config.toml` to set how a site loads and renders.
The first matching table wins. Use `match` for a hostname and its
subdomains, or `match_url` for a Go regular expression on the full URL.
Host matching ignores case and port.

```toml
[[site]]
match = "reddit.com"
rewrite = ['^https://(www\.)?reddit\.com/(.*)$', 'https://old.reddit.com/$2']
view = "page"
wait_for = "div.thing"
settle = "500ms"
select = "div.sitetable"
strip = [".promoted", "#sidebar"]
```

- `rewrite` replaces the first regex match. Use `$1` or `${name}` for
  captures. The result must be an absolute HTTP or HTTPS URL without
  credentials. bobo evaluates the rule once, before redirects.
- `view` starts the page in `reader` or `page` view. `select` keeps only
  matching CSS elements in page view, as `-select` does.
- `strip` removes matching elements before extraction and pagination.
- `wait_for` waits for a CSS selector in the loaded page, up to
  `-timeout`. It replaces the DOM stability wait. `settle` sets the
  stability window when there is no wait selector and accepts `0s`.

Explicit `-page` (including `-page=false`), `-select`, `-wait-for`, and
`-settle` take precedence over the corresponding rule settings.
`-settle` also takes precedence over a rule's `wait_for`. With
`-wait-for=`, bobo uses the stability wait.

The TUI shows `[rule: …]` in the status line. Dumps and the warm daemon
apply the same rules. Copy entries from
[contrib/sites.example.toml](contrib/sites.example.toml) to opt in.

## Shell commands

`|` asks for a command and runs it with `sh -c`. The command gets the
view's plain text on stdin, or the visual selection when one is active.
`$BOBO_URL` and `$BOBO_TITLE` hold the page URL and title. The command
runs in the background, so you can keep scrolling. `ctrl+c` stops it.
When it ends, the status line shows the exit status and the last line
of its output.

```
| wc -w
| espeak-ng
| wallabag add "$BOBO_URL"
```

The `[commands]` table in the config file binds `!1` to `!9`. `?` lists
them by name.

```toml
[commands]
1 = { name = "speak", run = "piper -m en_US-amy-medium --output-raw | aplay -r 22050 -f S16_LE", input = "selection" }
2 = { name = "mpv", run = "mpv {url}", input = "none" }
3 = { name = "edit", run = "${EDITOR:-vi} {file}", interactive = true }
```

- `input` is `text` (the default, the whole view), `selection` (needs
  `v` or `V` first), or `none`.
- `{url}`, `{title}`, and `{file}` are replaced with values quoted for
  `sh`. Do not add quotes around them. `{file}` is a temporary file
  (mode 0600) with the input text, removed when the command ends.
- `interactive = true` gives the terminal to the command, as for an
  editor or another browser, and redraws bobo when it exits. Such a
  command reads the terminal, not the page text; use `{file}`.

Only one background command runs at a time. Form fields show their
labels, never their values, so typed passwords do not reach a command.

`x` opens the selected link, or the page URL, with `$BOBO_OPENER` or
`general.opener` (for example `xdg-open`, `open`, or `firefox`). The URL
is the last argument; no shell is involved. bobo does not wait for it.

## Page info and feeds

`i` shows what bobo knows about the page: the final URL, the canonical
URL when it differs, title, byline, published date, language, word
count of the current view, HTTP status, and whether the page is live,
cached (from back or forward, not reloaded) or an archived copy. `i`,
`q` or esc closes it.

It also lists the feeds the page advertises with
`<link rel="alternate">` (RSS, Atom and JSON Feed), numbered. Relative
URLs are resolved against the page. bobo does not fetch or show feeds;
it hands them to your feed reader.

- `y` then a number copies that feed URL (OSC 52).
- `s` then a number runs `$BOBO_SUBSCRIBE_CMD`, or `subscribe` under
  `[general]` in the config file, with `sh -c` and the feed URL as `$1`.
  It runs in the background; the status line shows the exit status and
  the last line of output.

```toml
[general]
subscribe = 'echo "$1" >> ~/.newsboat/urls'
```

`-dump -json` reports the same feeds in `feeds` and the canonical URL in
`canonical_url`.

## 1Password

Needs the 1Password CLI (`op`), signed in (desktop-app integration or
`op signin`). Press `P` on a page with a login form: bobo finds Login
items whose URL matches the page host, asks you to choose when several
match (type to filter), fills the form and submits it. Two-step logins
work by pressing `P` on each step (username page, password page, then a
one-time-code page uses `op item get --otp`).

Secrets go from `op` to the browser only. They are not printed, logged,
put in argv, or exposed to `-dump`. Filling only happens on a keypress;
there is no non-interactive fill flag.

`-profile DIR` keeps cookies between runs (`-profile default` uses
`$XDG_STATE_HOME/bobo/profile`). The default is an ephemeral profile.

## HTTP authentication

A page behind HTTP basic auth (a `401` challenge) opens a prompt in the
status line: first the username, then the password, which is masked.
`enter` answers, `esc` refuses (the server's 401 page is shown). When
1Password is set up and the site is `https`, bobo first offers matching
items in the picker; `enter` signs in with the chosen item and `esc`
falls back to typing the credentials. If the server rejects what was
sent, you are asked again. Only the page you opened can ask: challenges
from images, scripts or frames (or any other origin) are cancelled
automatically and noted in the status line. For plain `http` (loopback
excepted) the prompt warns that the password is sent unencrypted and
needs an explicit `y` before it is sent.

Credentials are kept in memory only, per origin, for the session, so
other pages and subresources there do not prompt again. They are never
logged or shown, and the load timeout does not run while a prompt is open.

With `-dump` there is no prompt: set `BOBO_AUTH_USER` and `BOBO_AUTH_PASS`.
They are sent only to the origin of the requested URL. A challenge without
them, with rejected ones, or from another origin exits `3` with a message.

## Images

Images show inline on terminals that support Kitty graphics with
Unicode placeholders (kitty 0.28+, Ghostty). On start, bobo queries the
terminal; if it does not answer, or under tmux, zellij, screen, or the Linux
console, images fall back to `[img: alt]` text. Override with
`-images on|off`, `$BOBO_IMAGES`, or `images` in the config file.

## Console (kmscon, Linux VT)

On the Linux console and kmscon (`TERM=linux`) bobo sends no graphics
query, so images show as alt text. Colors default to 16. Choose the depth
with `-colors auto|truecolor|256|16|none`, `$BOBO_COLORS`, or `colors` in the
config file. `none` drops
color but keeps bold and reverse, so the selected link stays visible. Find
matches are marked by background color only, so `none` does not mark them.

Chromium image, media and font requests are blocked by default to reduce
load time and memory use. Use `-block-resources=false` to allow them.
Stylesheets, scripts and page fetch requests still load normally.
This does not affect inline images:

Images are fetched by bobo itself (not through Chromium), downscaled to
the text width, and capped at 40 per page and 40 rows tall. Icons and
tracking pixels under 24 px are skipped. Images are freed from the
terminal on quit.

## Layout

- `internal/browser` – one Chromium process and one reused tab via
  chromedp. `Load` navigates, then waits until the DOM stops changing
  or the settle window ends.
- `internal/reader` – parses the captured DOM once; prefers repeated forum
  and Q&A posts in document order, with separators and available author/date
  metadata. Otherwise uses Readability, rejecting candidates unrelated to the
  title or dominated by short list items before falling back to the page body.
- `internal/render` – HTML node tree to wrapped terminal lines with
  numbered link markers.
- `internal/ui` – Bubble Tea v2 model.

Design notes: `docs/PLAN.md`.

## PDFs

Open a local `.pdf` file or a PDF URL in the TUI or with `-dump`. bobo
reads local files directly. For HTTP(S), it intercepts the main response
when the URL path ends in `.pdf` or the server sends `application/pdf`.
Chromium handles redirects, profile cookies, and HTTP authentication.
[Chrome DevTools Fetch documentation](https://chromedevtools.github.io/devtools-protocol/tot/Fetch/)

Poppler extracts text and metadata from a private temporary file. The PDF
size limit is 100 MiB and extraction has a 30-second timeout. Both
`pdftotext` and `pdfinfo` must be on `PATH`. Use `BOBO_PDFTOTEXT` to select a
different `pdftotext` executable. Image-only PDFs need OCR to produce text.

```sh
bobo manual.pdf
bobo -dump -json -pages 3-5 https://example.com/manual.pdf
bobo -dump -pdf-layout manual.pdf
```

`-pages` accepts a page number or an inclusive range and requires a PDF
dump. Page markers use the original page numbers. Text reflows by default.
Set `-pdf-layout`, `BOBO_PDF_LAYOUT=true`, or `general.pdf_layout = true` to
keep columns. `-pdf-layout=false` selects reflow.

## JSON dumps

`bobo -dump -json URL` emits one JSON object to stdout (one per URL when
given several). `-json` requires
`-dump`; `-links` is unnecessary because JSON always includes links.
Plain `-dump` output is unchanged.

| Field | Type and meaning |
|---|---|
| `url` | string: requested URL after input normalization |
| `final_url` | string: URL after navigation/redirects |
| `title`, `byline` | strings; empty when unavailable |
| `mode` | `"reader"` or `"page"`, including reader fallback |
| `text` | string: plain rendered lines joined by `\n`, at `-width`; empty with `-links-only` |
| `links` | array (empty `[]` if none) of `{ "n": 1, "url": "…", "text": "…" }`; numbered in render order |
| `elapsed_ms` | integer: browser load duration in milliseconds |
| `http_status` | integer: status of the main document response (e.g. `200`, `404`); `0` if unknown |
| `settled` | boolean: `true` if the DOM-stability wait ended because the DOM was stable, `false` if the `-settle` window expired first (or `-settle 0`); `true` when `-wait-for` matched |
| `next_url`, `prev_url` | strings: resolved pagination URLs from the full document, omitted individually when absent |
| `archived_from` | string: original URL, present when a Wayback snapshot was used |
| `archive_timestamp` | string: Wayback capture time in UTC (`YYYYMMDDhhmmss`), present when a snapshot was used |
| `site_rule` | string: the matched rule’s `match` or `match_url` value, present when a rule matched |
| `canonical_url` | string: resolved `<link rel="canonical">` from the document head, omitted when absent |
| `feeds` | array (empty `[]` if none) of `{ "url": "…", "title": "…", "type": "application/rss+xml" }` from `<link rel="alternate">`; RSS, Atom and JSON Feed; URLs absolute, no duplicates |
| `markdown` | string: same unwrapped Markdown as `-format md`, including numbered link definitions |
| `excerpt`, `site_name`, `lang` | strings from Readability, empty when unavailable |
| `published_time` | RFC 3339 timestamp from Readability, empty when unavailable |
| `word_count` | count of whitespace-separated words in the full rendered text |
| `est_tokens` | estimate for the full Markdown, computed as its UTF-8 byte length divided by four, rounded down |
| `truncated` | boolean, present only as `true` when either body has more lines |
| `total_chars` | character count of the full Markdown |
| `next_offset`, `text_next_offset` | offset for the next Markdown or plain-text page, present for each body that has more lines |
| `doc_type` | string: `"markdown"`, `"org"` or `"pdf"` for a converted document; omitted for HTML |
| `pages` | integer: full page count for a PDF, even with `-pages` |
| `cached` | boolean: present only as `true` when served from the disk cache |
| `fetched_at` | RFC 3339 timestamp of the original capture, in UTC |

`http_status` and `settled` are appended after the original fields. `blocked`
is appended after them and appears only as `true` on a bot-check page
(exit `5`); normal pages have no `blocked` key. Pagination URLs follow it when found.
`canonical_url`, `feeds` (always present) and `doc_type` follow, then
`cached` and `fetched_at`.

JSON has no ANSI styling or appended link list. Errors go to stderr.

## Wayback Machine

Press `A` to look up the selected link or current page. A failed load, a
404 or 410 response, or an empty page offers the same key for that URL.
An archived page shows its capture date in the status bar.

Use `-dump -archive auto URL` to try a snapshot after a failed load, a
404 or 410 response, or an empty render. When Wayback has no snapshot,
bobo reports `no archived copy` and keeps the live result or error.
`-archive always` goes directly to Wayback. The default is `off`.
These lookups send the URL to the Wayback Machine.

## Several URLs in one run

`bobo -dump URL1 URL2 ...` or `bobo -dump -urls-from FILE` loads the pages
one after another in a single browser and tab. This saves the browser
start (about 0.5 s) for every page after the first. `-urls-from` takes a
path or `-` for stdin, one URL per line, blank lines ignored. It cannot be
combined with URL arguments.

Several arguments form a batch only when each is a URL, file or host.
Otherwise they stay the words of one search, as before. One URL behaves
exactly as before.

- With `-json`, output is JSON Lines: one object per URL, in input order.
  A URL that fails emits `{"url": "...", "error": "..."}` and the run
  continues.
- Without `-json`, each page is preceded by a `=== URL ===` line.
  Failures are reported on stderr.
- `-select`, `-links-only`, `-links` and `-wait-for` apply to every URL.
- `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` are sent only to the origin of the
  URL being loaded, never to another URL's origin.
- `-format org` accepts one URL. With more it exits `2`.
- Markdown and paging flags apply to each URL independently.

Exit code: `3` if any URL failed to load or errored, else `4` if any had no
content, else `0`.

## Disk cache and offline mode

bobo saves the HTML captured after JavaScript runs. The disk cache is
`$XDG_CACHE_HOME/bobo/pages/<host>/<sha256(final URL)>/`, or
`~/.cache/bobo/pages/` when `XDG_CACHE_HOME` is unset. Each entry contains
`page.html` and `meta.json` in a private directory. You can reopen a
redirected page by either the requested or the final URL.

- `-max-age DUR` reuses cached pages up to that age. By default, the TUI
  reuses pages for one hour and `-dump` fetches fresh HTML. Both save eligible
  captures. Set `-max-age 0` to fetch fresh HTML and still save it.
- `-offline` uses cached pages of any age without starting Chromium or
  making network requests. A dump miss exits `3` with `not in cache`.
  Images show as alt text in the offline TUI, and the `A` Wayback key
  is off. `-archive auto` or `always` cannot be combined with `-offline`.
- `-no-cache` disables disk cache reads and writes.
- The TUI shows the age of a cached page. Press `R` while online to fetch
  a fresh copy before using a page's forms.

The cache stores HTTP(S) responses with status 200. Profile sessions, URL
credentials, HTTP authentication, and form submissions are excluded.
Images are not cached on disk. An explicit `-wait-for`, or a site rule's
`wait_for`, reuses a snapshot only when it was captured with the same
selector. A cache hit goes through site rules, archive fallback, `-format`
and paging exactly like a fresh load.

Markdown and Org documents fetched over HTTP(S) are cached as their source
text (`source.txt`, with `doc_kind` in `meta.json`) and converted again on a
hit. PDFs are not cached. Local files, including `file://` Markdown and Org
documents, are always read from disk and never cached.

Set defaults under `[cache]` in the config file (see Configuration).
`bobo -print-config` shows the values in use. The cache evicts the oldest captures when
it exceeds the size limit, which defaults to 200 MB.

```toml
[cache]
max_age = "30m"
max_size = "200MB"
```

`-max-age` overrides `BOBO_MAX_AGE`, which overrides `max_age`. Set
`BOBO_CACHE_MAX_SIZE` to override `max_size`. Sizes accept bytes and the
suffixes `KB`, `MB`, `GB`, `KiB`, `MiB`, or `GiB`.

## Warm browser daemon

`bobo -serve` starts Chromium once and answers `-dump` requests over a
Unix socket. Each `-dump` call then costs the page load, not the browser
start. `-dump` uses the daemon when its socket answers. With no daemon it
runs exactly as before. `-no-serve` skips the daemon.

```
bobo -serve &                  # exits after 10 minutes with no requests
bobo -dump -json URL           # served by the daemon
bobo -dump -no-serve -json URL # private browser
bobo -serve -serve-idle 30m
```

Measured on the dev Mac (M4, local test page, `-dump -json -settle 200ms`,
5 sequential calls, wall time per call):

| Mode | Calls (ms) | Mean (ms) |
| --- | --- | --- |
| Private browser (`-no-serve`) | 1364 1338 1264 1175 1065 | 1241 |
| Daemon | 508 523 487 546 578 | 528 |

Output and exit codes match the private browser. The daemon runs the same
dump code and returns its stdout, stderr and exit code.

Security:

- The socket is `$XDG_RUNTIME_DIR/bobo/bobo.sock`, or
  `$XDG_STATE_HOME/bobo/run/bobo.sock` (default `~/.local/state/bobo/run`)
  when that is unset. The directory is mode 0700 and the socket 0600.
  Both sides refuse a directory or socket that is not owned by you or is
  open to group or others.
- The daemon refuses connections from another UID (`SO_PEERCRED` on Linux,
  `LOCAL_PEERCRED` on macOS). The client checks the daemon's UID too
  before it sends anything.
- Requests are JSON, at most 1 MiB, with unknown fields rejected.
- A request opens a fresh browser context only if it needs a live fetch.
  Browser cookies, storage and HTTP cache are isolated per request.
  Disk snapshots follow the same cache flags as a private dump.
  Chromium's DevTools port is never exposed.
- `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` come from the `-dump` process's
  environment and travel in that one request. The daemon does not keep
  them. They apply only to the origin of the requested URL, as without the
  daemon.
- One daemon runs per user. A stale socket is replaced on start.

Limits:

- `-chrome`, `-no-sandbox` and `-log` apply to `-serve`, not to `-dump`
  calls it serves.
- `-profile` and `-format org` do not use the daemon. A profile is shared
  state, and org export writes a file.
- `-dump` does not start the daemon. Start it yourself.

## Narrowing a dump

Both flags require `-dump`. They save tokens when an agent needs only part
of a page. Without them the output is unchanged.

- `-links-only` prints one `N URL text` line per link and nothing else. It
  uses the same view (reader or page) the full dump would. With `-json`,
  `text` is empty and `markdown` and `links` are still filled. Link numbers equal those of
  the full dump in that view.
- `-select CSS` renders only elements matching the selector, for example
  `-select 'main h2, main h2 + p'`. It always uses the page view, so JSON
  `mode` is `page`. Link numbers equal those of `-dump -page` on the same
  page, so they can have gaps. Only links inside the selection are listed.
- The two flags combine. Neither works with `-format org`.

An invalid selector, or either flag without `-dump`, exits `2`. A selector
that matches no visible content exits `4` with nothing on stdout.

## Markdown and output paging

`bobo -dump -format md URL` prints unwrapped Markdown with ATX headings,
lists, block quotes, fenced code, and GitHub Flavored Markdown tables for
simple tables. Links such as `[label][2]` use the same numbers as JSON
`links`. Definitions appear at the end.

Use `-max-chars N` to keep up to N characters per body, through the last
complete line that fits. Use `-offset K` to start at character K, rounded
down to the beginning of its line. Characters are Unicode code points,
including line endings. Plain and Markdown dumps print a continuation
line when there is more output. N on that line is the size of the current
chunk, M is the full size, and K is the next offset.

```sh
bobo -dump -format md -max-chars 4000 URL
# [truncated: N of M chars; next -offset K]
bobo -dump -format md -max-chars 4000 -offset K URL
```

In JSON, `text` and `markdown` are paged independently from the supplied
offset. Follow `next_offset` for Markdown or `text_next_offset` for text.
Concatenate the chosen field from each response. The link array and page
metadata cover the full selection. If a continuation offset does not
advance, increase the cap to fit the next line.

Both paging flags require `-dump`. The cap must be positive and the offset
nonnegative. Paging applies to plain, Markdown, HTML, and JSON dumps.

## Page source

`bobo -dump -format html URL` prints the DOM as it was captured: after
scripts ran, before Readability. Use it when the reader output is empty or
cluttered and you need to write a `-select` or a site rule. The output is
UTF-8 and is not pretty-printed.

- `-select CSS` prints the outerHTML of each matching element, one per
  line. A match inside another match is not repeated. No match exits `4`.
- A page with no visible text still dumps; only a bot check (`5`) or a
  load failure (`3`) stops it.
- Batch runs keep the `=== URL ===` lines. The warm daemon gives the same
  output as a private browser.
- `-links` and `-links-only` do not apply and exit `2`. JSON has no HTML
  field.

In the TUI, `\` shows the same DOM as plain text. Escape sequences and
control characters are removed, and long lines wrap before a tag where
they can. `/`, `n` and `N` search it, and visual mode can copy from it.
Press `\` again to return. `S` asks where to save the DOM. The default is
`<slug>.html` in the export directory, where the slug comes from the page
title. The file has mode `0600`, and an existing file at that path is
replaced.

## Late-rendering pages (`-wait-for`)

`bobo -dump -wait-for CSS URL` polls until an element matching the
selector exists, then captures the page. This replaces the DOM-stability
heuristic for that run, so `settled` is `true`. If nothing matches within
`-timeout`, bobo exits `3` with a stderr message naming the selector
(`selector "#late" did not appear within 30s`). A selector that is not
valid CSS exits `2`. `-wait-for` requires `-dump`. It does not wait for
network idle. For PDFs, it checks the converted document after extraction.

## Exit codes

- `0`: success (also `-help` and `-version`).
- `2`: usage error: unknown/invalid flags, missing dump target, `-json`
  without `-dump`, `-select` or `-links-only` without `-dump` or with an
  invalid selector, `-wait-for` without `-dump` or with an invalid CSS
  selector, nonpositive width/timeout, or negative settle duration. `-capture`
  without `-dump -format org`, or without `BOBO_EMACSCLIENT` set. `-links`
  or `-links-only` with `-format html`. Invalid PDF page range, or `-pages` used without a PDF dump.
- `3`: load failure, offline cache miss, a `-wait-for` selector that never appeared, or other
  operational error (browser startup, parsing,
  logging, output, or TUI failure). A failed `-capture` client run also
  exits `3`, after the document has been written to stdout.
- `4`: dump has no visible body content after rendering (a title alone
  does not count), including a `-select` that matches nothing. Nothing is
  written to stdout. `-format html` exits `4` only when `-select` matches
  no element.
- `5`: blocked by a bot check. The page's title or first lines match a
  human-verification phrase (for example "prove your humanity", "just a
  moment", "unusual traffic", "captcha"). Stderr names the host, for example
  `bobo: blocked by a bot check on www.reddit.com`. With `-json`, stdout
  still gets the object with `"blocked": true`. bobo does not try to get
  past the check.

Interactive navigation errors are displayed in the TUI; quitting normally
still exits with `0`.

## Org export

Press `E` in the TUI to export the current reader/page view (including
reader fallback). The status line reports the saved path or an error.

`bobo -dump -format org URL` prints the Org document to stdout and also
saves it to a file; the saved path is reported on stderr. Both export paths
write a unique `bobo-*.org` file under `$BOBO_EXPORT_DIR`, or the current
directory when unset. Missing export directories are created. Files are
private to the current user and existing exports are never overwritten.

Every Org export starts with a `:PROPERTIES:` drawer. It holds `:ID:`, a
new random UUID for each export, and `:ROAM_REFS:` with the final URL for
http and https pages (omitted for other sources such as `data:` URLs). The
keywords follow: `#+title:`, `#+source:` (final URL), `#+date:` (local
export date as an Org timestamp, e.g. `[2026-11-27 Fri]`), `#+date_published:`
and `#+site:` when known, `#+filetags:`, and `#+SETUPFILE:` only when set.
The body comes next. Inline links use
resolved URLs.

For a Wayback snapshot, `#+source:` and `:ROAM_REFS:` use the original URL.
`#+archived:` records the snapshot URL.

The header is set by two environment variables:

- `BOBO_ORG_FILETAGS`: tags for `#+filetags:`. Accepts `web,research` or
  `:web:research:` and writes `:web:research:`. Unset or empty gives `:web:`.
- `BOBO_ORG_SETUPFILE`: path for `#+SETUPFILE:`, e.g.
  `pdf-export-template.setup`. Unset or empty omits the line.

```sh
BOBO_ORG_FILETAGS=web,research BOBO_ORG_SETUPFILE=pdf-export-template.setup ./bobo -dump -format org URL
```

Plain `-dump` output has no header and is unchanged.

Headings and lists use Org syntax; preformatted text uses example blocks. Org body text is not wrapped to terminal width.

`-format plain` explicitly selects the existing plain dump format.
`-format` requires `-dump`, accepts `plain`, `md`, `html`, or `org`, and cannot be
combined with `-json` (usage error, exit `2`). `-links` applies only to
plain dumps. Export file/output errors exit `3`; empty dumps exit `4`.

## Opening in Emacs

Set `BOBO_EMACSCLIENT` to your emacsclient command. It is split on
whitespace into arguments and run without a shell, so `emacsclient -s deck`
works. A path with spaces or `;` is passed intact.

Press `C` in the TUI to export the current view and open the file in Emacs.
The file goes under `$BOBO_EXPORT_DIR`, as with `E`. bobo runs
`<client> -n <path>` in the background, so the TUI does not wait for it.
The status line shows `sent to Emacs` with the path on success. On failure
it shows the saved path and the reason, such as a missing program or a
nonzero exit. With the variable unset, `C` explains how to set it and
exports nothing.

```sh
BOBO_EMACSCLIENT='emacsclient -s deck' ./bobo URL   # then press C
```

`bobo -dump -format org -capture URL` does the same after the export.
Stdout is unchanged. `-capture` needs `-dump -format org` and the variable.

Not included: org-protocol, capture templates, and remote Emacs over TRAMP.

## Org inbox

In visual mode, press `a` to append the selection to one Org file. The
file is `$BOBO_INBOX`, else `inbox` from the config file, else
`inbox.org` in `$BOBO_EXPORT_DIR`. bobo creates it, private to you, with a
`#+title: bobo inbox` line.

Each entry is a heading with the page title, a property drawer, and the
quote that `Y` copies:

```org
* Page title
:PROPERTIES:
:ROAM_REFS: https://example.org/a
:CAPTURED: [2026-12-04 Fri 14:03]
:END:
#+begin_quote
Selected text.
,* A line that starts with a star.
#+end_quote
[[https://example.org/a][Page title]]
```

Lines that start with `*` or `#+` get a leading comma, as Org does in
blocks, so they cannot end the quote or start a heading. `:ROAM_REFS:` is
only set for http and https pages. Each entry is one append write, so two
bobo windows do not mix their entries. The status line shows
`appended 412 chars to inbox.org`.

If Emacs has the inbox open, set `inbox_via_emacs = true` in the config
file. With `BOBO_EMACSCLIENT` set, bobo then appends through
`emacsclient --eval`, and Emacs saves the buffer, so it does not go stale.

## Packages

Debian package (amd64 or arm64; default is the host architecture):

```sh
packaging/deb/build-deb.sh [amd64|arm64]   # writes dist/bobo_<version>_<arch>.deb
sudo apt install ./dist/bobo_*_amd64.deb
```

The package depends on one of `chromium`, `chromium-browser`,
`google-chrome-stable` or `chrome-headless-shell`, and suggests
`1password-cli`.

## CI

`.forgejo/workflows/build.yml` runs on every push to `main`: tests and
both `.deb` packages on a `linux-amd64` runner, and the macOS `.pkg` on
a `macos-arm64` runner. Packages are attached to the run as artifacts.

## License

MIT. See `LICENSE`.
