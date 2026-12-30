# Keys

Press ? in bobo to see this list. Press ? again to close it.

The key names are the strings received by bobo. Sequences show keys in order.

Open the reader with -feeds; use -dump feeds:, -feeds-import FILE,
and -feeds-export for feed list output and OPML.

## Help

| Key | Action |
|---|---|
| `, ,, :, [PR] , ,, [PR] :, [diff] , ,, [diff] :, [feed reader] , ,, [feed reader] :, [help] , ,, [help] :, [page info] , ,, [page info] :, [visual] , ,, [visual] :` | open command palette (palette.open) |
| `[PR] ctrl+k, [diff] ctrl+k, [feed reader] ctrl+k, [help] ctrl+k, [page info] ctrl+k, [visual] ctrl+k, ctrl+k` | open full palette (palette.open-all) |
| `q` | quit (app.quit) |
| `, ?, ?, [PR] , ?, [diff] , ?, [feed reader] , ?, [follow prompt] , ?, [help] , ?, [help] ?, [help] enter, [help] esc, [help] q, [page info] , ?, [visual] , ?` | toggle key help (help.toggle) |

## Diff

| Key | Action |
|---|---|
| `[diff] F` | filter files (diff.filter) |
| `[diff] ] ]` | next file (diff.next-file) |
| `[diff] }` | next hunk (diff.next-hunk) |
| `[diff] [ [` | previous file (diff.previous-file) |
| `[diff] {` | previous hunk (diff.previous-hunk) |
| `[diff] s` | toggle split layout (diff.layout) |
| `[diff] W` | toggle whitespace changes (diff.whitespace) |

## Links

| Key | Action |
|---|---|
| `y` | copy link or page URL (link.copy) |
| `0, 1, 2, 3, 4, 5, 6, 7, 8, 9, f` | follow by number or filter (link.follow) |
| `[feed reader] enter, [follow prompt] enter, enter` | open selected link (link.open) |
| `x` | open with external opener (link.external) |
| `[diff] ], ], tab` | select next link (link.next) |
| `[, [diff] [, shift+tab` | select previous link (link.previous) |

## Feeds

| Key | Action |
|---|---|
| `[feed reader] M` | mark shown entries read (feed.read-all) |
| `[feed reader] R` | refresh subscriptions (feed.refresh) |
| `[feed reader] m` | toggle entry read state (feed.read) |
| `[feed reader] r` | toggle raw feed source (feed.raw) |

## View

| Key | Action |
|---|---|
| `R` | fetch fresh page (view.refresh) |
| `ctrl+d` | half page down (view.half-down) |
| `ctrl+u` | half page up (view.half-up) |
| `-` | narrow text (view.width-less) |
| `, p u` | open served source (view.source) |
| ` , [page info] pgdown, [page info] space, ctrl+f, ctrl+v, pgdown, space` | page down (view.page-down) |
| `[page info] b, [page info] pgup, alt+v, b, ctrl+b, pgup` | page up (view.page-up) |
| `=` | reset text width (view.width-reset) |
| `[feed reader] down, [feed reader] j, [help] down, [help] j, [page info] down, [page info] j, ctrl+e, ctrl+n, down, j` | scroll down (view.scroll-down) |
| `[feed reader] k, [feed reader] up, [help] k, [help] up, [page info] k, [page info] up, ctrl+p, ctrl+y, k, up` | scroll up (view.scroll-up) |
| `c` | toggle centered text (view.center) |
| `, p t` | toggle live updates (view.live) |
| `r` | toggle reader and page view (view.toggle) |
| `\` | toggle source view (view.source-toggle) |
| `+` | widen text (view.width-more) |

## Tabs

| Key | Action |
|---|---|
| `d` | close tab (tab.close) |
| `z` | next tab (tab.next) |
| `ctrl+t` | open a new tab (tab.new) |
| `I, [follow prompt] alt+enter, [follow prompt] shift+enter, alt+enter, shift+enter` | open selected link in background tab (tab.background) |
| `Z` | previous tab (tab.previous) |
| `u` | reopen closed tab (tab.reopen) |
| `alt+1, alt+2, alt+3, alt+4, alt+5, alt+6, alt+7, alt+8, alt+9` | select tab by number (tab.select) |

## Visual

| Key | Action |
|---|---|
| `[visual] , e n` | Send selection to Notion (selection.notion) |
| `[visual] , e d` | append selection to Obsidian daily note (selection.obsidian-daily) |
| `[visual] , e i` | append selection to Obsidian inbox (selection.obsidian-inbox) |
| `[visual] M` | copy Markdown quote (visual.copy-markdown) |
| `[visual] Y` | copy Org quote (visual.copy-org) |
| `[visual] y` | copy selection (visual.copy) |
| `[follow prompt] esc, [visual] esc` | exit visual mode (visual.exit) |
| `[visual] b, [visual] e, [visual] w` | move by word (visual.word) |
| `[follow prompt] down, [follow prompt] tab, [visual] ctrl+d, [visual] ctrl+u, [visual] down, [visual] j` | move cursor down (visual.move-down) |
| `[visual] h, [visual] left` | move cursor left (visual.move-left) |
| `[visual] l, [visual] right` | move cursor right (visual.move-right) |
| `[follow prompt] shift+tab, [follow prompt] up, [visual] k, [visual] up` | move cursor up (visual.move-up) |
| `[visual] $, [visual] 0` | move to line edge (visual.edge) |
| `[visual] V` | select whole lines (visual.select-lines) |
| `[visual] v` | show visual cursor (visual.cursor) |

## Navigation

| Key | Action |
|---|---|
| `] ]` | follow next page (nav.next-page) |
| `[ [` | follow previous page (nav.previous-page) |
| `H, alt+left, backspace` | go back (nav.back) |
| `L, alt+right` | go forward (nav.forward) |
| `G, [page info] G, [page info] end, [visual] G, end` | go to bottom (nav.bottom) |
| `g h` | go to home page (nav.home) |
| `[page info] g, [page info] home, [visual] g g, g, g g, home` | go to top (nav.top) |
| `o` | open URL, file, or search (nav.open) |
| `O, ctrl+l` | open with current URL (nav.open-current) |

## Page info

| Key | Action |
|---|---|
| `[page info] enter, [page info] esc, [page info] i, [page info] q` | close page information (page.info-close) |
| `[page info] y` | copy feed URL (page.feed-copy) |
| `[page info] s` | run subscribe command (page.feed-command) |
| `i` | show page information (page.info) |
| `[page info] a` | subscribe to feed (page.feed-add) |

## Pull requests

| Key | Action |
|---|---|
| `[PR] X` | hand off pull request review (pr.review) |
| `[PR] J` | next pull request commit (pr.next-commit) |
| `[PR] p` | pick changes or version (pr.pick) |
| `[PR] K` | previous pull request commit (pr.previous-commit) |

## Commands

| Key | Action |
|---|---|
| `! 1, ! 2, ! 3, ! 4, ! 5, ! 6, ! 7, ! 8, ! 9, [visual] ! 1, [visual] ! 2, [visual] ! 3, [visual] ! 4, [visual] ! 5, [visual] ! 6, [visual] ! 7, [visual] ! 8, [visual] ! 9` | run configured command slot (command.slot) |

## Bookmarks

| Key | Action |
|---|---|
| `*` | toggle bookmark (page.bookmark) |

## Login

| Key | Action |
|---|---|
| `, a b` | sign in in visible browser (auth.visible-browser) |
| `, a p` | sign in with password manager (auth.password-manager) |

## Page

| Key | Action |
|---|---|
| `, e o` | Save page to Obsidian (page.obsidian) |
| `, e n` | Send page to Notion (page.notion) |
| `, p a` | open Wayback copy (archive.open) |
| `, p c` | open current page in a Chrome tab (page.open-chrome) |
| <code>&#124;</code> | pipe view to command (page.pipe) |
| `, p s` | save captured DOM (page.save-source) |

## Git

| Key | Action |
|---|---|
| `, g d` | show local changes (git.changes) |
| `, g l` | show local file history (git.history) |

## Org

| Key | Action |
|---|---|
| `[visual] , o i` | append to inbox (org.inbox) |
| `, o o` | export and open in Emacs (org.export-open) |
| `, o e` | export view as Org (org.export) |
| `, o c, [visual] , o c` | send to org-protocol (org.protocol) |

## Tour

| Key | Action |
|---|---|
| `.` | open next tour item (tour.next) |
| `t` | queue links for later (tour.queue) |

## Find

| Key | Action |
|---|---|
| `/, [visual] /` | find on page (find.open) |
| `[visual] n, n` | next match (find.next) |
| `N, [visual] N` | previous match (find.previous) |

## Source

| Key | Action |
|---|---|
| `[visual] g d, g d` | go to source definition (source.definition) |
| `[visual] g b` | show line history (source.blame) |
| `[visual] g r, g r` | show source references (source.references) |

## Prompts and forms

Text entry, forms and password pickers accept raw typing. Their control keys include:

| Key | Action |
|---|---|
| <code>paste</code> | Insert into a prompt. With no prompt, an http or https URL opens. |
| <code>enter</code> | Submit a form field. In a textarea, add a newline. |
| <code>ctrl+s</code> | Fill a field without submitting. |
| <code>ctrl+enter</code> | Submit a textarea. |
| <code>P</code> | Log in with the configured password manager. |
| <code>ctrl+w</code> | Switch between a sign-in popup and its page. |

In visual cursor mode, press <code>v</code> to start a character selection at the cursor or
<code>V</code> to select whole lines. Copies drop link markers unless bobo started with
<code>-yank-markers</code>.
