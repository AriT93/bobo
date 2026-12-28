# Web engines

`-engine` or `engine` in `[general]` picks what loads pages. `chrome` is the
default.

| Engine | Use it for | Needs |
|---|---|---|
| `chrome` | Any site, sign-ins, apps built by scripts | Chrome or Chromium |
| `firefox` | JavaScript, forms, popups and sign-ins | Firefox with WebDriver BiDi |
| `http` | Static pages, documentation, simple forms, machines with no browser | Nothing |
| `bobo` | Experimental. JavaScript, forms, popups and tabs | Matching `bobo-engine` and a sandbox |
| `lightpanda` | Experimental. Public pages only | Lightpanda 1.0.11 on PATH |

`lightpanda` always blocks this computer and the local network, even for an
address you type. It has no profiles, local access grants, HTTP sign-in,
forms, popups, live pages or `-serve`. See
[Experimental Lightpanda](guide.md#experimental-lightpanda).

```
bobo -engine http https://example.com/
bobo -engine http -dump https://example.com/
```

```toml
[general]
engine = "http"
```

## Experimental bobo engine

Install the [bobo-engine package](install.md) of the same version as bobo.
Linux and macOS have a sandbox for page processes. Windows lacks one, so
there is no Windows helper. Try `bobo -engine bobo -dump https://example.com/` or set
`engine = "bobo"` in `[general]`. Each origin of a page
runs in a sandboxed process of its own, frames included. The broker handles requests, cookies and local access checks.
See [the process design](../engine/broker/README.md).

Tabs share cookies and local storage. Session storage follows one tab through
navigations. `-profile default` uses `$XDG_STATE_HOME/bobo/bobo-profile`.
The profile keeps cookies and local storage between runs. The 16 MiB HTTP
cache stays in memory. A fresh load bypasses it.
The warm server starts a private broker for each session. HTTP Basic and
Digest work. App links use the usual confirmation. The terminal follows SSO redirects,
form posts, popups and approval pages. For passkeys, use `-login` or `, a b`
with a persistent profile. Passkeys require the browser window. The bobo
engine borrows Chrome, Chromium or Firefox with a fresh profile and copies
cookies and the starting origin’s local storage when you close the window.
See [sign-in](guide.md#sign-in-in-a-browser-window).
The bobo engine runs dedicated JavaScript workers, including classic and module
workers, blob URLs, nested workers and transferable messages. The engine has
limited layout and web APIs. See [web support](../engine/web/README.md).

## What the http engine does

It fetches the page over HTTP, decodes its charset and parses the HTML. No
script runs, so `noscript` content is shown. It follows redirects and meta
refreshes, honours `base href`, and sends GET and POST forms. Markdown, Org,
PDF, EPUB, images and other documents convert as with Chrome. Tabs share
cookies. HTTP Basic and Digest sign-in work. `-serve` works too.

A page that looks built by scripts is reported on the status line, or on
stderr with `-dump`.

## Profiles

`-profile default` is `$XDG_STATE_HOME/bobo/http-profile`. Each engine needs
its own directory. The profile holds persistent cookies (`cookies.json`),
readable by you only. Sign-in passwords stay in memory.

## Limits

- No JavaScript. No popups, `-login`, live pages, `wait` or `waitnav`.
- `-wait-for` checks the page once.
- No layout or CSS. A control counts as hidden only through `hidden`,
  inline `display:none` or `visibility:hidden`, a closed `details` or
  `dialog`, or `type=hidden`.
- No file uploads. A file input is sent empty.
- Form validation covers `required` only.
- A meta refresh is followed when its delay is 5 seconds or less, at most 5
  times.
- No Content Security Policy.
- No HTTP cache, no HSTS and no proxy sign-in prompt. Put proxy credentials
  in `HTTPS_PROXY`.
- SVG images are not drawn.
- The user agent is `Mozilla/5.0 (compatible; bobo)`. Some sites refuse it.

## Access to this computer and the local network

You can open any address yourself. For what a page starts (a form, a meta
refresh), the address the page came from decides:

| Page came from | May reach |
|---|---|
| This computer | This computer and the local network |
| Local network | Local network |
| Public internet, or unknown (through a proxy) | Neither |

With a proxy, a name that this computer cannot resolve is sent to the proxy.
`socks5h` does this, `socks5` does not. A page needs a grant for such a name if
it has one label or ends in `.local`, `.internal`, `.lan` or a similar private
suffix. The proxy can still resolve other names to hosts on its own network,
and a page can reach those.

A redirect through a server limits the request to that server's row. After a
redirect from a public server, a local address needs a grant, even when you
typed the first URL. Grant an origin with `local_access` in `[sso]`, or
answer the prompt.

Firefox also checks page-initiated navigations. Its BiDi events provide
the URL but omit the connected IP address. bobo uses literal local addresses
and localhost names for automatic access. See [Web engines](guide.md#web-engines).

Chrome checks requests made by a page and allows top-level navigations to
local addresses.
