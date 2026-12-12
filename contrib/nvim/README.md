# bobo.nvim

Read web pages in Neovim through the `bobo` command line program. Requires
Neovim 0.10+ and bobo on `PATH`. Pages are fetched asynchronously with
`bobo -dump -json` and rendered into ordinary read-only buffers, so normal
searching, yanking, and text motions work. `:BoboTerm` opens the full TUI in
a terminal split.

## Install

For a local checkout, with lazy.nvim:

```lua
{
  dir = "~/dev/git/bobo/contrib/nvim",
  name = "bobo.nvim",
  opts = {},
}
```

Or add `~/dev/git/bobo/contrib/nvim` to `runtimepath` and call:

```lua
require("bobo").setup({})
```

To use `gx` on web URLs for bobo, opt in with
`require("bobo").setup({ hijack_gx = true })`. The default leaves `gx`
alone. Set `executable` or `extra_args` in setup to customize invocations.

## Commands and keys

`:Bobo [url or search]` opens a page; without an argument it prompts.
`:BoboOpen`, `:BoboFollow [number]`, `:BoboBack`, `:BoboForward`,
`:BoboReload`, `:BoboLater [url]`, `:BoboExternal`, `:BoboCapture`,
`:BoboServe`, `:BoboTerm [url]`, and `:BoboCancel` provide corresponding
actions. `:BoboLater` accepts a line range and queues one URL per line.

In page buffers, `<CR>` and `gx` follow a link, `<Tab>` and `<S-Tab>` move
through markers, `f` asks for a number, `H`/`L` navigate history, `R`
reloads, `o` prompts to open, `&` opens in the external browser, `t` adds
the link or page to the tour, and `q` closes the window.

Use `:checkhealth bobo` to check the configured binary. See
`doc/bobo.txt` for help.

## Smoke test

```sh
nvim --headless -u NONE -l contrib/nvim/tests/smoke.lua
```
