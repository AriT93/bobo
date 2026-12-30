# Changelog

All notable changes to bobo are documented here.

This project follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Print shell completions for zsh, bash and fish with `-completion`, and ship them in the packages; `-completion carapace -install` installs the carapace spec (#239)
- Lay out text and blocks in vertical and sideways writing modes, also inside horizontal ones; the contents of flex, grid and table boxes stay horizontal (#230)
- Support scoped custom element registries, also in declarative shadow roots (#230)
- Open the current page in an isolated Chrome tab with `, p c` (#231)
- Support `ElementInternals` and form-associated custom elements (#230)
- Support custom states of elements and the `:state()` selector (#230)
- Support `DisposableStack`, `AsyncDisposableStack`, `Array.fromAsync` and the iterator methods `includes`, `join`, `chunks` and `windows` (#230)
- Give pages keyboard and pointer input with the events, focus and user activation of browsers (#230)
- Size image buttons by their image, or show their alternative text (#230)
- Support 32 and 64 bit AES-GCM tags (#230)
- Support AES-KW keys and key wrapping in Web Crypto (#230)
- Treat detached Web Crypto buffers as empty byte sequences (#230)
- Reflect ARIA element references on elements (#230)
- Support `getAllRecords` and the options of `getAll` and `getAllKeys` in IndexedDB (#230)
- Support `stretch` and `fit-content()` sizes, and keep the shape of images under size limits (#230)
- Search commands, tabs, bookmarks, read-later items, history and current-page links in the `ctrl+k` palette. Use `,,` or `:` for commands only (#236)
- Load lazy images within 1250 pixels of the viewport (#231)
- Expose common SVG element interfaces, including SVG anchor links (#231)
- Report empty HTTP refusal pages and bot checks in dumps and the TUI (#231)
- Choose images from `srcset`, `sizes` and `picture` as the standard says, with `sizes=auto` and natural sizes by pixel density (#230)
- Support `setRangeText`, `select` events and form data events in form fields (#230)
- Preserve default form submission when an input changes to a submit button during a click (#230)
- Refresh disabled state for form-associated custom elements across detached fieldset changes (#230)
- Upgrade custom elements in markup that a page parses into a detached tree (#230)

- Load classic and module worker imports across origins, transfer readable
  streams to workers and share the WebAssembly memory limit (#218)

- Run dedicated JavaScript workers in the bobo engine, with classic and module
  scripts, nested workers, transferable messages and broker-controlled requests
  (#218)

- Lay out CSS grids in the bobo engine and report used row and column sizes
  through `getComputedStyle` (#218)
- Share tracks and named lines across nested grids with CSS subgrid (#218)

- Use `-engine bobo -login URL` or `, a b` to copy a sign-in from a fresh
  Chrome, Chromium or Firefox window into the bobo profile. The terminal
  follows SSO redirects, form posts, popups and approval pages (#218)
- Fill a six-digit one-time code across six single-character inputs with
  `, a p` (#218)
- Choose files in page forms with Chrome, Firefox 125 or later and the bobo
  engine. Confirm the names, sizes and receiving origin before sharing (#218)
- Run pinned WPT frame and messaging tests through the broker with `-frames` (#218)
- `-engine NAME` and `engine` in `[general]` choose the web engine. `chrome` is the default (#214)
- Use `-engine firefox` for Firefox over WebDriver BiDi. It supports JavaScript,
  forms, popups, profiles, visible sign-in, document conversion and the warm
  server. SVG images fall back to text. As in Chrome, a secure page cannot
  send a form over plain HTTP (#217)
- `-engine http` loads static pages and forms without JavaScript or a browser (#215)
- Experimental `-engine bobo` uses a matching `bobo-engine` for JavaScript, forms, tabs, cookie profiles and the warm server (#218)
- Experimental `-engine lightpanda` loads public pages with Lightpanda 1.0.11. It blocks private networks and refuses HTTP credentials (#216)
- Separate `bobo-engine` packages and archives for Linux and macOS. Install the
  same version as bobo to use the experimental engine (#218)
- The bobo engine keeps local storage in a profile, shares it between tabs, caches
  pages in memory and asks before it opens an app link (#218)
- With `-block-resources=false`, the bobo engine loads images and uses their
  dimensions for scripts and layout. It reports blocked cross-origin login
  challenges for subresources (#218)
- Style sheets, layout and scrolling work for scripts in the bobo engine (#218)
- The bobo engine has IndexedDB, streams and compression streams for scripts, and sends forms of up to 16 MiB (#218)
- Frames and popups work in the bobo engine. Each site in a page gets its own sandboxed process (#218)

### Changed

- The UI and CLI use the web engine through `internal/engine`. The page cache and the warm daemon keep engines apart (#214)

### Fixed

- Render nested SVG clips, focal gradients and inherited opacity correctly in the bobo engine (#230)
- Open a document that Firefox reports as a download error instead of a download
- Show history entries that follow a very long one again, and never lose them when the history file is compacted
- Keep every change when two bobo windows change bookmarks, feeds or history at the same time
- Stop converting a PDF whose text is larger than 64 MiB
- Use less time and memory while waiting for a change on a large page
- Keep the time limit of `-dump` when a page opens and closes popups in Chrome
- Notice changes in a live Firefox page again after the page did not answer
- Speed up scripts that go through a form with many fields (#230)
- Choose the right image when `sizes` has `calc()`, `min()`, `max()` or `clamp()` (#230)
- Report errors of custom element constructors as browsers do, make custom elements of copies, and give a component with `delegatesFocus` its focus (#230)
- Stop a sandboxed page process on Linux from sending signals to bobo on systems where only part of the sandbox works
- Keep a page of the bobo engine alive when it removes a frame that is still loading
- Count a WebSocket message as sent before its answer arrives
- Send no field for a custom form control without a name (#230)
- Keep the contents of `<template>` inactive in the bobo engine: images in them no longer load and their handlers no longer run (#230)
- Send one request when the click handler of a submit button submits the form too (#230)
- Send the page address, the chosen `referrer` and the referrer policy with every request of a script, worker, or blank frame. A redirect never makes bobo send more of it (#230)
- Follow the `fetch` rules for redirect modes, aborted bodies and empty form bodies (#230)
- Fire `load` again when a page sets the same image source (#230)
- Wait for initially empty JavaScript pages to render before capture (#231)
- The bobo engine stops a page quickly when its script runs too long inside many nested callbacks (#218)
- The bobo engine loads a lazy image that is not in the page yet only after the page inserts it (#218)
- Pages in the bobo engine keep their article data (JSON-LD), which the reader uses (#218)
- The bobo engine applies a changed XMLHttpRequest timeout to a running request, and reports an empty image source after the scripts that follow it (#218)
- The bobo engine reports invalid characters in XML pages, and rejects `null` as the transfer list of a window message (#218)
- `-do waitnav` no longer times out when the page goes on right after it was captured, such as after a fast sign-in approval
- Content that loads on scrolling is no longer missed when a page renders slowly

### Security

- Never run programs that the git config of a repository names: opening a file in a repository from someone else, or in an archive that contains one, could run a command. Affects 0.7.0 to 0.9.0. The status line does not say "modified" anymore
- Ask once per repository before `gd`, `gr` or an import link starts a language server, which can run code of the repository
- Fill a saved login without asking only on the port it was saved for
- Ask before a background tab or a feed entry opens a local file, a git repository or an app; Emacs and Neovim ask as well
- Limit the memory that a page can make the web engine use for checked downloads
- Keep the bytes of WebCrypto keys from scripts that replaced built-in functions
- Refuse data of other sites that a page requests as a script
- Share the space for site storage and IndexedDB fairly between sites, and reject cookies for a whole registry such as `co.uk.`
- Remove characters that reorder text from pages and feeds, and keep page titles inside their link in the Org inbox
- Do not pass `BOBO_AUTH_USER` and `BOBO_AUTH_PASS` to other programs

## [0.9.0] - 2026-12-25

### Added

- Read local and remote EPUB books with linked contents, chapter navigation, embedded images and dump exports (#209)
- Open local and remote images in a resizable Kitty viewer, with metadata in text output and isolated Chrome rendering for SVG images (#210)

### Changed

- Mirror stable Forgejo releases to GitHub. New GitHub releases stay in draft until every signed release asset is uploaded and verified.

### Fixed

- `go install github.com/AriT93/bobo/cmd/bobo@latest` builds report the module version (for example `0.8.0`) instead of `dev`.

## [0.8.0] - 2026-12-19

### Added

- Configure Notion exports in `[notion]` and load connection tokens on demand with `token_command` (#201)
- Append visual selections to an Obsidian inbox or daily note and open saved page notes with the Obsidian CLI (#181)
- Publish CycloneDX SBOMs and SLSA Build L1 provenance for releases, with offline verification and a Linux/amd64 reproducibility check (#188)
- Fuzzy open finder for history, bookmarks, open tabs and local files, with path completion, `-pick` and optional external finder integration (#198)
- GNU Info manual, `bobo -info` and `bobo -install-info`, with packaged and release copies (#187).

### Changed

- The history file gains an optional sixth field, a visit count, used to rank the open finder. bobo 0.7.0 and older skip lines that have it, so going back to an older version loses those history entries (#198).
- The Forgejo repository moved to the `bobo` organization. Old `ari/bobo` web and git URLs redirect.
- **Breaking:** The Go module moved from `git.turetzky.org/bobo/bobo` to `github.com/AriT93/bobo`. Update imports and use `go install github.com/AriT93/bobo/cmd/bobo@latest` (#173)

### Fixed

- Send inline links to Notion, remove blank lines after code fences, and omit missing or wrongly typed URL properties with a note (#201)
- Keep punctuation attached to reference links in Markdown and Obsidian exports (#181)
- The macOS installer no longer writes AppleDouble `._bobo`, `._bobo.1` and `._bobo.info` files next to the installed files, and `uninstall.sh` removes ones left by older installers (#199).
- `-dump` falls back to a temporary profile when another local process holds the persistent Chrome profile; an explicit `-profile` fails with a clear message (#185).

### Security

- Require owner-signed release tags on main and stage packages in Forgejo drafts. Retries verify existing assets by SHA-256, and the owner publishes after the verified checksum signature is attached (#166).
- Disable shared Go caches in release jobs and credential persistence in CI checkouts, and keep the release API token out of curl arguments (#167).
- Release jobs run on a dedicated `release-linux-amd64` runner instead of the runner shared with pull requests (#167).

## [0.7.0] - 2026-12-13

### Added

- User keymaps: `[keys]` sets the leader, and `[keys.normal]`, `[keys.visual]` and the other modes rebind or unbind (`"none"`) keys by command ID, with validation at load. `bobo -keys` (or `-keys -json`) prints the effective map.
- TUI keys: `gO` saves the page to Obsidian, `gN` sends the page to Notion, and visual `gN` sends the selection. Notion sends always ask y/n and are refused in `-private` sessions.
- Experimental `-dump -notion` sends a page to a Notion data source after confirmation on the terminal (`-dry-run` prints the request). The token comes only from `BOBO_NOTION_TOKEN` and is removed from every child process.
- `-dump -format obsidian` prints a Web Clipper-style note; with `[obsidian] vault` (or `-vault`) it also saves the note into the vault folder (default `Clippings`), and `open = "uri"` opens it in Obsidian.
- A Neovim plugin in `contrib/nvim` (Neovim 0.10+): page buffers with numbered links, history, read-later, Org capture and `:BoboTerm`.
- Experimental, unsupported Windows/amd64 release zip (build-checked only); CI now builds and vets for `GOOS=windows`.
- `contrib/rex/bobo-pane` opens a URL in a bobo split next to the current Rex pane; set it as `$BROWSER` in Rex. `docs/guide.md` has an `init.lua` action example.
- Fedora RPM packages for x86_64 and aarch64.
- `bobo -man` prints the embedded manual page, and `bobo -install-man` installs it for `man bobo`.
- A `home:` start page with bookmarks, unread feeds, queued tour stops and recent history; `bookmarks:` lists saved pages, and `*` toggles bookmarks.
- `[general] home` configures the start page and `gh` destination.
- A Bobo doll icon. The Debian package installs it with a desktop entry, and the macOS installer shows it.
- `gc` and visual-mode `c` send a page or selection to org-protocol.
- An agent skill (`contrib/skill`) that teaches Claude Code and Codex to read pages with `bobo -dump`.
- A command palette: `:` or `,,` opens a fuzzy finder over every command that applies to the current view, with its keys, and runs the one you pick.
- `,` is the leader key; `,?` shows the key help. After `g` or `,` the status bar lists the keys that can follow.

### Changed

- **Breaking:** Org, export, Git, sign-in and page tools moved under the leader (default `,`): `, o c`/`, o e`/`, o o` (org-protocol, Org export, export and open), visual `, o i` (inbox), `, e o`/`, e n` (Obsidian, Notion; visual `, e n` sends the selection), `, g d`/`, g l` (local changes, history), `, a b`/`, a p` (visible browser, password manager), `, p a`/`, p s`/`, p u`/`, p t` (Wayback, save source, served source, live updates).
- **Breaking:** The old keys `gc`, `E`, `C`, `gO`, `gN`, `D`, `gl`, `B`, `P`, `A`, `S`, `U`, `T`, their `shift+letter` spellings, and visual `a`, `c` and `gN` no longer do anything. "Migrating from the old keys" in docs/config.md has a `[keys]` snippet that restores them.
- A leader pressed after a pending `g` or `]` starts a new sequence.
- TUI commands run through their own handlers from both keys and the command palette, so the palette no longer replays default keys. Groundwork for user keymaps.
- Inside Rex, `x`, `X` and SSO sign-in open links with `rex-open` (on the machine running the Rex app) when no opener is configured. SSO sign-in now also honours `general.opener` / `BOBO_OPENER`.
- Kitty image uploads are capped at 4 MiB each (Rex drops images of 10 MB or more); docs suggest `-images off` for Rex on iOS/iPad over a remote host.
- Every key is bound to a named command. The `?` help, `docs/keys.md` and the man page KEYS section are generated from that table (`go generate ./...`).
- In visual mode, `c` sends the selection to org-protocol; it no longer toggles centered text there.
- The man page covers the tour, Org export and capture, the inbox, org-roam notes and the Emacs package, lists the bookmarks file, and includes a KEYS section.

### Security

- Plain CLI output (feed lists, dump titles, links, batch headings and
  errors) no longer passes terminal control sequences from pages and feeds
  to the terminal. Raw HTML and source output is sanitized on a terminal and
  stays byte-exact when redirected (#160).
- `home:` dumps no longer read browsing history, including with `-private`
  (#162).
- Forge pages fetched with an API token and responses marked
  `Cache-Control: no-store` are no longer kept in the page cache, and
  fetching one removes an earlier copy. New `-cache-purge` clears the page
  cache (#163).
- Chromium no longer runs with `--enable-unsafe-swiftshader` (it came with
  chromedp's `DisableGPU`). As root, bobo refuses to start Chromium without
  its sandbox unless `-no-sandbox` is given (#164).
- Persistent profile directories must be owned by you; bobo makes them mode
  0700 and follows only your own symlinks. The `-log` file must be a regular
  file owned by you, is kept at 0600 and is capped at 1 MiB per process
  (#170).
- Feed, resume and HTML export files are written atomically, and history and
  inbox appends refuse links you don't own and hard-linked files (#171).
- Unattended basic auth (`-dump`, batches, `-serve`) is sent only over HTTPS
  or to loopback, and only to the first URL's origin. `BOBO_AUTH_ORIGINS`
  lists extra origins, including plain-HTTP ones, that may receive it. The
  warm daemon protocol is now 10, so an older daemon is not sent credentials
  (#161).
- History, saved tabs, terminal resume reports and the page cache drop
  credentials, tokens and signatures from URLs, and skip OAuth, OIDC and SAML
  callback pages. Ordinary queries and reading positions are kept as they
  are (#169).
- A link on a web page that leads to a local file, man page, local repo or
  another app now asks before opening, in bobo and through `x`. Typed URLs,
  bookmarks and history do not ask. The opener only receives a valid URL
  (#172).
- CI and release actions are pinned to commit SHAs, Go is 1.26.12 and logged
  in every job, and Renovate asks for review of action and Go toolchain
  updates (#168, #165).

### Fixed

- Reader view no longer rejects real articles: a page that declares itself an article (`og:type`, `article:published_time` or JSON-LD) or has one headed `<article>` skips the title-word check and may be short, and on short pages with site chrome around a `<main>` or single `<article>` the reader text keeps only that landmark instead of the masthead navigation. (#186)
- Concurrent inbox appends no longer fail while the inbox file is being created; an append waits briefly for the creator's temporary second link to go away.
- Reloading a page after cancelling its load no longer fails with `ERR_ABORTED`. A cancelled navigation is now stopped before the cancel returns, even when the server never answers (#184).
- A leader sequence typed in the help or info overlay is matched as a whole instead of splitting and running its last key (`, o d` closed the tab).
- Key safety: a key that does not continue a leader sequence is consumed with an "unknown sequence" hint instead of running on its own (`,d` no longer closes the tab, `,q` no longer quits); `esc` clears a pending leader. A typed or pasted leader stays literal in follow, diff-file and PR filters. Unbinding an uppercase key also frees its `shift+letter` spelling. `ctrl+c` and `esc` are rejected as the leader.
- The man page showed a garbled character instead of the `\` key that switches source views.

## [0.6.0] - 2026-12-10

### Added

- Open multiple reading tabs with `ctrl+t`, switch with `z`/`Z`, and reopen a closed tab with `u`.
- `alt+enter` opens a link in a background tab, like `shift+enter`, for terminals and multiplexers such as zellij that do not pass `shift+enter` through.
- `-resume` restores every open tab in a session.
- RSS, Atom, RDF and JSON Feed subscriptions with OPML import/export, read state and a feed list (`bobo -feeds`).
- `U` opens the main document source as served; `\` switches between it and the captured DOM. `view-source:URL` works in the open prompt and `-dump`.
- `T` follows pages that update themselves, with optional `live = true` site rules.
- Reports page loading and sanitized resume commands to supporting terminals. Set `[general] terminal_status = false` to disable reports.
- `r` on a PDF switches between reflowed text and kept columns and tables, at about the same reading position.
- DOM-quiet settling for late JavaScript content, bounded lazy-content scrolling, and recapture of client-side route changes after page controls.
- `gd` works from normal mode on the first visible source line, as well as from the cursor in visual mode.
- `gr` shows language-server references grouped by file, with links to each source line.
- Source imports and C/C++ includes have numbered links resolved on follow through language-server document links or definitions.

### Fixed

- Buttons show their name instead of `[button]` or `[submit]`: their text, `aria-label`, `aria-labelledby`, `title`, or the alt text or title of an icon inside.
- Pages that render after `fetch` or XHR data arrives (React and similar) are captured with that content, not their loading placeholder. Waits stay within `-settle`, and analytics beacons are not waited for.
- Starting `bobo` without arguments no longer shows "stdin: invalid argument".
- In Rex, the screen no longer shifts down a row while pages load. The shift left text from the previous page beside the new one until the window was resized. Terminal status reports are now sent as raw escape sequences instead of printed lines.
- Existing directory paths, including `.` and `..`, open locally instead of as searches. `D` and `gl` work from a directory page.
- `D` opens Forgejo file history after a sign-in redirect by using the requested forge URL.
- `D`, `gl` and `gb` found no history for a file opened through a symlinked directory.
- Script-triggered app links are observed after load, and pages still mutating at the settle cap report `settled=false`.

## [0.5.0] - 2026-12-07

### Added

- After `D` on a local file, `J` and `K` step through that file's commits, ending at its uncommitted changes. `D` also works when bobo was started outside the repository.

## [0.4.0] - 2026-12-07

### Added

- Forge pull request overviews and diffs for GitHub, GitHub Enterprise and Forgejo, with commit/version navigation and read-only review handoff.
- Prose diffs for Markdown, Org and text documents, with word-level changes, word counts and a `[diff] prose` setting.
- Structured readable views for `.diff` and `.patch` files, unified diffs piped on stdin, generated-file expansion, file/hunk navigation, split and unified layouts, whitespace filtering, and `-dump -json` diff details. The `[diff] palette` setting supports red/green and blue/orange colors.
- Local `git:` commit, range, file-history, and range-diff views; repository status and working-tree diffs.
- `D` opens file history from GitHub and Forgejo file pages.

### Fixed

- `bobo` no longer hangs when stdin is a pipe that stays open. Piped input loads in the background behind a "reading from stdin" page that `esc` cancels, and slow producers such as `gh pr diff` arrive in full.
- The temporary directory for piped input is removed when a later option check fails.

## [0.3.0] - 2026-12-06

### Added

- Ruby (`solargraph stdio`) and JSX (`typescript-language-server`) language servers for `gd`.
- Man pages: `bobo man:ls`, `man:printf(3)` and local `.1`–`.9` files (also gzip-compressed) are formatted by mandoc, with cross-references as links. Without mandoc, groff formats plain text. `-dump -json` reports `doc_type: "man"`.
- `-completion carapace` prints a carapace spec for shell completion of every flag and its values.
- The macOS installer installs the `bobo(1)` man page to `/usr/local/share/man/man1`, and the uninstaller removes it.

### Changed

- Visual mode starts as a cursor: `v` shows it and moving selects nothing. `v` or `V` again starts a selection at the cursor, and `esc` drops the selection before leaving. `gd` and `/` work from the cursor without selecting the text in between.
- `[lsp]` keys accept any language name or alias (`ruby` or `rb`, `typescript` or `ts`), and a new `language_id` field sets the LSP languageId.

## [0.2.0] - 2026-12-06

### Added

- Source code view: program files (`.go`, `.py`, `Makefile` and others chroma knows) open with line numbers and syntax highlighting, locally or over http(s) by MIME type or extension. `r` shows the plain text.
- Line links: `file.go:42`, `file.go:42-50` and `#L42`/`#L42-L50` fragments open a source file at the line and mark it. `#id` fragments scroll any page. Links within the same page move without a reload.
- Go to definition: `gd` in visual mode asks a language server (gopls, clangd, rust-analyzer, pyright, typescript-language-server, zls, lua-language-server) where the name under the cursor is defined and opens it there. `[lsp]` in the config file changes or turns off servers.
- `-dump -json` reports `doc_type: "source"` and `source_lang` for source files. `-format md` prints a source file as a fenced code block.

### Changed

- Syntax highlighting uses chroma v3.
- Update chromedp to v0.24.6.

## [0.1.3] - 2026-12-05

### Fixed

- Release workflow: re-running it for a tag that already has a release reuses that release and uploads only missing files instead of failing with HTTP 409.

## [0.1.2] - 2026-12-05

### Added

- Signed releases: the tag and SHA256SUMS are signed with the owner's release key (`packaging/allowed_signers`); `docs/release.md` explains how to verify.

## [0.1.1] - 2026-12-05

First published release. Same code as 0.1.0, whose release publishing failed.

### Fixed

- Release workflow: install jq in the publish job.

## [0.1.0] - 2026-12-05

First tagged release.

The agent key signed the `v0.1.0` tag, so it fails verification against the
release key in `packaging/allowed_signers`. Tags from `v0.1.1` onward verify
against the release key.

### Added

- Read web pages in a keyboard-driven terminal reader with JavaScript support.
- Export pages and quotes to Org, Markdown, and an org-roam inbox.
- Use numbered links, search, pagination, history, and read-later tours.
- Read Markdown, Org, and PDF documents, with optional PDF layout support.
- Fill forms and sign in with 1Password, KeePassXC, and other password providers.
- Use site rules, a disk cache, offline snapshots, and Wayback Machine fallback.
- Dump pages as plain text, Markdown, HTML, or JSON for scripts and agents.
- Run a warm browser daemon and package bobo for Debian and macOS.

### Changed

- Improve article extraction, page navigation, rendering, and terminal support.
- Add safeguards for browser access, secrets, and sign-in flows.
- Expand automated tests, coverage reporting, and lint checks.
