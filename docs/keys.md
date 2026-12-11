# Keys

Press `?` in bobo to see this list. Press `?` again to close it.
A test checks that every key in that help screen appears here.

Open the reader with `-feeds`; use `-dump feeds:`, `-feeds-import FILE`,
and `-feeds-export` for feed list output and OPML.

## Open and move between pages

| Key | Action |
|---|---|
| `ctrl+t` | Open a new tab with the URL prompt. `esc` closes an empty tab. |
| `I`, `shift+enter`, `alt+enter` | Open the selected link in a background tab. In the `f` prompt, or after typing a link number, `shift+enter` or `alt+enter` opens the match in a background tab. Use `alt+enter` where the terminal or multiplexer does not pass `shift+enter` through. |
| `d` | Close the current tab. |
| `u` | Reopen the last closed tab. |
| `z`, `Z` | Move to the next or previous tab. |
| `alt+1`…`alt+9` | Select a tab by number. |
| `o` | Open a URL, existing file or directory, or search. |
| `gh` | Go to the configured home page (`home:` by default). |
| `O`, `ctrl+l` | Open, with the current URL filled in. |
| `↑` `↓`, `tab` | In the `o` prompt, pick a history match. `enter` opens it. |
| `H`, `backspace` | Back. The page comes from memory. |
| `L` | Forward. |
| `B` | Sign in on the current page in visible Chrome. Requires a persistent profile. Closing Chrome reloads the page in bobo. |
| `R` | Fetch a fresh copy. In the feed reader, refresh every subscription. |
| `T` | Follow live page changes. Press again or `esc` to stop. |
| `r` | Toggle reader and page view. For Markdown, Org, source code and diffs, toggle formatted content and raw text; for forge URLs, toggle the forge page and diff view; for PDFs, toggle reflowed text and kept columns. |
| `J`, `K` | In a pull request, open the next or previous commit. On the overview, `J` starts at the first and `K` at the last. |
| `p` | Pick all changes, a commit, or changes since a pushed version. Type to filter and press `enter`. |
| `X` | Hand off a PR review to `gh pr review` on GitHub, or open the PR files page in the browser. bobo does not post reviews or comments. |
| `A` | Open the Wayback copy of the selected link or the current page. |
| `esc` | Cancel a load or live/sign-in watch. Clear the selection. |
| `]]`, `[[` | Follow the next or previous page. Press the bracket twice within 500 ms. In a PDF, jump to the next or previous page heading. |
| `]]`, `[[` in a diff | Jump to the next or previous file. |
| `}`, `{` in a diff | Jump to the next or previous change hunk. |
| `F` in a diff | Pick a file by typing to filter, then press `enter`. |
| `s` in a diff | Toggle split and unified layout. |
| `W` in a diff | Hide or show whitespace-only changes. |
| `J`, `K` | Next or previous commit in a local git range, or in a file's history after `D`. |
| `p` | Pick a commit or version when available. |
| `D` | Show local file or repository changes, or forge history on a forge file page. On a directory page, show all repository changes. |
| `gl` | Open local file history, or history for the current directory. |
| `gc` | Send the current web page to an org-protocol capture template. |

## Scroll

| Key | Action |
|---|---|
| `j` `k`, `↑` `↓` | Scroll one line. |
| `space`, `b` | Page down, page up. |
| `ctrl+d`, `ctrl+u` | Half a page down, up. |
| `g`, `G` | Top, bottom. |
| `+`, `-` | Widen or narrow the text by 4 columns. |
| `=` | Reset to the startup width. |
| `c` | Toggle centered text. |

## Links and controls

| Key | Action |
|---|---|
| `tab`, `shift+tab` | Select the next or previous link or control. |
| `]`, `[` | Same as `tab` and `shift+tab`. |
| `enter` | Open the selected link or activate the control. |
| `f`, or a digit | Follow by number, or filter links by text or URL. |
| `tab`, `↑` `↓` | In the `f` prompt, select a match. `enter` opens it. `esc` cancels. |
| `y` | Copy the selected link, or the page URL. |
| `*` | Toggle a bookmark for the current page, or remove the selected bookmark on `home:` or `bookmarks:`. |
| `x` | Open the selected link or page URL with `BOBO_OPENER`. |
| `t` | Queue links for the tour: `3`, `3-5`, `3,7`, or `*` for all. |
| `.` | Open the next tour item and remove it from the tour. |

## Find

| Key | Action |
|---|---|
| `/` | Find on the page. |
| `n`, `N` | Next and previous match. |

## Capture and save

| Key | Action |
|---|---|
| `E` | Export the view as Org. |
| `C` | Export as Org and open it in Emacs. Needs `BOBO_EMACSCLIENT`. |
| `U` | Open the source as served by the server. |
| `\` | Switch between served source and captured DOM. `/` searches either view. |
| `S` | Save the captured DOM as HTML. bobo asks for the path. |
| `i` | Page info: URL, canonical URL, date, word count, status and feeds. |
| `a`, then a number, in page info | Subscribe to that feed. |
| `y` or `s`, then a number, in page info | Copy the feed URL, or run the external subscribe command. |
| `m`, `M` | In the feed reader, toggle the selected entry's read state; `M` asks before marking the shown entries read. |
| `\|` | Pipe the view, or the visual selection, to a shell command. |
| `!` then `1-9` | Run a command from `[commands]`. `ctrl+c` stops a running command. |

## Visual mode

`v` shows a cursor. Moving it selects nothing until you press `v` or `V`
again, which anchors a selection at the cursor.

| Key | Action |
|---|---|
| `v` | Show a cursor. In cursor mode, start a character selection at the cursor. In a character selection, drop it. |
| `V` | Start a whole-line selection, from reading or from the cursor. In a line selection, drop it. |
| `esc` | Drop the selection and keep the cursor. With no selection, leave cursor mode. |
| `h` `j` `k` `l` | Move the cursor by character or line. |
| `w` `b` `e` | Move by word. |
| `0` `$` | Move to the start or end of the line. |
| `gg`, `G` | Move to the top or bottom. |
| `ctrl+d`, `ctrl+u` | Move by half a page. |
| `/` | Move to a find match. |
| `gd` | In source code, go to the definition of the symbol under the cursor. In normal mode it uses the first visible source line; in cursor mode it uses the cursor. Needs a language server (see the guide). `H` returns. |
| `gr` | In source code, show references to the symbol under the cursor, grouped by file. Follow a numbered result to open its line; `H` returns. Needs a language server. |
| `gb` | In a local source file or local git diff, open the commit that last changed the line. |
| `y` | Copy the selection as text. Needs a selection. |
| `Y` | Copy it as an Org quote. |
| `M` | Copy it as a Markdown quote. |
| `a` | Append it as an Org quote to the inbox file. |
| `c` | Send the selection to an org-protocol capture template as its body. |

Copies drop link markers unless bobo started with `-yank-markers`.

## Prompts and forms

| Key | Action |
|---|---|
| `paste` | Insert into the open prompt. With no prompt open, an `http` or `https` URL opens. |
| `enter` | Fill and submit a form field. In a textarea, add a newline. |
| `ctrl+s` | Fill the field without submitting. |
| `ctrl+enter` | Submit a textarea. |
| `P` | Log in with the configured password manager. bobo fills and submits the form. |
| `ctrl+w` | Switch between a sign-in popup and the page that opened it. `[popup]` in the status line marks the popup. |

## Help and quit

| Key | Action |
|---|---|
| `?` | Toggle this help. |
| `q` | Quit. |
