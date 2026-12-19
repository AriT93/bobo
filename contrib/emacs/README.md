# bobo.el

Read web pages in Emacs through bobo. Needs Emacs 29+ and the `bobo`
program. Works in `emacs -nw`. No other packages are required.

Emacs calls `bobo -dump -json` and shows the `text` field in a read-only
`*bobo*` buffer. It does not render HTML. Fetches run asynchronously.

## Install

With `use-package`:

```elisp
(use-package bobo
  :load-path "~/src/bobo/contrib/emacs"
  :commands (bobo bobo-serve bobo-browse-url)
  :custom
  (bobo-executable "bobo")
  (bobo-capture-directory "~/notes/web/"))
```

With a plain `load-path`:

```elisp
(add-to-list 'load-path "~/src/bobo/contrib/emacs")
(require 'bobo)
```

To open `browse-url` and Org links in bobo:

```elisp
(setq browse-url-browser-function #'bobo-browse-url)
```

## Commands

| Key | Command | Action |
|---|---|---|
| `M-x bobo` | `bobo` | Read a URL or search. |
| `RET`, mouse-1 | `bobo-follow` | Follow the link at point. |
| `TAB`, `S-TAB` | | Next and previous link. |
| `l`, `r` | `bobo-back`, `bobo-forward` | History. |
| `g` | `bobo-reload` | Reload. |
| `o` | `bobo-open` | Open another URL or search. |
| `&` | `bobo-open-external` | Open the link at point, or the page, with `browse-url-default-browser`. |
| `c` | `bobo-capture` | Save the page as an Org file. |
| `t`, `M-x bobo-later` | `bobo-later` | Add the link at point, the URL at point, or the page to the bobo TUI's tour (`bobo -later`). |
| `M-x bobo-serve` | `bobo-serve` | Start the warm browser daemon. |
| `M-x bobo-info` | `bobo-info` | Open the GNU Info manual. |

Fetches use the daemon when one is running.

## Capture

`c` runs `bobo -dump -format org`. The output has `:ID:` and
`:ROAM_REFS:`. Emacs saves it as `YYYYMMDD-slug.org`. With org-roam loaded
it goes to `org-roam-directory` and the database is updated for that file.
Otherwise it goes to `bobo-capture-directory`. Set `BOBO_ORG_FILETAGS` and
`BOBO_ORG_SETUPFILE` in Emacs's environment to change the header.

## Errors

Exit 3 shows "page failed to load" with stderr. Exit 4 shows "no visible
content". Exit 5 shows "bot check". bobo does not work around the check.

## Tests

```sh
emacs -Q --batch -L contrib/emacs -l ert -l contrib/emacs/bobo-test.el \
  -f ert-run-tests-batch-and-exit
emacs -Q --batch -L contrib/emacs -f batch-byte-compile contrib/emacs/bobo.el
```

The tests use a fake `bobo-executable` script and temporary directories.
They need no network and no browser.
