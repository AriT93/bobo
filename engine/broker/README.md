# Processes of bobo-engine

The reasons are in [ADR 0002](../../docs/adr/0002-engine-process.md).

| Package | Part |
| --- | --- |
| `cmd/bobo-engine` | the program, both as broker and as content process |
| `internal/engineproc` | bobo's side: starts the broker and uses its pages |
| `engine/ipc` | the protocol of both connections |
| `engine/broker` | trusted: requests, limits, the watchdog |
| `engine/sandbox` | starts and confines a process |
| `engine/content` | runs the scripts of one page |

`bobo-engine check` starts a page and describes its sandbox.

`bobo-engine dump URL` loads a page, runs its scripts and prints the document. Console, title and address go to standard error.

## A page

`Broker.Open` requests the document and starts a process for it. It returns when the process is ready, and the document goes on arriving. Then:

- `Page.Settle` waits for the load event and until nothing happens for a time. A page with an endless timer counts as quiet when it makes no requests and does not change the document. `Lazy` in the answer tells that a script waits for something to scroll into view.
- `Page.Document` returns the address, title and HTML as they are now, without scripts if asked. With `Labels`, a link whose rendered text differs from its text content, such as a hidden one, gets a `data-bobo-link-label` attribute. This is what the other backends capture with `internal/engine/pagejs`.
- `Page.Eval` runs a script.
- `Config.OnConsole` and `Config.OnNavigate` get what the page says and where it wants to go. The broker does not follow a navigation. That is for the caller, with a new page.

What the page says is only checked, not believed: an address must have the origin that the broker loaded, a navigation must be http or https, and text has a limit.

The broker decides over requests. It knows the origin, the address space and the content security policy of the response, and applies the policy to each redirect. A script from another site without CORS reaches the process, because it has to run there. HTML, JSON, XML and archives do not. A style sheet from there reaches it too, but nothing else does under the destination `style`: the type must be `text/css`. With heavy resources enabled, an opaque image response must have an image
type. The content process reads the dimensions. The broker reports a
cross-origin subresource auth challenge as blocked and refuses credentials.
HttpOnly cookies never reach the process.

[engine/web](../web/README.md) has the DOM and its gaps. The referrer policy of the document is ignored.

A request with `keepalive`, as `sendBeacon` makes it, goes on when its page is gone: a body of at most 64 KiB, 16 at a time for a page and 64 for all, for at most 30 s.

`ws.open` connects a WebSocket with the mixed content, `connect-src`, cookie and address space rules of fetch, and `ws.send` sends to it. The broker does the framing, so the process sees whole messages only. A message is at most 4 MiB, a page has 32 connections and all pages 256, and a page opens at most 20 a second after 100.

The host sends a selection with `page.files`. The broker checks the origin
and document lifetime, then streams the bytes to that document, including
in a frame. Only the host can start this exchange. The broker counts the
current selection per input against a 15 MiB limit per document, leaving
1 MiB for multipart headers and other form fields.

A navigation is checked: GET without a body, or POST with a body in one of the three content types of a form, 20 a second after 100. A body of more than 128 KiB comes as the body of a `navigate.post` request, one at a time, and is at most 16 MiB.

## Sign-in

A host can start a profile broker just for `login.import`. It cannot open
pages. A content process that sends this request breaks the protocol.
The broker checks cookies with the Jar and local storage with the normal
area limits. A single atomic replacement of `login.json` commits the
snapshot. Before opening pages, the next broker writes the local area and
persistent cookies, then removes the journal. An interrupted recovery
replays both writes. Session cookies stay in that broker’s memory.

## Storage

The broker owns local storage by origin and session storage by tab and origin.
The first getter reads a snapshot. Writes take effect in broker order, so the
last write wins. A writer that missed a revision reads a new snapshot. Other
pages of the origin receive local changes in order as storage events. Up to 256
changes or 16 MiB wait for a page. Beyond that the oldest are dropped, and the
page reads the area again.

Each area holds up to 5 MiB of keys and values, 4096 keys and 64 KiB per key.
Memory holds 512 areas and 64 MiB. Areas that no open page uses make room first.
Only a profile writes to disk: a file per origin in `storage/`, written at most
once a second and on close. The files that were used least recently go when there
are more than 4096, or 256 MiB. A damaged file counts as empty. A crash can lose
the last second. Session storage ends with the tab, or earlier when memory runs
out.

## Frames and popups

### Processes

A page, its frames and the popups that it opened form a **group**. Popups with
`noopener`, and pages that a `Cross-Origin-Opener-Policy` cuts off, get a group
of their own. In a group each origin has one process:

- A frame of the origin of its parent, or of any other document in the group,
  runs in the process of that origin. Such documents may reach each other's DOM.
- A frame of another origin runs in another process, always. If no process is to
  be had, because of a limit, the frame stays empty. It never falls back to a
  process that is there.
- An opaque origin, as of a sandboxed frame or a `data:` URL, is equal to no
  other. Each such document has a process for itself.
- `about:blank` and `srcdoc` documents have the origin of what made them, unless
  a sandbox takes it away.

So a process holds one origin, and all that is in it may be read by a page that
takes it over. The rest of the design keeps everything else out.

The process of the main document starts as before. Nothing here costs a page
without frames more than a few small structures in the broker.

### Who decides what

The broker owns the tree of frames and the facts about each document: address,
origin, address space, policies, sandbox flags, top-level site, and whether an
ancestor is of another site. These come from responses and from the parent
document, never from the process of the document.

| Question | Decided by |
| --- | --- |
| which process a document goes to | broker, from the final URL and the sandbox |
| who sent a message | broker, from the connection that it came by |
| whether a message fits its `targetOrigin` | broker, against the document that is there at delivery |
| who may navigate whom | broker |
| `X-Frame-Options`, `frame-ancestors`, `frame-src`, mixed content, local access, for each redirect | broker |
| sandbox flags | the process of the parent says those of the element. The broker adds those of the parent document and of the policy of the response |
| whether a popup or a navigation of the top follows a user action | broker, from bobo |
| what runs without `allow-scripts`, policies in `meta` elements | the process of the document. That protects honest pages only |

A document has a number, and a request names its document: `fetch@7`. Without a
number it is from the first document of the process. A process can name only
documents that the broker gave it. As those are all of one origin, a false number
gains nothing that the process did not have.

A frame has a number too. A process may name every frame of its group, as scripts
can reach all of them through `parent`, `frames` and `opener`. A frame of another
group does not exist for it.

### Messages

| From a content process | |
| --- | --- |
| `frame.new` | an element got a browsing context. Gives its number, and that of its empty document unless a sandbox makes that opaque |
| `frame.set` | the name or the sandbox of an element changed. Only from the process of the parent |
| `frame.remove` | the element is gone. Only from the process of the parent |
| `frame.navigate` | a frame should load an address, `srcdoc` or `blob:` text |
| `frame.info` | parent, opener, children, and whether it is closed |
| `frame.find` | a frame by its name. Names of other frames are never sent |
| `frame.message` | `postMessage`, with the target and the `targetOrigin` |
| `frame.loaded` | the load event of a document has passed |
| `frame.open`, `frame.close` | `window.open` and `window.close` |
| `port.message`, `port.close` | for a `MessagePort` that went to another process |

| To a content process | |
| --- | --- |
| `frame.commit` | a document comes to this process. `load` with its body follows |
| `frame.unload` | a document leaves this process |
| `frame.done` | a frame in another process has loaded, or a navigation led nowhere |
| `frame.fragment` | another process changed only the fragment of the address |
| `frame.deliver` | a message with the frame and origin that it is from |
| `port.message`, `port.close` | |

What goes to a process waits in a queue of its own, in order, so a process that
does not read slows nobody else.

`postMessage` data is written by the process that sends and read by the one that
receives, in a JSON form of `structuredClone`. The broker looks at its size only.
Captured HTML has the element of a frame without its document, as with Chrome and
Firefox.
A port that goes to another process leaves a relay behind. The broker knows the
two processes of each relay and takes messages from those only.

### Navigation of frames

A document may navigate itself, its descendants, and a frame that has an ancestor
of its own origin. It may navigate the top if that has its origin, or after a user
action in this document. A document may navigate a popup that it opened. Sandbox
flags take away from that. All else is refused.

After the head of the response, the broker checks who may frame it, finds the
origin and the process and only then changes the tree. A navigation that fails
leaves an empty document of an opaque origin. The element gets `load` in both
cases, so that the parent does not learn which it was.

Requests carry the site of the top-level document, which partitions the cache and
partitioned cookies. With an ancestor of another site they count as cross-site for
`SameSite`. Local and session storage of an origin under the site of another top
is a separate area.

A public page cannot frame this computer or the local network without a grant. The
address space of every ancestor counts, not only that of the document that asks.

HTTP on loopback can be a secure context. Mixed content checks use HTTPS in the
document or its ancestors, including for WebSockets.

### Popups

A popup needs a user action: bobo marks the script by which it activates or submits
a control, and that lasts five seconds and is good for one popup. As a control
belongs to the main document, a frame of another origin never has it. A popup of a
popup is refused and reported, since bobo follows one level. The new page belongs to
bobo as any other one, which opens it with the number of the popup.

### Limits of a group

| What | Limit | Beyond it |
| --- | --- | --- |
| frames of a group | 100, 8 deep | the frame stays empty |
| processes of a group | 12 | the frame stays empty |
| processes of all groups | 128 | the frame stays empty |
| memory of all processes of a group | that of one page | the largest process of frames ends. The main process ends only for its own size |
| navigations of frames | 20 a second after 100 | ignored |
| a message | 4 MiB | `DataCloneError` |
| messages of a process | 500 a second after 5000 | dropped, with a word on the console |
| messages that wait for a process | 1000 or 16 MiB | dropped |
| relayed ports of a group | 1000 | the port is closed |

A process of frames that ends takes its frames along. They become empty and their
elements get `load`. The page goes on.

### Dedicated workers

`group.process` gives the process of an origin and `group.commit` puts a document
in it. In the content process `web.Page` holds one window for each document, each
with a realm, a host and a number. `worker.new` reserves a number in the same process. `worker.start` checks the
owner, depth, origin and `worker-src`, then loads the script with same-origin
redirects and checks its MIME type. The response gives the worker its policy.
Later imports use the worker's `script-src`, including on redirects. Classic
imports may run opaque JavaScript with muted errors. Module imports need CORS.
A keepalive fetch in a worker runs as an ordinary request and ends with it.
Blob and data URLs inherit the owner's policy. A data worker has an opaque
origin. It cannot use cookies or IndexedDB.

Only the worker's own number can name its requests. It has no frame or storage
area. A worker shares the top-level site and address space checks of its owner.
Its IndexedDB connections have a separate owner ID. `worker.end` and document
retirement cancel requests and close the worker's database connections and
descendants. The broker counts the same limits as the content process.

## IndexedDB

Each page gets a broker identity. The broker chooses the origin and checks
connection and transaction ownership on every call. Closing the page releases
its connections and aborts unfinished transactions. A transaction expires after
30 seconds without a request. A file with a damaged entry is renamed to
`.damaged`, and the origin starts empty. A connection that blocks an upgrade for that long also expires.
Disjoint store scopes and concurrent readers can proceed together. A request
or reply is at most 2 MiB. An origin has at most 32 databases, 64 connections,
16 transactions and 16 MiB of pending writes. Each database has up to 128
stores, each store up to 64 indexes and each transaction up to 64 cursors.

The broker keeps eight origins in memory, up to 16 MiB each. A profile stores
one journal per origin in indexeddb/. Each complete frame is a commit. A torn
tail is discarded and a corrupt frame fails that origin. The broker compacts
long journals and drops idle files over the profile limits used for storage.

## Protocol

A frame is a kind (1 byte), an id (4), a length (4) and a payload. The first frame of each side is a greeting with the protocol number, the program version and, from a content process, the state of its sandbox. Both numbers must be equal.

| Kind | Payload |
| --- | --- |
| request | method, timeout, parameters, whether a body follows |
| reply | result or error, whether a body follows |
| event | method, parameters |
| cancel | none. The caller gave up. The reply still comes |
| data, end | a part of a body; the end, with an error if it failed |
| credit | how many more bytes of a body may come |
| reset | none. The reader gave up. The end still comes |

- The parent uses odd ids and the child even ones. They only grow.
- JSON has at most 256 KiB and 32 levels. Unknown fields are errors.
- Data has at most 32 KiB for each frame and 128 KiB for each body on its way.
- A side has at most 128 requests whose reply and bodies have not ended.
- A broken rule ends the connection. There is no recovery.
- The broker lets a content process send 8,000 messages a second (larger ones count more) after a burst of 80,000. An honest process holds itself to half of that and drops console messages of a page that writes too many.

`FuzzConn` in `engine/ipc` plays a hostile peer for both sides. `FuzzRequest` here decodes requests of pages, `FuzzSocketMessage` what they send to a socket and `FuzzServer` what a WebSocket server sends.

## Sandbox

The parent prepares the process, and the process calls `sandbox.Enter` before it reads a byte from outside. `Enter` then tries to open a file and to use the network. Only if both fail is the sandbox active. What it says about its parts is for people.

**Linux.** Written, but tested only as far as macOS allows. Run the tests below first.

| Layer | What it does | Needed |
| --- | --- | --- |
| seccomp | allows about 45 system calls: memory, threads, clocks, reading and writing open files. Everything else fails with EPERM | yes |
| `no_new_privs`, no capabilities | also for root in a container | the first |
| Landlock | no file but the program and the time zone; plain TCP from ABI 4 (not multipath TCP), signals and abstract sockets from ABI 6 | no |
| namespaces | user, process, network, IPC, host name | no |
| parent death signal | the kernel ends the process with the broker | no |
| limits | no core files, no file writes, 64 open files, private memory | no |

Landlock, the namespaces and the lack of capabilities come from the thread that starts the process. It confines only itself, starts the process, waits for it and ends. So all threads of the new process have them, and no second exec is needed. seccomp goes to all threads at once (TSYNC). The Go runtime can still make threads and wazero executable memory.

**macOS.** `sandbox-exec` with a profile that denies by default. Apple calls it deprecated, but it is the only way without cgo, and it works on macOS 27. The process can still read its own program, the time zone data, the names in `/` and a few facts about the processor. It can start itself again, in the same sandbox. Memory has no limit in the kernel, so only the watchdog bounds it.

**Windows.** Not tested, only compiled. A job (one process, memory, ends with the broker) and a token without privileges at low integrity. The process cannot change the user's files, but it can read them and use the network. So the sandbox does not count as active, and pages need `-allow-no-sandbox`.

## Limits and watchdog

| What | Limit | Who ends the process | Code |
| --- | --- | --- | --- |
| a task of a script | 10 s | nobody: it is interrupted | `deadline` or `exception` |
| a script that goes on after that | 3 s more | itself | `page_script` |
| compiling a WebAssembly module | 60 s | itself | `page_compile` |
| JavaScript heap, WebAssembly memory | 512 MiB each | nobody: the script gets an error | `exception` |
| memory as the system counts it | 1.5 GiB, checked every 100 ms | broker | `page_memory` |
| failure inside QuickJS | | itself | `page_broken` |
| no answer to a ping or a script | 10 s | broker | `page_silent` |
| flood, 1 MiB of error output | | broker | `page_flood` |
| broken protocol | | broker | `page_protocol` |
| no greeting | 20 s | broker | `page_start` |
| pages | 64 | nobody: no new page | `too_many_pages` |

The exit status of a process that ends itself only picks the message. Other pages go on in every case.

In 100 ms a process can fill several hundred MiB. On Linux the kernel stops it at 3 GiB. On macOS nothing does.

## Orphans

A content process ends when its input closes, even while a script loops. If an attacker controls it, it may ignore that:

- bobo closes: the broker kills all pages.
- The broker is killed: Linux kills the pages. On macOS bobo kills the process group of the broker.
- bobo and the broker are both killed at once: Linux kills the pages. On macOS such a process stays. It can only compute.

## Tests

```
BOBO_TEST_REQUIRE_SANDBOX=1 go test -count=1 -v ./engine/sandbox ./engine/broker ./engine/ipc ./internal/engineproc
```

Without the variable, tests of the sandbox are skipped where the system allows none, and the others run without it. `TestProbes` runs each attempt to get out twice, with and without the sandbox. The probes and the hostile processes are in the test binaries only.

## Packaging, still to do

- Build `./cmd/bobo-engine` like bobo, with `CGO_ENABLED=0` and the same `-X main.version`. bobo refuses another version.
- Install it on `PATH` next to bobo, in the archives, the deb, the macOS package and the uninstaller. Sign and notarize it. The hardened runtime needs an entitlement for the memory that wazero makes executable (`com.apple.security.cs.allow-unsigned-executable-memory`), which must be tested.
- Add it to the checksums, the SBOM, the provenance and the reproducibility check.
- Run `bobo-engine check` in the package tests.
- With AppArmor or in a container, check that seccomp filters may be installed.
