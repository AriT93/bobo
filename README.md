# bobo

<img src="packaging/icons/bobo-128.png" alt="bobo icon: a Bobo doll" width="96" align="right">

A keyboard-driven terminal browser that opens pages in reader mode.
JavaScript runs in headless Chrome or Firefox. Readability extracts the article.
A page view keeps navigation and link lists for search results and
indexes.

bobo is built for a console laptop (Ubuntu Server and kmscon). It also
works in multiplexer panes and over SSH. It needs no display server.

## Where bobo lives

Development happens on Forgejo. GitHub is a read-only mirror for code.
Issues are welcome on GitHub and are copied to the development tracker.
To propose a change, open an issue on GitHub. The mirror does not accept
pull requests.

## Requirements

- Go 1.26+ to build.
- Chrome, Chromium or Chrome Headless Shell by default. bobo finds it, or
  set `BOBO_CHROME` or pass `-chrome PATH`.
- To use Firefox, install Firefox with WebDriver BiDi and run
  `bobo -engine firefox URL`. See the [engine comparison](docs/guide.md#web-engines).
- Poppler for PDFs: `sudo apt install poppler-utils` on Debian or
  Ubuntu, `brew install poppler` on macOS.

On Ubuntu 23.10 and later, install Chrome or Chromium from a package. A
browser unpacked into your home directory has no AppArmor profile and
fails with "No usable sandbox!".

## Install

Install with Go:

```sh
go install github.com/AriT93/bobo/cmd/bobo@latest && bobo -install-man && bobo -install-info
```

Releases from v0.8.0 on install this way.

Or download a release from
[GitHub Releases](https://github.com/AriT93/bobo/releases): tarballs for
Linux and macOS, `.deb` and `.rpm` packages, a macOS installer (`.pkg`) and an
experimental Windows zip. Each release has a `SHA256SUMS` file signed with the
release key in `packaging/allowed_signers`. To check a download, put all of a
release's files in one folder and run `packaging/verify-release.sh FOLDER`
from a checkout.

For the experimental `-engine bobo`, install the separate
[bobo-engine package](docs/install.md) of the same version. For SSO or
passkeys, use `bobo -engine bobo -login URL` and close the browser window
to copy the sign-in into the bobo profile. See the
[sign-in guide](docs/guide.md#sign-in-in-a-browser-window).

Build from a checkout:

```sh
go build -o bobo ./cmd/bobo
```

Debian package, for amd64 or arm64 (default: the host architecture):

```sh
packaging/deb/build-deb.sh [amd64|arm64]   # writes dist/bobo_<version>_<arch>.deb
sudo apt install ./dist/bobo_*_amd64.deb
```

The package depends on `chromium`, `chromium-browser`,
`google-chrome-stable`, `chrome-headless-shell` or the matching `bobo-engine`. It suggests
`1password-cli`. It installs the `bobo(1)` man page, GNU Info manual, and
completion files under `/usr/share/zsh/vendor-completions`,
`/usr/share/bash-completion/completions`, and
`/usr/share/fish/vendor_completions.d`.

Fedora RPM, for x86_64 or aarch64 (build with Go):

```sh
version=$(packaging/version.sh)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$version" -o /tmp/bobo ./cmd/bobo
./packaging/rpm/build-rpm.sh "$version" amd64 /tmp/bobo
sudo dnf install ./dist/bobo-*.rpm
```

The RPM recommends Chromium or the matching `bobo-engine`.
It installs shell completions under `/usr/share/zsh/site-functions`,
`/usr/share/bash-completion/completions`, and
`/usr/share/fish/vendor_completions.d`.

macOS installer, with Go and the Xcode Command Line Tools:

```sh
./packaging/macos/build-pkg.sh   # writes dist/bobo-<version>.pkg
```

The package is a universal binary for Apple Silicon and Intel. It needs
macOS 12 or later and installs `/usr/local/bin/bobo` and the `bobo(1)`
man page, Info manual, and completions under `/usr/local/share`. Install
Chrome, Chromium or bobo-engine separately.
To sign it, set `BIN_SIGN_IDENTITY` and
`PKG_SIGN_IDENTITY`. `sudo ./packaging/macos/uninstall.sh` removes it.

An experimental Windows/amd64 zip is attached to releases. It has only been
build-checked; it has not been run on Windows and is unsupported. Use Windows
Terminal. Browser launch, terminal input, and command cancellation need
testing on a real Windows system. Windows builds do not support the warm
browser daemon; `-dump` uses a private browser and may be slower. Poppler and
mandoc/groff are optional external tools for PDFs and man pages.

The version comes from `git describe --tags --always --dirty`.

### Shell completion

bobo prints completions for zsh, bash, fish, and [carapace](https://carapace.sh).
For zsh, add this to `.zshrc`:

```sh
source <(bobo -completion zsh)
```

Bash and fish can load the installed completion files from the package
directories listed below. To use the output directly, add
`source <(bobo -completion bash)` to `.bashrc`, or run
`bobo -completion fish | source` in fish.

To install the carapace spec into carapace's user config directory, run
`bobo -completion carapace -install`. The command creates the directory and
prints the installed path. It updates a previous bobo generated spec and
leaves an existing file without the `# Generated by bobo` marker untouched.

Rerun it after upgrading so new flags complete.

## Quick start

```sh
bobo https://go.dev/blog/go1.22   # read a page
bobo                              # start empty; press o to open
bobo rust borrow checker          # search
bobo wk: typewriter               # search Wikipedia
bobo README.md                    # read a Markdown file
bobo change.patch                 # read a diff or patch
bobo manual.pdf                   # read a PDF
bobo man:ls                       # read a man page
```

In the reader:

- `j` `k` scroll. `space` and `b` page.
- Type a link number, or `f` and part of the link text, to follow it.
- `H` goes back. `L` goes forward.
- `r` toggles reader and page view.
- `/` finds text.
- `?` shows every key. `q` quits.

Print a page without the TUI:

```sh
bobo -dump URL                    # plain text
bobo -dump -format md URL         # Markdown with numbered links
bobo -dump -json URL              # JSON for scripts and agents
```

Check that JavaScript runs. This prints `JS_OK`:

```sh
bobo -dump -page 'data:text/html,<p id=x>before</p><script>document.getElementById("x").textContent="JS_OK"</script>'
```

Run bobo as a non-root user so Chromium can use its sandbox. bobo refuses
to start Chromium as root unless you explicitly pass `-no-sandbox`; that
flag disables Chromium's sandbox and should only be used in a trusted,
isolated environment.

## Features

- Reader view through Readability, and a page view for link lists.
- Forum and Q&A threads shown as posts, in order.
- GitHub, GitHub Enterprise and Forgejo pull request overviews and commit diffs.
- Numbered links, link filtering, and next and previous page.
- History that reopens pages where you stopped reading.
- A read-later tour.
- Org export, Org and Markdown quotes, and an Org inbox for org-roam.
- Markdown, Org, PDF and EPUB documents, local or remote.
- Local and remote PNG, JPEG, GIF, WebP and SVG images. The viewer fits
  the window on Kitty terminals. Text output shows metadata and alt text.
- Source code files with line numbers and syntax highlighting.
- Page forms with file uploads, 1Password and KeePassXC logins, and HTTP basic auth.
- Single sign-on: popups, push and number challenges, app links and
  Okta FastPass.
- Per-site rules for rewrites, views, waits and filters.
- Wayback Machine fallback for dead pages.
- A disk cache and an offline mode.
- Configurable reader keymaps. Run `bobo -keys` to see your current bindings.
- Shell pipes and numbered user commands.
- Inline images on terminals with Kitty graphics, fitted to the pane width
  and capped at 4 MiB per image.
- OSC 52 copy that works over SSH and tmux.
- JSON dumps and a warm browser daemon for agents.
- An `http` engine for static pages that needs no browser.

## Documentation

- [docs/guide.md](docs/guide.md): the user guide, with a table of every
  flag.
- [docs/keys.md](docs/keys.md): the default key bindings.
- [docs/config.md](docs/config.md): the config file and environment
  variables.
- [docs/engines.md](docs/engines.md): the `chrome`, `firefox`, `http`, `lightpanda` and `bobo`
  engines, and when to use each.
- [docs/agents.md](docs/agents.md): `-dump`, JSON fields and exit codes
  for scripts and coding agents.
- [docs/release.md](docs/release.md): release steps and Homebrew tap notes.
- `man bobo` and `info bobo` after installing the Debian package or the macOS installer.
  User installs can run `bobo -install-man` and `bobo -install-info`. The tarballs carry `bobo.1`, `bobo.info`, and shell files under `share/`. In a checkout, `man man/bobo.1`
  or `bobo man/bobo.1`.
- [docs/linux-checks.md](docs/linux-checks.md): measured performance on
  the deck. `scripts/measure.sh` reproduces it.
- [docs/PLAN.md](docs/PLAN.md): design notes.

## Integrations

- [Agent skill](contrib/skill/README.md) for Claude Code, claude.ai and Codex.

`contrib/emacs/bobo.el` reads pages in an Emacs buffer (`M-x bobo`). It
has link buttons, history, `browse-url` integration and org-roam capture.
It calls `bobo -dump -json` and needs Emacs 29+. See
`contrib/emacs/README.md`.

`contrib/nvim` provides a Neovim 0.10+ Lua plugin with searchable page
buffers and a `:BoboTerm` command. See `contrib/nvim/README.md`.

## Layout

- `cmd/bobo` and `internal/cli`: the command entry point, flags, and mode dispatch.
- `internal/engine`: what bobo needs from a web engine, as neutral types and
  interfaces. `internal/pagedoc` converts documents without an engine.
- `internal/httpengine`: the `http` engine, on `engine/fetch`.
- `internal/browser`: one Chromium process and one reused tab, through
  chromedp.
- `internal/firefox` uses `internal/bidi` to drive Firefox over WebDriver BiDi.
- `internal/reader`: parses the captured DOM. It prefers forum posts,
  else Readability, else the page body.
- `internal/render`: HTML to wrapped terminal lines with numbered links.
- `internal/docs`: Markdown, Org and source code conversion.
- `internal/ui`: the Bubble Tea v2 model.

## Testing

Install Chrome or Chromium, Firefox and Poppler, then run the full suite:

```sh
BOBO_TEST_REQUIRE_CHROME=1 go test ./...
```

Tests find Chrome and Firefox automatically. Set `BOBO_CHROME` to use a specific
executable. With `BOBO_TEST_REQUIRE_CHROME=1`, a missing or unavailable
browser fails the tests. Otherwise browser tests can skip. On macOS,
run browser tests outside the Codex sandbox or point `BOBO_CHROME` to a
standalone `chrome-headless-shell` executable.

[Forgejo CI](.forgejo/workflows/test.yml) runs the full Linux suite, race
tests, and lint on every branch push and pull request. The Linux job
uploads the coverage profile. Pushes to `main` and manual runs also build
both Debian packages and run the full macOS suite before building the
macOS package.

## License

MIT. See `LICENSE`.
