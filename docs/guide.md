# bobo user guide

Specialist actions sit in groups under the leader key, comma by default.
`, o` is Org (`c` org-protocol, `e` export, `o` export and open, `i` inbox in
visual mode). `, e` saves or appends to Obsidian (`o`, visual `i`/`d`) or
sends to Notion (`n`). `, g` shows local Git changes (`d`) or history (`l`),
`, a` signs in with a visible browser (`b`)
or a password manager (`p`), and `, p` handles the page: `a` Wayback copy, `s`
save source, `u` served source, `t` live updates. Pressing the leader shows
what can follow, and `esc` cancels. The list of every key is in
[keys.md](keys.md). If you used the old single keys, see
[Migrating from the old keys](config.md#migrating-from-the-old-keys).

Press `, p u` to open the server's original document source. Use `\\` to switch
between that response and the captured DOM after scripts run. The source view
supports search and line fragments. `view-source:URL` works in the open prompt
and with `bobo -dump`; JSON dumps include redacted response headers.

### Web engines

The bobo engine lays out CSS grids, including named areas, responsive tracks
and nested grids. Subgrids can share rows, columns or both with their
parent. The engine treats masonry as an empty track template.

Use `bobo -engine firefox URL` or set `engine = "firefox"` in `[general]`.
bobo finds Firefox automatically. The default is `chrome`. The page cache
and warm server keep the engines separate. Start the server with the same
engine as the client, for example `bobo -engine firefox -serve`.

| Feature | Chrome | Firefox |
| --- | --- | --- |
| JavaScript, served source, selectors and live updates | Yes | Yes |
| Tabs, forms, popups and HTTP authentication | Yes | Yes |
| Profiles, visible sign-in and warm sessions | Yes | Yes |
| Local access grants and blocking heavy resources | Yes | Yes |
| PDF, EPUB, Markdown, feeds and raster images | Yes | Yes |
| Isolated SVG rendering | Yes | Text fallback |
| Binary override | `-chrome PATH` | `-chrome PATH` |

Firefox uses WebDriver BiDi. When Firefox denies an EPUB, PDF or image
download, bobo requests the same URL a second time with the original cookies
and authorization. The second GET refuses redirects. One-time links can fail.

Neither engine sends a form from an https page to a plain http address,
except one on this computer. Firefox reports `form not sent: the page is
secure but the form is not`. Chrome shows its "Form is not secure" page.

bobo turns off the Firefox dialogs that would stall a load. Firefox does not
offer client certificates from the system store, and `window.print` does
nothing. A page that reloads the result of a form does not send it again.

Firefox checks the target connection's address space for fetch, WebSocket,
image and iframe requests. This includes a public DNS name that resolves
to loopback. Firefox's check can allow a request when a local parent frames
a public page or when a public server redirects a local page. bobo checks
the URLs and the committed documents as well.

A loopback page can reach other ports on this computer and the local network.
A local network page needs a grant to reach loopback. A public page needs
a grant for both. BiDi supplies URLs without the connected IP address.
bobo gives automatic access to literal local addresses and localhost names.
A public DNS name that resolves to a local address gets no automatic grant.

A response alone never gives a page access. A 204, 205, failed navigation
or download can leave the old page running. bobo uses the more restrictive
of the old and new pages until Firefox commits the new document. Firefox
reloads history entries so bobo gets a commit when you go back or forward.

A blank, srcdoc or data frame gets its parent's access. It gets less when
another frame in the tab has less, because that frame may have made it.

A frame navigation needs access from the parent and the existing frame.
A page-initiated navigation of the whole tab uses the access of its top
document. Firefox stops frames of other sites from navigating the tab, unless
you click in them. Before Firefox 162, bobo uses the most restrictive document
in the tab: a local page with a public frame cannot follow local links. Each redirect can only reduce access. A URL you type
gets direct access for the first request only.

For example, Firefox blocks a public page that navigates to a loopback
server through `127.0.0.1.nip.io`. Chrome allows that navigation. Both
browsers let you open the URL yourself.

### Diffs and patches

Open `.diff` and `.patch` files to read file summaries and hunks. Documents
show as prose with word-level changes; code files keep line diffs.
Pipe `git diff` or `gh pr diff` into `bobo` to read a diff from stdin. The `r`
key toggles between the formatted view and raw patch text. Use `]]` and `[[`
to move between files, `}` and `{` between hunks, and `F` to filter the file
list. At 140 columns or wider, bobo uses a split view; `s` toggles it, and `W`
hides or shows whitespace-only changes. Generated files start collapsed and
expand when you select the expand link and press `enter`.

### Local git

Open `git:HEAD`, `git:SHA`, `git:main..HEAD` or `git:A...B` to review local
commits and ranges. Range pages list commits first and then their changes;
`J` and `K` step through the commits. `git:log/PATH` opens a file's history;
add `?rev=REV` to limit it to a revision (an `@` in the path stays literal).
Select a commit to see its patch. `git:SHA?path=PATH` limits a commit to one
file. `, g d` opens uncommitted changes for a local file, or the last commit that
changed it when there are none. From there, `K` steps back through the file's
commits and `J` forward, ending at the uncommitted changes. On a directory page
`, g d` opens all repository changes; on a GitHub or Forgejo file page, `, g d` opens
the forge history for that file. `, g l` opens local file or directory history.
In cursor mode,
`gb` opens the commit that last changed a source line in a local or forge file.
Local PR branches can be
compared with `git:range-diff/OLD_BASE..OLD_HEAD///NEW_BASE..NEW_HEAD`.
These views read the repository without changing refs or the worktree. `r`
shows the raw patch text.

### Pull requests and commits

Open a GitHub, GitHub Enterprise, or Forgejo pull request, commit, or compare URL
directly in bobo. Pull requests start with a readable overview and the full diff.
Use `J` and `K` to read commits in order, `p` to choose all changes, one commit,
or changes since a pushed version, and `r` to open the forge page and toggle back.
`X` hands review off to `gh pr review` when GitHub CLI is available; otherwise
it opens the PR files page. bobo reads changes and never posts reviews or comments.

GitHub Enterprise can use `gh auth login --hostname HOST`. Forgejo tokens can
be configured without exposing a token in the config file:

```toml
[forge."git.example.org"]
type = "forgejo"
token_env = "FORGEJO_TOKEN"
```

For a force-pushed PR, version links compare the previous head with the current
head. A rebase can make that comparison include changes from the base branch.
When the PR base and both heads are present in the current checkout, bobo uses
local range-diff. Otherwise it uses the forge's range diff, or explains when
the forge cannot provide one.

This guide covers everyday use of the interactive reader. For every key,
see [keys.md](keys.md). For the config file, see [config.md](config.md).
For scripts and coding agents, see [agents.md](agents.md).

Use `, e o` to save the current page as a Markdown note in `[obsidian] vault`.
The note goes under the configured folder (default `Clippings`). Set
`open = "uri"` or `open = "cli"` to open page notes after saving from the
reader or `-dump -format obsidian`. The CLI requires Obsidian to be running
with CLI enabled under Settings > General > Advanced.

Select text with `v` or `V`. Press `, e i` to append the quote to the inbox
(`Inbox.md` by default) or `, e d` to append it to today's daily note.
Each quote includes its source and local timestamp. Both commands write
directly to the vault, work in private sessions, and create missing notes
and folders. The daily note follows the vault's Daily Notes settings. See
[Obsidian configuration](config.md#obsidian) for formats and templates.

Use `, e n` to send a page to Notion. In visual mode, the same keys send
the selected quote. The prompt shows the destination data source. Press
`y` to send or `n` to cancel. `ctrl+c` cancels an active request, and private
sessions refuse Notion sends.

Configure the data source and token command in [Notion configuration](config.md#notion).
Page exports include inline links. If the URL property is unavailable,
bobo reports it in the status line and still sends the page.

```sh
bobo -dump -notion -dry-run https://go.dev/blog/go1.22
bobo -dump -notion https://go.dev/blog/go1.22
```

The dry run prints the request JSON without loading the token or checking
the schema. A real send needs a terminal on stdin and asks for confirmation.

## Opening pages and files

```sh
bobo https://go.dev/blog/go1.22   # a URL
bobo notes/today.md               # a local file
bobo .                            # the current directory
bobo rust borrow checker          # anything else is a search
bobo                              # open the start page
```

Press `o` to open a URL, file or search. `O` and `ctrl+l` fill in the
current URL. Paste an `http` or `https` URL with no prompt open, and bobo
opens it.

An existing file or directory path opens locally, including `.`, `..`,
`./subdir` and a bare name in the current directory. A name that does not
exist remains a search.

- Type part of a page title or URL in the open prompt. Results include
  history, bookmarks and other tabs, with matching characters highlighted.
  The finder ranks match quality first, then visit frequency and recency.
  With an empty prompt, press Down or Tab to see recent pages and bookmarks.
  Use Up and Down or `ctrl+p` and `ctrl+n` to select a result, then press Enter.
  Private sessions still offer bookmarks and files.
- Start with `/`, `./`, `../`, `~/` or `~` to complete a local path.
  Tab fills a unique match or a row selected with Up or Down. For multiple
  matches it first extends a common prefix, then cycles through the rows.
  Completing a directory adds `/` and shows its contents. Start the current
  path segment with `.` to include hidden entries.
- Type `@` first, or press `ctrl+f` to search files using the text already
  entered. The search starts in bobo's startup directory and shows relative
  paths. It lists readable documents and source files by default. Press
  `ctrl+a` to toggle all files. The walk respects ignore rules and displays
  `(partial)` when it reaches a depth, file-count or time limit. Start bobo
  with `-pick [DIR]` to open this finder immediately. Omitting DIR uses the
  working directory.
- Press `ctrl+o` in the open prompt to launch a configured external finder.
  [External finder configuration](config.md#external-finder).

Press `,,` or `:` for commands that apply to the current view. Press `ctrl+k`
for the full palette, which also searches tabs, bookmarks, read-later items,
history, and links and headings on the current page. Start a query with `>`
to search commands only or `@` to search files. With an empty query, recent
commands come first. Click a row to run it, use the wheel to move, or click
outside the box to close it. The `o` prompt remains the navigation finder.

bobo loads the page in a headless browser, so JavaScript runs. Then
Readability extracts the article. This is the reader view. Press `r` for
the page view. The page view keeps navigation and link lists. Use it for
search results and index pages. Reader view also uses it for pages that
identify themselves as collections in their structured data.

`-page` starts in page view. `-timeout` limits the page load (default
`30s`). `-settle` gives late scripts extra time to change the page
(default `2s`). bobo waits for text-changing DOM activity to go quiet, then
captures the page. A short page gets a bounded scroll pass when bobo sees a
lazy resource, a page-created IntersectionObserver, or document growth after
a probe scroll. Use a site rule's `wait_for` selector when a page needs a
specific element before capture. `esc` cancels a load.

### Experimental Lightpanda

Install Lightpanda 1.0.11 and put `lightpanda` on PATH. Try it on a public
page with `bobo -engine lightpanda -dump https://go.dev/doc/`. Set
`engine = "lightpanda"` under `[general]` to use it by default.
`-chrome PATH` selects the executable for the chosen engine.

bobo starts a fresh Lightpanda process per session with telemetry disabled.
It blocks loopback and private networks, refuses HTTP credentials and
keeps captures out of the disk cache. Leave profiles and local access
grants empty. Use Chrome or Firefox for sign-in, forms, popups, live page
changes and `-serve`. Chrome also renders SVG. Some sites return less text
or deny access.
See the [comparison](research/lightpanda.md).

## Start page

With no URL, bobo opens `home:`: a dashboard with your bookmarks, unread
feed entries, queued tour stops and recent history. Press `o` to open a
page, `?` for keys, and `*` to bookmark the current page. Follow any
numbered link to open it. `gh` returns to the configured home page.

Open `bookmarks:` to see saved pages. Bookmarks live in
`$XDG_STATE_HOME/bobo/bookmarks.json` (or `~/.local/state/bobo`) and are
editable JSON. `[general] home = "home:"` sets the start page and `gh`
destination; it can also name a website or local path. `-private` does
not write bookmarks. `-dump home:` and `-dump bookmarks:` render these
pages without opening a browser.

## Tabs

Press `ctrl+t` to open a tab and enter a URL. Press `I` or `shift+enter` to open the selected link in a background tab. In the `f` prompt, or after typing a link number, `shift+enter` opens the match in a background tab. Some terminals and multiplexers, such as zellij, do not pass `shift+enter` through. Use `alt+enter` there instead. Use `z` and `Z` to move between tabs, or `alt+1` through `alt+9` to select one. Press `d` to close a tab and `u` to reopen the last closed tab. Press `esc` to close an empty tab.

## Move around

`j` and `k` scroll a line. `space` and `b` scroll a page. `g` and `G` go
to the top and bottom. `/` finds text. `n` and `N` move between matches.

Links have numbers. Type a number, or press `f` and type part of the link
text or URL. `tab` and `shift+tab` select links one by one. `enter`
opens the selected link. `H` goes back and `L` goes forward. Both use the
copy in memory. `R` fetches a fresh copy.

Press `, p t` to follow a page that updates itself. bobo refreshes the view at
most once a second and keeps your reading position; at the bottom it follows
new lines. Press `, p t` or `esc` to stop. Cached and offline pages cannot go live.
Use a `live = true` site rule to start following a matching page automatically.

Press `]]` for the next page of a multi-page article. Press `[[` for the
previous page. Press the bracket twice within 500 ms. bobo looks for
`rel="next"` links first, then classes, IDs and labels such as "Next
page". It prefers a link on the same origin.

`i` shows page info. It lists the final URL, the canonical URL, title,
byline, date, language, word count and HTTP status. It also says whether
the page is live, cached or archived.

## Reading width

The text column starts at `-width` columns (default 80). `+` and `-`
change it by 4 columns. The column stays between 40 columns and the pane
width. `=` resets it. bobo keeps your place when the text reflows.

`c` centers the text column. To start centered, use `-center`,
`BOBO_CENTER=1`, or `center = true` under `[general]`. `-center=false`
overrides the variable and the file.

## Search

Input that is not a URL, existing path or host becomes a search. The default
engine is DuckDuckGo's HTML page. It works without JavaScript.

Pick another engine with `-search URL`, `BOBO_SEARCH`, or `default` under
`[search]`. The URL must contain one `%s`.

```sh
bobo -search 'https://search.brave.com/search?q=%s' rust borrow checker
```

Keywords search one site. `wk: typewriter` searches Wikipedia. `wk:`
alone opens Wikipedia. The space after the colon is required. Built-in
keywords are `ddg`, `wk`, `gh` and `go`. Add your own under
`[search.keywords]`.

Google returns a bot check to headless Chromium. bobo does not try to get
past it. When a page looks like a bot check, bobo suggests another
engine.

## History and resume

bobo records each page you open in the TUI. It also records where you
stopped reading. The file is `$XDG_STATE_HOME/bobo/history.tsv`.

- When you reopen a page, bobo returns to your place. The status line
  shows `resumed at 42%`. This works after a width change.
- `bobo -history` prints `time URL title`, newest first.
- `bobo -history-clear` deletes the file.

History skips `-dump` runs, URLs with a user name or password, and likely
OAuth/SSO callback URLs. It removes sensitive query and fragment parameters
while retaining ordinary search parameters and reading-position fragments.
`-private` or `BOBO_PRIVATE=1` turns history off. Then bobo reads and
writes nothing.

Use `bobo -history-clear` to delete history. Use `bobo -cache-purge` to
delete cached pages. Saved tab URLs are stored under
`$XDG_STATE_HOME/bobo/resume`; delete the file for a specific resume ID, or
delete that `resume` directory to clear all saved tabs.

## Rex

To open URLs from CLI tools in a bobo split, install `contrib/rex/bobo-pane`
somewhere on your `PATH` and set `BROWSER=bobo-pane` in the Rex shell
environment. It uses the current `$REX_BLOCK` when Rex and `rex` are
available, and runs bobo directly otherwise. The helper accepts one URL.

You can also add this action to your Rex `init.lua` to enter a URL and open
it in a split. Run `rex config reload` afterwards, then find "Open URL in bobo"
in the command palette or bind a key to `bobo_url`. This is user configuration to copy into your own
`init.lua`:

```lua
rex.action{
  name  = "bobo_url",
  title = "Open URL in bobo",
  run   = function(ctx)
    local url = rex.ui.input{ title = "Open in bobo", placeholder = "https://…" }
    if url == nil or url == "" then return end

    local split, err = rex.session.new_split{
      anchor_id = ctx.block_id,
      direction = "horizontal",
      side = "after",
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { command = { "bobo", "--", url } },
      },
    }
    if err ~= nil then error(err, 0) end
  end,
}
```

bobo does not print OSC 8 hyperlinks. Rex opens those on a plain click, even
when the program has mouse reporting on, so bobo would never see the click.

In Rex, add this rule to `init.lua` to trust bobo's saved resume IDs and keep
the selected profile when Rex restarts bobo:

```lua
rex.set("resume.trust.bobo", { command = { "bobo", "-resume", rex.match.id }, flags = { ["-profile"] = { "keep", values = 1 } } })
```

bobo writes minimized URLs for open tabs to
`$XDG_STATE_HOME/bobo/resume/<id>` so the URLs never appear in Rex's resume
command. It removes credentials and likely sensitive query and fragment
parameters, and skips likely OAuth/SSO callback URLs. Files use a private
directory and permissions. They expire after 30 days and are removed when
bobo quits. Private sessions do not create resume files or records.

In a supporting terminal, bobo reports when a page is loading and the last
open tabs it can restore after a terminal restart. Resume reports require the
terminal's `OSC7577_TOKEN`. bobo removes URL credentials and omits query
strings that contain likely secrets. Set `[general] terminal_status = false`
to turn both reports off. This disables terminal status and resume reports;
it does not disable the local resume store. Use `-private` to disable local
history and saved tabs.

## The tour

The tour is a read-later queue. You read it oldest first. The file is
`$XDG_STATE_HOME/bobo/tour.tsv`.

- Press `t` and enter link numbers: `3`, `3-5`, `3,7` or `*`.
- Press `.` to open the next item. bobo removes it from the tour.
- `bobo -later URL...` adds URLs and exits. `-later -urls-from FILE` reads
  one URL per line. Use `-` for stdin.
- `bobo -tour` starts at the next item.
- `bobo -tour-list` prints the tour. `bobo -tour-clear` deletes it.

The status bar shows `tour 7` while the tour has items. `-private` does
not affect the tour.

## Capture to Org

### Export a page

`, o e` exports the current view as an Org file. The file is a new
`bobo-*.org` in the export directory. Set it with `BOBO_EXPORT_DIR` or
`export_dir`. The default is the current directory.

Each export starts with a property drawer. It holds a new `:ID:` and
`:ROAM_REFS:` with the page URL. Then come `#+title:`, `#+source:`,
`#+date:`, and `#+date_published:` and `#+site:` when known. Then come
`#+filetags:` and an optional `#+SETUPFILE:`. Set these with
`BOBO_ORG_FILETAGS` and `BOBO_ORG_SETUPFILE`.

`, o o` exports and opens the file in Emacs. Set `BOBO_EMACSCLIENT`, or
`emacsclient` under `[general]`. bobo runs `<client> -n <path>` and does
not wait.

### Copy quotes

`v` shows a cursor. Move it to where the quote starts with `h j k l`,
`w b e`, `0 $` or `/`. Nothing is selected yet. Press `v` to start a
character selection there, or `V` for whole lines, and move to the end.
`V` from the page selects the top line at once. Then:

- `y` copies plain text.
- `Y` copies an Org quote with the title and source URL.
- `M` copies a Markdown quote.

Copies go to the clipboard through OSC 52. Link markers are removed
unless you start bobo with `-yank-markers`.

### Send to org-protocol

Press `, o c` to send the page URL and title to the configured org-protocol
template. In visual mode, press `, o c` to send the selection as the body.
Set `org_protocol = "capture"` to use org-capture; the default
`org_protocol = "roam-ref"` uses org-roam. Set
`org_protocol_template = "r"` to choose the template key.

Emacs must load `(require 'org-protocol)` and have a running server. For
org-roam, also load `(require 'org-roam-protocol)` and configure
`org-roam-capture-ref-templates`, for example:

```elisp
(add-to-list 'org-roam-capture-ref-templates
             '("r" "web page" entry
               (file+head "${slug}.org" "#+title: ${title}\n")
               "* ${title}\n:PROPERTIES:\n:ROAM_REFS: ${ref}\n:END:\n${body}\n"))
```

The template uses key `"r"` and the `${ref}`, `${title}` and `${body}`
placeholders. bobo calls `emacsclient` directly, so no OS URL handler
registration is needed.

### Append to the inbox

In visual mode, `, o i` appends the selection to one Org file. The file is
`BOBO_INBOX`, else `inbox` in the config, else `inbox.org` in the export
directory. Each entry is a heading with the page title, `:ROAM_REFS:`,
`:CAPTURED:` and the quote.

If Emacs has the inbox open, set `inbox_via_emacs = true`. bobo then
appends through `emacsclient --eval`. Emacs keeps the buffer current.

### Save the page source

`\` shows the captured DOM as text. `, p s` saves it as HTML. The default
path is `<slug>.html` in the export directory.

## Shell commands and feeds

`|` pipes the view to a shell command. With a visual selection, it pipes
the selection. The command gets `BOBO_URL` and `BOBO_TITLE`. It runs in
the background. `ctrl+c` stops it.

```
| wc -w
| wallabag add "$BOBO_URL"
```

`[commands]` binds `!1` to `!9` to saved commands. See
[config.md](config.md#commands).

`x` opens the selected link with `BOBO_OPENER`, such as `xdg-open` or
`open`. When a link on a web page points to a local document or a non-web
scheme, following it or opening it with `x` first asks for confirmation and
shows the resolved target. Press `y` to continue; any other answer cancels.
Typed URLs and targets opened from bookmarks or history remain direct.

Page info (`i`) lists the page's RSS, Atom and JSON feeds. Press `y` and
a number to copy one. Press `s` and a number to run `BOBO_SUBSCRIBE_CMD`
with the feed URL as `$1`. Press `a` and a number to save the subscription.

Run `bobo -feeds` or open `feeds:` to read saved subscriptions. Entries are
grouped by day and sorted newest first. `feeds:all` includes entries marked
read; `feeds:NAME` filters by feed title. Press `m` to toggle the selected
entry's read state, `M` to mark the shown entries read after confirmation, and
`R` to refresh. OPML subscriptions can be moved with `bobo -feeds-import FILE`
and `bobo -feeds-export`. Subscriptions are editable in
`$XDG_STATE_HOME/bobo/feeds.toml`; read state and cached entries are in
`$XDG_STATE_HOME/bobo/feeds.json`. `bobo -dump feeds:` prints unread entries;
add `-json` for machine-readable output.

## Forms and login

### Page forms

Switch to page view with `r`. Form controls share the link numbers.
Select one and press `enter`.

- Text fields open an editor. `enter` fills and submits. `ctrl+s` fills
  only.
- Textareas take newlines. `ctrl+enter` submits.
- Select boxes open a picker.
- File inputs open the file finder with all file types enabled. Choose a
  file, review its name, size and the receiving origin, then press `enter`
  to give it to the page. Press `a` to add another on a multiple input,
  `ctrl+u` to clear, or `esc` to cancel. `ctrl+enter` also submits the form.
  Chrome, Firefox 125 and later, and the bobo engine support files.
  Directory uploads are unsupported. The bobo engine allows 15 MiB
  across the current selections in each document. Replacing or clearing a
  selection frees its space. Chrome and Firefox read the original files.
  Choose files accessible to the browser, especially with Firefox Snap.
- Checkboxes, radio buttons and buttons act on `enter`.

Press `R` before you use a form on a page from history or the cache.

Scripts use the same numbers without the TUI. `bobo -dump -controls URL`
lists them. `bobo -dump -do 'fill 2=rust; submit 2' URL` fills and submits
a form, then prints the result. See
[agents.md](agents.md#forms-and-controls).

### Password managers

Press `, a p` on a live login page. bobo fills and submits the form. When
several saved logins match, pick one. On a multi-step login, press `, a p` on
each step, including the one-time code page.

Set `-secrets-provider`, `BOBO_SECRETS_PROVIDER`, or `provider` under
`[secrets]`. The default, `auto`, uses 1Password if `op` is on PATH and
KeePassXC otherwise.

- **1Password.** Install `op` and sign in.
- **KeePassXC Browser Integration.** Enable Browser Integration in KeePassXC and unlock the
  database there. Use `-secrets-provider keepassxc` to select it explicitly.
  The first `, a p` asks you to associate bobo in KeePassXC. Approve it and enter
  a name such as `bobo`. Approve entry access if KeePassXC asks. KeePassXC
  can ask again when bobo fetches the chosen login.
- **KeePassXC CLI.** Set `BOBO_KEEPASSXC_DATABASE` to the database path and
  optionally `BOBO_KEEPASSXC_KEY_FILE`. Select `keepassxc-cli`; bobo asks for
  the master password with masked input and keeps it in memory for the session.
- **Bitwarden.** Install `bw`, sign in, unlock the vault, and export
  `BW_SESSION` in the environment before starting bobo. Select `bitwarden`.
- **pass or gopass.** Select `pass` or `gopass`. Store login metadata such as
  `user: alice` and `url: https://example.test` after the first password line.
  Both providers use their `otp` command for one-time codes.

bobo sends passwords and one-time codes to the browser without printing or
logging them. KeePassXC handles its master password. bobo saves the
association ID and identification key in
`$XDG_STATE_HOME/bobo/keepassxc.json` with mode 0600.

To check KeePassXC on Linux or macOS:

1. Save two logins for an HTTPS test site in KeePassXC. Set up a TOTP on
   one login if the site has a one-time code step.
2. Run `bobo -secrets-provider keepassxc URL`, press `, a p`, and approve
   the association and entry access in KeePassXC. Pick a login and check
   that the form submits. Press `, a p` on the one-time code step.
3. Restart bobo and check that the association is reused. Lock the
   database and press `, a p` again to check the unlock message. Unlock it
   and retry. Deny an entry access prompt and check that no form is filled.

### HTTP authentication

A page behind HTTP basic auth opens a prompt for the user name and the
password. `esc` refuses. On plain `http`, bobo warns first and needs `y`.
Credentials stay in memory for the session, per origin.

Unattended `-dump` runs use `BOBO_AUTH_USER` and `BOBO_AUTH_PASS`. Credentials
are sent only to the requested origin and require HTTPS outside loopback. A
batch authorizes its first origin by default. Set `BOBO_AUTH_ORIGINS` to a
comma-separated list of exact origins to authorize additional origins, for
example `https://reports.example:8443`. Listing an exact `http://` origin
explicitly permits sending credentials there; use that only on a trusted
network. Redirects never authorize a new origin. The same rules apply to
`-serve` requests, which carry credentials only for the duration of one call.

### Single sign-on

Sign-in pages from Okta, Microsoft and Google often change by
themselves. bobo follows them.

- **Waiting pages.** After a form action or a saved login, bobo
  watches the page. The status line shows a spinner and
  `waiting for sign-in…`. When you approve a push on your phone, the page
  navigates and bobo shows the result. A number challenge updates in
  place and stays in view. bobo re-captures at most every 2 seconds while
  the text changes. The watch ends after `-wait-login` (default `2m`).
  `esc` stops it.
- **Popups.** "Sign in with ..." buttons often open a popup. bobo shows the
  popup and marks it `[popup]` in the status line. Fill it as usual. When
  it closes, bobo shows the page that opened it. `ctrl+w` switches between
  the two. bobo follows one popup level. A popup that a popup opens is
  reported, not shown. A popup that a page opens by itself, without a form
  action, is ignored.
- **App links.** Some steps hand off to an app with a link such as
  `com-okta-authenticator:` or `msauth:`. bobo asks
  `open <scheme> link in another app? y/n`. `y` runs `open` on macOS or
  `xdg-open` on Linux, then keeps watching the page. bobo never opens one
  without asking.

Passkeys and security keys (WebAuthn) need a browser window. The bobo
engine follows SSO in the terminal, including code redirects, form posts,
popups and silent renewal in frames. For a six-digit code split across six
single-character fields, `, a p` fills the whole code.

#### Okta FastPass

FastPass needs Okta Verify on the same computer. The sign-in page reaches
it in one of three ways. Your organization picks which.

1. **Loopback.** The page sends requests to Okta Verify on
   `localhost` or `127.0.0.1`. Chrome asks before a site may reach apps on
   your computer (local network access). Headless Chrome cannot ask, so the
   request fails. List your Okta domains in the config file:

   ```toml
   [sso]
   local_access = ["https://*.okta.com", "https://*.oktapreview.com", "https://sso.example.com"]
   ```

   For another site, bobo asks once per origin:
   `<origin> wants to reach apps on this computer (Okta FastPass). allow for this session? y/n`.
   `y` allows it until bobo exits and reloads the page. The permission lets
   a site probe services on your computer, so bobo never gives it by
   default.
2. **App link.** The page opens `com-okta-authenticator:/deviceChallenge?...`.
   Answer `y` at the prompt. Okta Verify opens, and the page polls until
   it answers.
3. **Universal link.** An https link that macOS hands to Okta Verify. A
   headless browser cannot hand it off. Okta then falls back to loopback or
   an app link.

Chrome Enterprise device trust connectors (managed browser profiles) are
not supported.

To test FastPass, use a free Okta Integrator org, Okta Verify on your
phone and on the computer, and an app that requires push or FastPass.
Start `bobo -profile default` on the app's URL, sign in with the form,
and check each step above: the push approval, the number challenge, the
app link prompt, and the local access prompt for a custom domain.

With `-dump`, bobo prints `bobo: app link: SCHEME:...` and refused local
access to stderr and keeps going. The `-do` action `waitnav` waits for the
next navigation. See [agents.md](agents.md#forms-and-controls).

### Keep a session

`-profile DIR` keeps cookies between runs. Existing profile directories
must be owned by the current user and be real directories (or your own
symlink to one); bobo tightens them to mode 0700 and refuses anything else. `-profile default` uses
`$XDG_STATE_HOME/bobo/profile` for Chrome and `$XDG_STATE_HOME/bobo/firefox`
for Firefox. The HTTP engine uses `$XDG_STATE_HOME/bobo/http-profile`.
The bobo engine uses `$XDG_STATE_HOME/bobo/bobo-profile`. It keeps cookies
in `cookies.json`, local storage in `storage/` and IndexedDB in `indexeddb/`.
A pending sign-in also uses `login.json`. All can contain login data.
Close bobo before removing them.
The Firefox snap uses `~/snap/firefox/common/bobo/profile`.
Use an empty directory or a bobo Firefox profile for Firefox. Without a
profile, each run starts fresh.

### Sign in in a browser window

Use a visible browser for an SSO or passkey sign-in that needs a desktop.
For Firefox, add `-engine firefox` to both commands.

```sh
bobo -login https://example.org/
bobo -profile default https://example.org/
```

Sign in and close the browser window before starting the second command.
`-login` opens a blank tab when you omit the URL. It uses the default
profile unless you set `-profile DIR` or `general.profile`. It refuses
`-private`, including `BOBO_PRIVATE=1`. For Chrome, use a full browser binary.
Use `-chrome PATH` to override detection.

In bobo, press `, a b` on a web page while using a persistent profile. bobo
stops the headless browser, opens a visible window and reloads the page
in bobo after you close the window.

With the bobo engine, use the same engine and profile for both commands.

```sh
bobo -engine bobo -login https://example.org/
bobo -engine bobo -profile default https://example.org/
```

The bobo engine borrows Chrome or Chromium, falling back to Firefox.
Use `-chrome PATH` to select a browser, including Firefox. The window
starts with a fresh private profile. Closing it copies cookies from all
sites you visited and local storage from the starting origin into the bobo
profile. With a blank start, only cookies transfer. bobo deletes the
temporary profile and reports counts of cookies, sites and skipped cookies.
Press `esc` or `ctrl+c` in the terminal to cancel before closing the window.

Session cookies last for the next bobo engine session. Cookies with an
expiry and local storage survive later runs. A site can tie a session to
the browser that made it and ask you to sign in again.

On Linux, visible sign-in needs `DISPLAY` or `WAYLAND_DISPLAY`. For a
machine without a display, sign in on another machine with `-login`,
close the browser and stop bobo on both machines, then copy
the engine profile to the destination machine.
Use the same engine on both machines. Keep the profile directory
private. It contains session cookies. Sites may require a new sign-in
after a move.

## Markdown, Org, source, man page, PDF, EPUB and image documents

bobo shows Markdown and Org files as formatted pages. It shows the whole
document, without Readability. `r` toggles the source text.

```sh
bobo README.md
bobo ~/org-roam/some-note.org
```

- A local `.md`, `.markdown`, `.mdown` or `.org` file is read directly.
  The limit is 20 MiB.
- A remote page is a document when the server sends `text/markdown`,
  `text/x-markdown`, `text/org` or `text/x-org`. `text/plain` with a
  matching extension also counts.
- Markdown supports GitHub-style alerts, task lists and footnotes. YAML
  and TOML front matter are hidden. Their `title` and `author` set the
  title and byline.
- Org shows `#+title` as a heading. Headings show TODO states and tags.
  Property and logbook drawers are hidden. `file:` links open in bobo.
  Local `id:` links open the `.org` file with that `:ID:` when found.
  bobo scans the first 5000 files.
- Tables wrap at the reading width. Fenced Markdown code and Org source
  blocks show a language label and use the terminal's color depth.
  `-colors none` turns syntax highlighting off. Image captions can be
  followed by link number.

### Source code

bobo shows program source files with line numbers and syntax
highlighting. It is a read-only viewer.

```sh
bobo internal/ui/model.go
bobo https://raw.githubusercontent.com/owner/repo/main/main.go
```

- A local file is source when its name matches a highlighter language:
  `.go`, `.py`, `.c`, `.rs`, `Makefile`, `Dockerfile` and about 200
  more. `.txt`, `.html`, `.xml` and `.svg` are not source.
- A remote page is source when the server sends a program MIME type,
  such as `text/javascript`, `application/json` or `text/x-python`.
  `text/plain` with a source extension also counts. A GitHub `blob/`
  page is HTML; open its raw URL to highlight it.
- Lines wrap at the reading width. A wrapped line continues after `┆`,
  so the numbers match the file.
- Files over 2 MiB show line numbers without color. Files with NUL bytes
  are refused as binary.
- `r` shows the plain text without line numbers. Dumps print plain text
  with line numbers.
- C and C++ `#include` lines, and Go, Python, JavaScript, TypeScript, and
  Rust imports have numbered links when their language server can resolve
  them. Following a link starts the server only when needed.

#### Line links

Add a line or a range to open a file there. bobo marks the lines in the
gutter with `┃`.

```sh
bobo internal/ui/model.go:330        # as compilers and grep print it
bobo internal/ui/model.go:330-340
bobo 'file:///src/bobo/main.go#L42'  # L42 or L42-L50, as on GitHub
```

A `#name` fragment on any page scrolls to the element with that `id`.
A link to another fragment of the same page moves without a reload.
`H` goes back.

#### Go to definition

In a local source file, press `v` for a cursor, move it onto a name
(`/name` is quickest), and press `gd`. Nothing gets selected on the way.
bobo asks a language server where it is defined and opens that file at
the line. `H` comes back. Normal-mode `gd` uses the first visible source
line.

Press `gr` on a name to show its references grouped by file. Each result
shows the file path, line number, and source line; follow its numbered link
to open that line. Press `H` to return from the references page.

bobo starts the server on the first `gd` and stops it on exit. The first
answer can take several seconds while the server loads the project.

| Language | Server | Workspace root |
|---|---|---|
| Go | `gopls` | `go.work`, `go.mod` |
| C, C++ | `clangd` | `compile_commands.json`, `compile_flags.txt`, `.clangd`, `.git` |
| Rust | `rust-analyzer` | `Cargo.toml` |
| Python | `pyright-langserver --stdio` | `pyproject.toml`, `setup.py`, `setup.cfg`, `.git` |
| TypeScript, JavaScript, JSX | `typescript-language-server --stdio` | `tsconfig.json` or `jsconfig.json`, `package.json`, `.git` |
| Ruby | `solargraph stdio` | `Gemfile`, `.solargraph.yml`, `.git` |
| Zig | `zls` | `build.zig` |
| Lua | `lua-language-server` | `.luarc.json`, `.git` |

The server must be on `PATH`. `[lsp]` in the config file changes or turns
off a server. Remote files have no definitions. A language server
loads the project's build setup: gopls runs `go list`, which can
download the Go toolchain that `go.mod` names, and rust-analyzer runs the
build scripts of a crate. A repository from someone else could run a program
that way, so bobo asks before the first `gd`, `gr` or import link in each
repository. Answer `y` only for code you trust.

bobo remembers a yes in `$XDG_STATE_HOME/bobo/trusted-repositories`
(default `~/.local/state/bobo`), one directory per line. Delete a line to be
asked again. With `-private` the answer holds until bobo exits. Without git
the question is about the workspace root. bobo does not ask again for the
standard library and other code that `gd` leads to from a trusted
repository.

### Man pages

`bobo -man` prints its embedded page; `bobo -install-man` installs it under
`$XDG_DATA_HOME/man/man1` (default `~/.local/share/man/man1`). Pass
`-man-dir DIR` to choose the man root. When `man`
cannot find `bobo`, `man:bobo` and `man:bobo(1)` use the built-in copy.
`man:NAME` or `man:NAME(SECTION)` opens the page `man` finds. A local man
page file opens the same way: `.1` to `.9` with an optional suffix
(`.3p`), `.n`, `.l`, `.man`, and any of them gzip-compressed.

The full manual is also a GNU Info document. `bobo -info` prints it as
plain text; `bobo -install-info` installs `bobo.info` under
`~/.local/share/info` (pass `-info-dir DIR` to choose the directory) and
updates that directory's `dir` file when `install-info` is available. Then
`info bobo`, or `C-h i m bobo` (or `M-x bobo-info`) in Emacs, opens it. If
the directory is not on `INFOPATH`, bobo prints the line to add.

```sh
bobo man:ls
bobo 'man:printf(3)'
bobo /usr/share/man/man1/ls.1
```

`mandoc` formats the page. References to other pages, such as `ctype(3)`
or `git-add(1)`, are numbered links. Without `mandoc`, `groff` formats
plain text with no links. macOS ships `mandoc`. On Debian, install the
`mandoc` package for links. `r` shows the roff source. Remote files with
a man page extension, or the `application/x-troff-man` content type, open
the same way.

### EPUBs

Open a local book with `bobo book.epub` or pass a URL ending in `.epub`
or served as `application/epub+zip`. The file finder lists EPUBs. Local
books resume from the last reading position.

The reader shows the title, author and linked contents, then the chapters
in spine order. It uses the EPUB 3 navigation document, the EPUB 2 NCX
or the spine itself. Use `]]` and `[[` to jump between chapters. The
status line shows the chapter count.

bobo embeds archive images up to 10 MiB and skips remote images. Books
are limited to 100 MiB. Font obfuscation is supported. Encrypted content
requires a DRM-free copy. Use `-dump` with any output format or `-json`
for the chapter count and language.

### Images

Open an image URL or choose a local image in the file finder. The header
shows its name, format, pixel dimensions when known and byte size. Kitty
fits the image to the available width and height and adjusts it on resize.
Press `x` to open it externally.

bobo displays PNG, JPEG, WebP and the first frame of a GIF. It uses
Chrome to render SVG images, including inline SVG image URLs, with scripts
disabled and network requests blocked. The SVG viewport is limited to
4096 pixels per side and 8 Mi pixels. Image sources are limited to 10 MiB
for display. Unsupported formats, unavailable graphics and SVG without
Chrome fall back to text. Dumps and formatted output include metadata and
alt text.

### PDFs

bobo opens local PDF files and PDF URLs. It needs Poppler: `pdftotext`
and `pdfinfo` on `PATH`. Install `poppler-utils` on Debian or Ubuntu.
Run `brew install poppler` on macOS. `BOBO_PDFTOTEXT` picks another
`pdftotext`.

```sh
bobo manual.pdf
bobo -dump -pages 3-5 https://example.com/manual.pdf
```

- A URL counts as a PDF when its path ends in `.pdf` or the server sends
  `application/pdf`.
- The browser still loads the URL. Cookies, `-profile` and basic auth apply.
- The size limit is 100 MiB. Extraction stops after 30 seconds.
- The header shows the PDF's title and author. Without a title, it
  shows the file name.
- Each page starts with a `Page N` heading. `]]` and `[[` jump between
  page headings. The status line shows the page count.
- Text reflows by default. `-pdf-layout`, `BOBO_PDF_LAYOUT=true` or
  `pdf_layout = true` keeps columns and tables. `r` switches between the
  two while reading and stays at about the same place. The choice lasts
  until bobo exits. A remote PDF is fetched again, so this needs a
  connection.
- `-pages N` or `-pages N-M` limits a dump to those pages.
- Scanned PDFs without a text layer show no text. They need OCR first.

## Site rules

A `[[site]]` table in the config file changes how one site loads. It can
rewrite the URL, pick the view, wait for an element, and keep or remove
elements. The status line shows `[rule: …]` when a rule matches. See
[config.md](config.md#site).

## Wayback fallback

`, p a` opens the closest Wayback Machine copy of the selected link or the
current page. After a failed load, a 404 or 410, or an empty page, bobo
offers `, p a` in the status line. The status bar shows the capture date.

These lookups send the URL to the Wayback Machine.

## Cache and offline

bobo saves each page after JavaScript runs. The cache is
`$XDG_CACHE_HOME/bobo/pages`. The TUI reuses a page for one hour. `-dump`
fetches fresh pages by default. Both save new captures.

- `-max-age 30m` sets how long to reuse a page. `-max-age 0` always
  fetches.
- `-offline` reads cached pages of any age. bobo starts no browser and
  makes no requests. Images show as alt text.
- `-no-cache` turns the cache off.
- `-cache-purge` deletes all cached pages and redirects. This is useful after
  signing out of a forge or changing accounts.
- The status line shows the age of a cached page.

bobo caches only `200` responses. It skips profile sessions, URLs with
credentials, HTTP auth and form results. Forge pages fetched with a configured
API token are never saved, and fetching one removes any earlier copy of that
URL. Responses with `Cache-Control: no-store` are not saved either. Pages
cached by an older bobo can be cleared with `-cache-purge`. Local files, PDFs and EPUBs are never cached. The cache keeps the newest pages
up to 200 MB. Set
`max_size` under `[cache]` to change it.

`-private` controls history; it does not disable the page cache. Use
`-no-cache` to disable page cache reads and writes, or `-cache-purge` to remove
existing page captures.

## Images and colors

Images show inline on terminals with Kitty graphics and Unicode
placeholders, such as kitty 0.28+ and Ghostty. bobo probes the terminal
at start. Under tmux, zellij, screen or the Linux console, images show as
`[img: alt]`. Override with `-images on|off`.

bobo fetches images itself, at most 40 per page. Each Kitty image is fitted
to the pane width and limited to 4 MiB encoded. It skips images under
24 pixels. For Rex on iOS/iPad over a remote host, use `-images off` because
Kitty graphics can show artefacts or fail. `-block-resources` (on by default) stops the browser from loading
images, media and fonts. `-block-resources=false` allows them.
With `-engine bobo`, this lets scripts and layout use the dimensions of
downloaded images. The engine checks image headers and limits each body to
4 MiB. It requests fonts and video up to the response headers.

`-colors` sets the color depth: `auto`, `truecolor`, `256`, `16` or
`none`. `none` keeps bold and reverse, so the selected link stays
visible.

## SSH, tmux and kmscon

bobo needs no display server. It runs over SSH and on the Linux console.

`y` copies with OSC 52. The text reaches the terminal you connect from.
In tmux, add this to `tmux.conf`:

```
set -g set-clipboard on
```

Without it, bobo warns on the first copy.

On kmscon and the Linux console (`TERM=linux`), bobo sends no graphics
query. Colors default to 16.

Run bobo as a non-root user so Chromium can use its sandbox. bobo refuses
to start Chromium as root unless you explicitly pass `-no-sandbox`; that
flag disables Chromium's sandbox and should only be used in a trusted,
isolated environment. Browser diagnostics go to `-log FILE` or `BOBO_LOG`.
The log must be a regular file owned by you, is restricted to mode 0600,
and receives at most 1 MiB per bobo process. Without a log path bobo
discards diagnostics, so they cannot corrupt the screen. `-chrome PATH` or
`BOBO_CHROME` picks the browser.

On Ubuntu 23.10 and later, install Chrome or Chromium from a package. A
browser unpacked into your home directory has no AppArmor profile. It
fails with "No usable sandbox!".

## Flags

| Flag | Meaning | More |
|---|---|---|
| `-archive off\|auto\|always` | With `-dump`, use Wayback snapshots. | [agents.md](agents.md#cached-and-offline-dumps) |
| `-block-resources` | Block browser image, media and font requests. On by default. | [Images and colors](#images-and-colors) |
| `-capture` | With `-dump -format org`, open the file in Emacs. | [agents.md](agents.md) |
| `-center` | Center the text column. | [Reading width](#reading-width) |
| `-chrome PATH` | Browser binary for the selected engine. | [SSH, tmux and kmscon](#ssh-tmux-and-kmscon) |
| `-colors DEPTH` | Color depth. | [Images and colors](#images-and-colors) |
| `-completion SHELL` | Print shell completions for zsh, bash, fish, or carapace and exit. | [README](../README.md#shell-completion) |
| `-config PATH` | Config file, or `none`. | [config.md](config.md) |
| `-controls` | With `-dump`, list numbered links and form controls. | [agents.md](agents.md#forms-and-controls) |
| `-do ACTIONS` | With `-dump`, run actions on the page, then print it. | [agents.md](agents.md#forms-and-controls) |
| `-dump` | Print the page to stdout. No TUI. | [agents.md](agents.md) |
| `-engine NAME` | Web engine. Choose `chrome` (default), `firefox`, `http` or the experimental engines `bobo` and `lightpanda`. See [engines.md](engines.md). | [config.md](config.md#general) |
| `-format plain\|md\|html\|org` | With `-dump`, the output format. | [agents.md](agents.md) |
| `-history` | Print history and exit. | [History](#history-and-resume) |
| `-install` | With `-completion carapace`, install the generated spec in the user config directory. | [README](../README.md#shell-completion) |
| `-history-clear` | Delete history and exit. | [History](#history-and-resume) |
| `-images auto\|on\|off` | Inline images. | [Images and colors](#images-and-colors) |
| `-json` | Print dump output or the effective keymap as JSON. | [agents.md](agents.md), [config.md](config.md#keys) |
| `-keys` | Print the effective keymap by mode and exit. | [config.md](config.md#keys) |
| `-later` | Add URLs to the tour and exit. | [The tour](#the-tour) |
| `-links` | With `-dump`, append the link list. | [agents.md](agents.md) |
| `-links-only` | With `-dump`, print only the links. | [agents.md](agents.md) |
| `-log FILE` | Write up to 1 MiB of diagnostics to a private file. | [SSH, tmux and kmscon](#ssh-tmux-and-kmscon) |
| `-max-age DUR` | Reuse cached pages up to this age. | [Cache and offline](#cache-and-offline) |
| `-max-chars N` | With `-dump`, cap each body at N characters. | [agents.md](agents.md#page-through-long-output) |
| `-no-cache` | Turn the disk cache off. | [Cache and offline](#cache-and-offline) |
| `-no-sandbox` | Run Chromium without its sandbox. Required for root; prefer a non-root user. | [SSH, tmux and kmscon](#ssh-tmux-and-kmscon) |
| `-no-serve` | With `-dump`, skip the warm daemon. | [agents.md](agents.md#warm-browser-daemon) |
| `-offline` | Read only from the cache. | [Cache and offline](#cache-and-offline) |
| `-offset K` | With `-dump`, start at character K. | [agents.md](agents.md#page-through-long-output) |
| `-page` | Start in page view. | [Open a page](#opening-pages-and-files) |
| `-pages N\|N-M` | With `-dump` on a PDF, extract these pages. | [PDFs](#pdfs) |
| `-pick [DIR]` | Start the file finder in DIR or the working directory. | [Opening pages and files](#opening-pages-and-files) |
| `-pdf-layout` | Keep PDF columns and tables. | [PDFs](#pdfs) |
| `-print-config` | Print the config in use and exit. | [config.md](config.md) |
| `-private` | Do not read or write history. | [History](#history-and-resume) |
| `-profile DIR` | Keep cookies in DIR. | [Keep a session](#keep-a-session) |
| `-login [URL]` | Sign in in a visible browser, then exit when it closes. | [Sign in in a browser window](#sign-in-in-a-browser-window) |
| `-search URL` | Search URL with one `%s`. | [Search](#search) |
| `-secrets-provider 1password\|keepassxc\|auto` | Pick the interactive password manager. | [Password managers](#password-managers) |
| `-select CSS` | With `-dump`, render only matching elements. | [agents.md](agents.md) |
| `-serve` | Run the warm browser daemon. | [agents.md](agents.md#warm-browser-daemon) |
| `-serve-idle DUR` | With `-serve`, exit after this idle time. Default `10m`. | [agents.md](agents.md#warm-browser-daemon) |
| `-settle DUR` | Extra time for late scripts. Default `2s`. | [Open a page](#opening-pages-and-files) |
| `-timeout DUR` | Page load timeout. Default `30s`. | [Open a page](#opening-pages-and-files) |
| `-tour` | Start at the next tour item. | [The tour](#the-tour) |
| `-tour-clear` | Delete the tour and exit. | [The tour](#the-tour) |
| `-tour-list` | Print the tour and exit. | [The tour](#the-tour) |
| `-urls-from FILE` | Read URLs from FILE, or `-` for stdin. | [agents.md](agents.md) |
| `-version` | Print the version and exit. | |
| `-wait-login DUR` | Watch a sign-in page this long. Default `2m`. | [Single sign-on](#single-sign-on) |
| `-wait-for CSS` | With `-dump`, wait for a selector. | [agents.md](agents.md) |
| `-width N` | Maximum text width. Default 80. | [Reading width](#reading-width) |
| `-yank-markers` | Keep link markers in copies. | [Copy quotes](#copy-quotes) |
