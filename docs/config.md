# Configuration

bobo reads an optional TOML file. Flags and environment variables can
set most of the same values.

## File location

The default file is `$XDG_CONFIG_HOME/bobo/config.toml`. When
`XDG_CONFIG_HOME` is unset or relative, it is `~/.config/bobo/config.toml`.

- `-config PATH` or `BOBO_CONFIG=PATH` picks another file. That file
  must exist.
- `-config none` or `BOBO_CONFIG=none` turns the file off.
- A missing default file is not an error.

`contrib/config.example.toml` lists the keys with a comment. A test
keeps this copy of it in sync:

```toml
# bobo config file. Copy to ~/.config/bobo/config.toml
# ($XDG_CONFIG_HOME/bobo/config.toml). Every key is optional.
# A flag beats an environment variable, which beats this file.
# Run `bobo -print-config` to see the values in use and where each came from.

[general]
terminal_status = true # report load and resume state to supporting terminals
engine = "chrome"      # web engine: chrome, firefox, http, bobo or lightpanda (experimental); -engine
images = "auto"        # auto, on, or off; -images, $BOBO_IMAGES
colors = "auto"        # auto, truecolor, 256, 16, or none; -colors, $BOBO_COLORS
width = 80             # maximum text width; -width
center = false         # center the interactive text column; -center / BOBO_CENTER
profile = ""           # cookie directory, "default", or "" for none; -profile, $BOBO_PROFILE
export_dir = "~/org/web"   # where E and -format org save; $BOBO_EXPORT_DIR
emacsclient = "emacsclient" # command for C and -capture; $BOBO_EMACSCLIENT
org_protocol = "roam-ref"   # roam-ref or capture; $BOBO_ORG_PROTOCOL
org_protocol_template = "r" # org-protocol template key; $BOBO_ORG_PROTOCOL_TEMPLATE
pdf_layout = false     # keep PDF columns; -pdf-layout, $BOBO_PDF_LAYOUT
opener = "xdg-open"    # command for x; $BOBO_OPENER
subscribe = ""         # command for s in page info, feed URL in $1; $BOBO_SUBSCRIBE_CMD
inbox = "~/org/inbox.org"   # where visual-mode a appends; $BOBO_INBOX
inbox_via_emacs = false     # append through emacsclient --eval
wait_login = "2m"      # watch a sign-in page this long; -wait-login, $BOBO_WAIT_LOGIN

[open]
finder = ""            # external open-prompt finder, e.g. "fzf --reverse"

[obsidian]
vault = ""             # Obsidian vault path; $BOBO_OBSIDIAN_VAULT
folder = "Clippings"   # page note folder; -vault-folder, $BOBO_OBSIDIAN_FOLDER
tags = "clippings"     # comma-separated tags; $BOBO_OBSIDIAN_TAGS
open = "none"          # none, uri, or cli; $BOBO_OBSIDIAN_OPEN
inbox = "Inbox.md"     # vault-relative note path; $BOBO_OBSIDIAN_INBOX

[diff]
palette = "red-green" # red-green or blue-orange
prose = true           # render document diffs as prose

[secrets]
provider = "auto"      # -secrets-provider, $BOBO_SECRETS_PROVIDER

[sso]
local_access = []      # origins that may reach apps on this computer, e.g. ["https://*.okta.com"]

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

[feeds]
refresh = "30m"        # refresh subscriptions when this old

[commands]
# Press ! and the digit. input is text (the view), selection, or none.
# {url}, {title}, and {file} (a temp file with the input) are quoted for sh.
1 = { name = "speak", run = "piper -m en_US-amy-medium --output-raw | aplay -r 22050 -f S16_LE", input = "selection" }
2 = { name = "mpv", run = "mpv {url}", input = "none" }
3 = { name = "edit", run = "${EDITOR:-vi} {file}", interactive = true }

# Customize reader keys with command IDs from bobo -keys.
# [keys]
# leader = ","
#
# [keys.normal]
# "<leader>n" = "tab.new"
# "z" = "none"
# "ctrl+n" = "tab.next"
#
# [keys.visual]
# "ctrl+y" = "visual.copy"
```

`terminal_status` defaults to `true`. Set it to `false` to stop reports to
supporting terminals. Reports require terminal output and a terminal that
identifies itself as Rex or advertises the `Pst` terminfo capability. Resume
reports also require `OSC7577_TOKEN` in bobo's environment. bobo removes URL
credentials and suppresses resume URLs with credential-like query parameters.

## External finder

```toml
[open]
finder = "fzf --reverse"
```

Press `ctrl+o` in the open prompt to suspend bobo and run the finder.
It receives one candidate per line on stdin, with history URLs first,
then bookmark URLs, then absolute file paths from the recursive search
directory. Private sessions omit history URLs. The command prints the
chosen line on stdout. Empty output or a nonzero exit cancels the picker.

Use quotes or backslashes to group arguments. bobo starts the command
directly, so variable references and shell operators stay literal.
An empty `finder` disables the shortcut.

## Precedence

Feed options: `-feeds` opens the reader, `-feeds-import FILE` imports OPML,
and `-feeds-export` writes OPML. `-dump feeds:` prints unread entries.

A flag beats an environment variable. An environment variable beats the
file. The file beats the default. An empty environment variable counts
as unset.

`bobo -print-config` prints the values in use as TOML. A comment after
each value names its source: `flag`, `env NAME`, `config` or `default`.
Then bobo exits.

## Errors

An invalid value is a usage error and exits `2`. The message names the
file and the key, such as `general.width`. An unknown key prints a
warning and is ignored.

In `profile`, `export_dir` and `inbox`, a leading `~/` means your home
directory.

## `[general]`

| Key | Type | Default | Flag | Environment | Meaning |
|---|---|---|---|---|---|
| `home` | string | `"home:"` | none | none | Start page and destination of `gh`. Accepts an internal URL, website, or path. |
| `engine` | string | `"chrome"` | `-engine` | none | Web engine that loads pages. `chrome` uses Chrome or Chromium. `firefox` uses Firefox with WebDriver BiDi. `http` runs no JavaScript and needs no browser. `bobo` is experimental and needs the matching `bobo-engine` next to bobo or on PATH. `lightpanda` is experimental and requires Lightpanda on PATH; leave `profile` and `sso.local_access` empty with it. See [engines.md](engines.md). An unknown name is an error that lists the valid ones. |
| `images` | string | `"auto"` | `-images` | `BOBO_IMAGES` | Inline images: `auto`, `on` or `off`. `auto` probes for Kitty graphics. Kitty uploads are fitted to the pane width and capped at 4 MiB each. For Rex on iOS/iPad over a remote host, use `-images off` because its Kitty graphics rendering can show artefacts or fail. |
| `colors` | string | `"auto"` | `-colors` | `BOBO_COLORS` | Color depth: `auto`, `truecolor`, `256`, `16` or `none`. |
| `width` | integer | `80` | `-width` | none | Maximum text width. Must be positive. |
| `center` | boolean | `false` | `-center` | `BOBO_CENTER` | Center the text column in the interactive reader. |
| `profile` | string | `""` | `-profile` | `BOBO_PROFILE` | Cookie directory. `"default"` is `$XDG_STATE_HOME/bobo/profile` for Chrome, `$XDG_STATE_HOME/bobo/firefox` for Firefox or `$XDG_STATE_HOME/bobo/http-profile` for HTTP. The Firefox snap uses `~/snap/firefox/common/bobo/profile`. Use separate directories for each engine. Firefox requires an empty directory or a bobo Firefox profile. An empty value uses the default directory for `-login` and a fresh profile for normal browsing. |
| `export_dir` | string | `""` | none | `BOBO_EXPORT_DIR` | Where `, o e`, `, o o`, `, p s` and `-format org` save. Empty is the current directory. |
| `emacsclient` | string | `""` | none | `BOBO_EMACSCLIENT` | The emacsclient command for `, o o` and `-capture`. |
| `org_protocol` | string | `roam-ref` | none | `BOBO_ORG_PROTOCOL` | Org protocol endpoint: `roam-ref` or `capture`. |
| `org_protocol_template` | string | `r` | none | `BOBO_ORG_PROTOCOL_TEMPLATE` | Template key passed to org-protocol. |
| `pdf_layout` | boolean | `false` | `-pdf-layout` | `BOBO_PDF_LAYOUT` | Keep PDF columns and tables. By default PDF text reflows. |
| `opener` | string | `""` | none | `BOBO_OPENER` | Command used by `x`, `X` and SSO sign-in to open a URL. Inside Rex, bobo uses `rex-open` when available and no opener is configured. |
| `subscribe` | string | `""` | none | `BOBO_SUBSCRIBE_CMD` | Shell command for `s` in page info. The feed URL is `$1`. |
| `inbox` | string | `inbox.org` in `export_dir` | none | `BOBO_INBOX` | Org file that visual-mode `a` appends to. |
| `inbox_via_emacs` | boolean | `false` | none | none | Append to the inbox through `emacsclient --eval`. |
| `wait_login` | string | `"2m"` | `-wait-login` | `BOBO_WAIT_LOGIN` | How long the TUI watches a page after a form action for navigations and text changes. Also the default for the `-do` action `waitnav`. A positive Go duration. |

## `[obsidian]`

| Key | Type | Default | Flag | Environment | Meaning |
|---|---|---|---|---|---|
| `vault` | string | `""` | `-vault` | `BOBO_OBSIDIAN_VAULT` | Vault directory. Empty prints note content without saving. |
| `folder` | string | `"Clippings"` | `-vault-folder` | `BOBO_OBSIDIAN_FOLDER` | Vault relative folder for page notes. |
| `tags` | string | `"clippings"` | none | `BOBO_OBSIDIAN_TAGS` | Comma separated tags for note front matter. |
| `open` | string | `"none"` | none | `BOBO_OBSIDIAN_OPEN` | Open saved page notes with the configured opener (`uri`) or the Obsidian CLI (`cli`). |
| `inbox` | string | `"Inbox.md"` | none | `BOBO_OBSIDIAN_INBOX` | Vault-relative Markdown note path for visual `, e i`. |

Visual `, e d` reads `.obsidian/daily-notes.json` inside the vault. It uses
the vault root and `YYYY-MM-DD` when the settings file is missing or unreadable.
Invalid JSON produces an error.
Set `folder` to choose a vault-relative directory. The `format` uses local
time and English Moment.js names. It accepts `YYYY`, `YY`, `MMMM`, `MMM`,
`MM`, `M`, `DDDD`, `DDD`, `DD`, `D`, `Do`, `dddd`, `ddd`, `dd`, `d`,
`HH`, `H`, `hh`, `h`, `mm`, `ss`, `A`, `a`, `Q`, `W`, `WW`, `gggg`,
`GGGG`, and `[literal]` text. Use slashes for dated subfolders, as in
`YYYY/MM/YYYY-MM-DD`. Unsupported tokens produce an error.
For a new daily note, bobo copies the optional `template` verbatim, without
expanding variables. Give its vault-relative path without the `.md` extension.

`open = "cli"` uses an `obsidian` executable on PATH, with
`/Applications/Obsidian.app/Contents/MacOS/obsidian-cli` as the macOS fallback.
Enable CLI in Obsidian under Settings > General > Advanced and keep the app running.

The TUI uses the same vault, folder, tags and open settings for `, e o`.

`emacsclient` is split on whitespace and run without a shell. So
`emacsclient -s deck` works.

When no opener is configured, bobo uses `rex-open` inside Rex if it is on
`PATH`. Elsewhere, SSO sign-in uses the platform opener (`open` on macOS,
`xdg-open` on other systems); `x` and `X` need an explicit opener.

## `[notion]`

The TUI and `-dump -notion` use the same data source and connection.

```toml
[notion]
data_source = "your-notion-data-source-id"
title_prop = "Name"
url_prop = "URL"
token_command = ["op", "read", "op://Private/Notion/credential"]
```

| Key | Default | Description |
|---|---|---|
| `data_source` | none | Data source ID. Share the data source with your Notion connection. |
| `title_prop` | `Name` | Name of the data source's title property. |
| `url_prop` | `URL` | Name of the URL property. Set `url_prop = ""` to omit it. |
| `token_command` | none | Command and arguments, run directly without a shell. Standard output supplies the connection token after you confirm a send. |

Nonempty `BOBO_NOTION_DATA_SOURCE`, `BOBO_NOTION_TITLE_PROP` and
`BOBO_NOTION_URL_PROP` override their config keys. A nonempty
`BOBO_NOTION_TOKEN` takes precedence over `token_command` and is removed
from the environment of child processes. Use a credential reference as
the command argument, as in the example.

Before creating a page, bobo checks the data source schema. The title
property must exist and have title type. If the configured URL property
is missing or has a different type, bobo reports that and sends the page
without it. An explicit empty `url_prop` skips the URL property check.

`-dump -notion -dry-run URL` prints the request before schema validation
and requires only a data source ID. A real CLI send needs a terminal on
stdin and an interactive confirmation.

## `[diff]`

`palette` selects the added and removed line colors. Use `red-green` (the
default) or `blue-orange` for an alternate palette.

`prose` renders Markdown, Org, plain text, reStructuredText and AsciiDoc
changes as formatted prose with word-level changes. It defaults to `true`;
set it to `false` to use line diffs for documents.

## `[search]`

| Key | Default | Flag | Environment | Meaning |
|---|---|---|---|---|
| `default` | `https://html.duckduckgo.com/html/?q=%s` | `-search` | `BOBO_SEARCH` | Search URL for input that is not a URL, existing path or host. |

The value must be an absolute `http` or `https` URL with exactly one
`%s`. bobo replaces `%s` with the escaped query.

## `[search.keywords]`

Each key is a keyword name. Each value is a search URL with one `%s`.
Type `NAME: query` to use it. `NAME:` alone opens the site.

Built-in keywords:

| Name | URL |
|---|---|
| `ddg` | `https://html.duckduckgo.com/html/?q=%s` |
| `wk` | `https://en.wikipedia.org/w/index.php?search=%s` |
| `gh` | `https://github.com/search?q=%s` |
| `go` | `https://pkg.go.dev/search?q=%s` |

A config entry adds a keyword or replaces a built-in one. An empty value
removes a built-in keyword. Names use letters, digits, `-` and `_`.
Names ignore case.

```toml
[search.keywords]
so = "https://stackoverflow.com/search?q=%s"
gh = ""
```

## `[cache]`

| Key | Default | Flag | Environment | Meaning |
|---|---|---|---|---|
| `max_age` | `1h` in the TUI, `0s` with `-dump` | `-max-age` | `BOBO_MAX_AGE` | Reuse disk snapshots up to this age. A Go duration such as `30m`. |
| `max_size` | `200MB` | none | `BOBO_CACHE_MAX_SIZE` | Evict the oldest snapshots above this size. |

Sizes take a number of bytes, or a number with `KB`, `MB`, `GB`, `KiB`,
`MiB` or `GiB`.

## `[secrets]`

| Key | Default | Flag | Env | Meaning |
|---|---|---|---|---|
| `provider` | `"auto"` | `-secrets-provider` | `BOBO_SECRETS_PROVIDER` | Password manager for interactive logins. Use `1password`, `keepassxc`, `keepassxc-cli`, `bitwarden`, `pass`, `gopass`, or `auto`. |

`auto` uses 1Password if `op` is on PATH. Otherwise it uses KeePassXC Browser Integration.
See [Password managers](guide.md#password-managers) for setup.

Set `BOBO_KEEPASSXC_DATABASE` and optionally `BOBO_KEEPASSXC_KEY_FILE` to
use the `keepassxc-cli` provider. The master password is requested in the
TUI and held in memory for that session.

## `[sso]`

| Key | Type | Default | Meaning |
|---|---|---|---|
| `local_access` | list of strings | `[]` | Origins that may reach apps on this computer, such as Okta Verify for FastPass. |

Each entry is an origin: `https://*.okta.com` matches every subdomain of
`okta.com`, and `https://sso.example.com` matches only that host. Add your
company's custom Okta domain too. No path. No flag or environment
variable sets this list.

The permission lets a site probe services on your computer. Grant it only
to your identity provider. See
[guide.md](guide.md#okta-fastpass).

## `[keys]`

Bind keys to command IDs in the reader. `bobo -keys` lists the effective
bindings by mode, with IDs and titles. Add `-json` for one object with the
`leader` and a `modes` object whose entries list the `keys`, `command`,
and `title` for each binding. The help overlay and command palette show
the active key assignments. The [default key reference](keys.md) lists
the built-in bindings.

```toml
[keys]
leader = ","

[keys.normal]
"<leader>n" = "tab.new"
"z" = "none"
"ctrl+n" = "tab.next"

[keys.visual]
"ctrl+y" = "visual.copy"
```

The default leader is `,`. Choose a single key other than `ctrl+c` or
`esc`, which are reserved for cancel, and use `<leader>` wherever a
sequence should follow that setting. Changing it also moves the built-in
leader shortcuts, including the double leader for the palette. Key names
use Bubble Tea spellings such as `ctrl+n`, `shift+tab`, `esc`, and `space`.
Use compact sequences like `gd` or separate strokes with spaces, as in
`<leader> ctrl+n`. Uppercase letters and `shift+letter` can be distinct
spellings in terminal input.

If a key fails to continue a pending leader sequence, bobo shows an
`unknown sequence` hint and consumes that key. Press `esc` to clear a
pending leader sequence.

Unbinding an uppercase key such as `"R" = "none"` also frees its
`shift+r` spelling. Bind `shift+r` explicitly to keep it.

A binding replaces the assignment for the same key sequence in that mode.
Use `"none"` to remove an assignment. The `diff`, `pr`, and `feeds` modes
inherit `normal` bindings and apply their own assignments on top. The other
mode tables are `visual`, `follow`, `info`, and `help`.

Unknown mode names or command IDs, malformed key names, and new overlaps
between a binding and a longer sequence are config errors. Built-in pairs
such as `g` and `gg` keep their existing behavior. To add another normal-mode sequence
beginning with `g`, first unbind the single-key `g` assignment. The leader
must be free of single-key bindings.

### Migrating from the old keys

The specialist integrations moved from single keys to small groups under the
leader. The old keys are retired and do nothing unless you bind them. With
the default leader, `, o c` means comma, `o`, then `c`. The group letters
(`, o`, `, e`, `, g`, `, a`, `, p`) only start a sequence; none runs a command
by itself, and a key that does not continue the sequence is consumed with an
`unknown sequence` hint. An old `g` form such as `gO` still jumps to the top
with `g`, and the second key does nothing. Press `esc` to cancel. Changing `[keys] leader` moves
every group. Diff, pull request and feed pages use the same sequences as the
reading view. Visual mode has its own entries, marked below.

| Old key | New sequence | Command |
|---|---|---|
| `gc`, visual `c` | `, o c` (also in visual mode) | `org.protocol` |
| `E` | `, o e` | `org.export` |
| `C` | `, o o` | `org.export-open` |
| visual `a` | `, o i` (visual mode only) | `org.inbox` |
| `gO` | `, e o` | `page.obsidian` |
| `gN` | `, e n` | `page.notion` |
| visual `gN` | `, e n` (visual mode only) | `selection.notion` |
| `D` | `, g d` | `git.changes` |
| `gl` | `, g l` | `git.history` |
| `B` | `, a b` | `auth.visible-browser` |
| `P` | `, a p` | `auth.password-manager` |
| `A` | `, p a` | `archive.open` |
| `S` | `, p s` | `page.save-source` |
| `U` | `, p u` | `view.source` |
| `T` | `, p t` | `view.live` |

The `shift+letter` spellings of these keys are retired with them. The
password-manager and visible-browser controls inside an active login form are
unchanged. Navigation such as `gd`, `gr`, `gg`, `gh`, visual `gb` and `\`, and
the review keys in diff and pull request pages, keep their keys. Keys that
these moves freed are not reassigned.

To keep the old keys, paste this into your config. Each line binds an old key
to its command by ID, and the `, …` sequences keep working beside them. The
`g` forms need the single `g` unbound, as for any new normal-mode sequence
that begins with `g`, so bare `g` stops jumping to the top. `gg` still does.

```toml
[keys.normal]
"g" = "none"
"gc" = "org.protocol"
"E" = "org.export"
"shift+e" = "org.export"
"C" = "org.export-open"
"shift+c" = "org.export-open"
"gO" = "page.obsidian"
"gN" = "page.notion"
"D" = "git.changes"
"gl" = "git.history"
"B" = "auth.visible-browser"
"shift+b" = "auth.visible-browser"
"P" = "auth.password-manager"
"shift+p" = "auth.password-manager"
"A" = "archive.open"
"shift+a" = "archive.open"
"S" = "page.save-source"
"shift+s" = "page.save-source"
"U" = "view.source"
"shift+u" = "view.source"
"T" = "view.live"

[keys.visual]
"c" = "org.protocol"
"a" = "org.inbox"
"gN" = "selection.notion"
```

## `[commands]`

Keys `"1"` to `"9"` bind `!1` to `!9`. Each value is an inline table.

| Field | Default | Meaning |
|---|---|---|
| `name` | none | Label shown in `?` help. |
| `run` | required | Shell command, run with `sh -c`. |
| `input` | `"text"` | What goes to stdin: `text` (the view), `selection` or `none`. |
| `interactive` | `false` | Give the terminal to the command, then redraw bobo. |

In `run`, bobo replaces `{url}`, `{title}` and `{file}` with values
quoted for `sh`. Do not add quotes around them. `{file}` is a temporary
file with the input. bobo removes it when the command ends.

```toml
[commands]
1 = { name = "speak", run = "piper -m en_US-amy-medium --output-raw | aplay -r 22050 -f S16_LE", input = "selection" }
2 = { name = "mpv", run = "mpv {url}", input = "none" }
3 = { name = "edit", run = "${EDITOR:-vi} {file}", interactive = true }
```

## `[lsp]`

Language servers for `gd` in source files. A key is any name or alias
the highlighter knows for the language: `ruby` and `rb` are the same,
as are `typescript` and `ts`. The guide lists the languages with a
default server. Another language, such as `java` or `kotlin`, needs only
a `command`. `bobo -dump -json FILE` shows the name bobo uses for a file
as `source_lang`.

| Field | Default | Meaning |
|---|---|---|
| `command` | see the guide | The server and its arguments. `[]` turns the language off. |
| `markers` | see the guide | Files that mark the workspace root, nearest first. |
| `language_id` | from the language | The LSP `languageId` sent with the file, if the server expects another one. |

The server must speak LSP over stdin and stdout. Many need an argument
for that, such as `stdio` or `--stdio`.

```toml
[lsp.ruby]
command = ["ruby-lsp"]        # instead of solargraph

[lsp.python]
command = ["basedpyright-langserver", "--stdio"]

[lsp.kotlin]
command = ["kotlin-language-server"]

[lsp.c]
command = []                  # no clangd for C
```

## `[forge]`

Pull requests, commits and compares on a forge, read as diffs. The key
is the host name. bobo finds the forge by itself for `github.com` and for
any other host that `gh` knows (in `hosts.yml`). Other hosts are probed
once for a Forgejo or Gitea API. Set `type` when the probe cannot tell,
or when the host is GitHub Enterprise and `gh` is not set up for it.

| Field | Default | Meaning |
|---|---|---|
| `type` | detected | `github` (GitHub Enterprise) or `forgejo` (Forgejo and Gitea). |
| `token_env` | none | Name of an environment variable that holds the token. |
| `token_command` | none | A command and its arguments, run without a shell. Its standard output is the token. |

Tokens are read in this order. GitHub: `GH_TOKEN` or `GITHUB_TOKEN` on
github.com, `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` on other
hosts, then `token_env` and `token_command`, then `gh auth token` for the
host. Forgejo: `token_env` and `token_command`, then `FORGEJO_TOKEN`.
Without a token, bobo sends anonymous requests, which work for public
repositories on github.com.

```toml
[forge."git.example.org"]
type = "forgejo"
token_env = "EXAMPLE_FORGEJO_TOKEN"

[forge."ghe.example.com"]
type = "github"
token_command = ["pass", "show", "ghe/token"]
```

## `[[site]]`

Each `[[site]]` table is a rule for one site. The first match wins.
Rules apply to web pages only. They do not apply to Markdown, Org or PDF
documents.

| Key | Meaning |
|---|---|
| `match` | A hostname. It also matches subdomains. Case and port are ignored. |
| `match_url` | A Go regular expression on the full URL. |
| `rewrite` | Two strings: a regular expression and its replacement. Use `$1` or `${name}` for captures. |
| `view` | Start in `reader` or `page` view. |
| `wait_for` | Wait for a CSS selector, up to `-timeout`. This replaces DOM quiet and automatic scrolling. |
| `settle` | Maximum DOM quiet wait when there is no `wait_for`. `0s` is allowed. |
| `select` | Keep only matching elements, in page view. |
| `strip` | A list of CSS selectors to remove before extraction. |
| `live` | Start following text and navigation changes after load. |

Set exactly one of `match` and `match_url`. A `rewrite` result must be
an absolute `http` or `https` URL without credentials. bobo applies it
once, before redirects.

Use live rules for pages that update themselves:

```toml
[[site]]
match_url = "sidekiq"
live = true

[[site]]
match_url = "/actions/runs/"
live = true
```

These regular expressions match the URL patterns `*/sidekiq*` and
`*/actions/runs/*`.

`-page`, `-select`, `-wait-for` and `-settle` override the matching rule
keys. `-settle` also overrides a rule's `wait_for`. `-wait-for=` clears
the rule's selector.

```toml
[[site]]
match = "reddit.com"
rewrite = ['^https://(www\.)?reddit\.com/(.*)$', 'https://old.reddit.com/$2']
view = "page"
select = "div.sitetable"
strip = [".promoted", "#sidebar"]
```

More examples are in `contrib/sites.example.toml`.

## Environment variables

| Variable | Meaning |
|---|---|
| `BOBO_AUTH_PASS` | Password for HTTP basic auth in `-dump`. Sent only to an approved origin; HTTPS is required outside loopback. |
| `BOBO_AUTH_USER` | User name for HTTP basic auth in `-dump`. |
| `BOBO_AUTH_ORIGINS` | Comma-separated exact origins approved for Basic auth. Also explicitly permits plain HTTP for listed origins. |
| `BOBO_CACHE_MAX_SIZE` | Disk cache size limit. See `[cache]`. |
| `BOBO_CENTER` | `1` or `true` centers the text. See `[general]`. |
| `BOBO_CHROME` | Chromium or Chrome binary. `-chrome` overrides it. |
| `BOBO_COLORS` | Color depth. See `[general]`. |
| `BOBO_CONFIG` | Config file path, or `none`. |
| `BOBO_EMACSCLIENT` | emacsclient command. See `[general]`. |
| `BOBO_EXPORT_DIR` | Export directory. See `[general]`. |
| `BOBO_IMAGES` | Inline images. See `[general]`. |
| `BOBO_INBOX` | Inbox file. See `[general]`. |
| `BOBO_LOG` | File for browser diagnostics. `-log` overrides it. |
| `BOBO_MAX_AGE` | Cache age. See `[cache]`. |
| `BOBO_NOTION_TOKEN` | Notion connection token. Overrides `[notion] token_command` and is removed from child process environments. |
| `BOBO_NOTION_DATA_SOURCE` | Overrides `[notion] data_source`. |
| `BOBO_NOTION_TITLE_PROP` | Overrides `[notion] title_prop` (default `Name`). |
| `BOBO_NOTION_URL_PROP` | Overrides `[notion] url_prop` (default `URL`). |
| `BOBO_OPENER` | Command for `x`. See `[general]`. |
| `BOBO_ORG_FILETAGS` | Tags for `#+filetags:` in Org exports, such as `web,research`. Default `:web:`. |
| `BOBO_ORG_PROTOCOL` | Org protocol endpoint: `roam-ref` or `capture`. See `[general]`. |
| `BOBO_ORG_PROTOCOL_TEMPLATE` | Org protocol template key. See `[general]`. |
| `BOBO_ORG_SETUPFILE` | Path for `#+SETUPFILE:` in Org exports. Unset omits the line. |
| `BOBO_PDF_LAYOUT` | `true` keeps PDF columns. See `[general]`. |
| `BOBO_PDFTOTEXT` | The `pdftotext` program to run. Default `pdftotext` on `PATH`. |
| `BOBO_PRIVATE` | `1` or `true` turns history off. `-private=false` overrides it. |
| `BOBO_SEARCH` | Search URL. See `[search]`. |
| `BOBO_SECRETS_PROVIDER` | Interactive password manager. See `[secrets]`. |
| `BOBO_SUBSCRIBE_CMD` | Feed subscribe command. See `[general]`. |
| `BOBO_WAIT_LOGIN` | How long to watch a sign-in page. See `[general]`. |
| `XDG_CACHE_HOME` | Base of the disk cache. Default `~/.cache`. |
| `XDG_CONFIG_HOME` | Base of the config file. Default `~/.config`. |
| `XDG_RUNTIME_DIR` | Base of the warm daemon socket. |
| `XDG_STATE_HOME` | Base of history, tour, profile and fallback socket. Default `~/.local/state`. |

bobo sets two variables for `|` and `[commands]`: `BOBO_URL` is the page
URL and `BOBO_TITLE` is the page title.
