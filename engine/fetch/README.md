# Browser fetch

Create one Client per session. Supply a serialized Origin for every web
request, including "null" for opaque origins. Set TopLevelSite to Site of
the top-level document and CrossSite for cross-site ancestor chains. For
nested secure documents set SecureContext. An empty origin is reserved for
browser loads. Only those loads can opt into file access.

Do returns the filtered response. Close Body even on HTTP errors. Use
GetBody for replayable uploads. A request context controls the entire
stream. SRI buffers the decoded body before exposing it. Other loads
stream, with MIME detection using the first available bytes up to 512.
Opaque responses expose an empty body. A renderer that needs the internal
resource bytes will need a separate trusted path.

Client.Jar provides script access. A private client uses a fresh jar and
bypasses the cache. CookieStore implementations should write snapshots
atomically and protect them as credentials. The optional disk cache uses
a dedicated directory and stores response bytes, headers and URL keys
including queries. Treat the directory as sensitive. The cache handles
complete GET representations and validators, with no range assembly.
The limit counts serialized entries. The memory index holds the same
entries as the disk store.

For web requests copy the initiating document's Response.AddressSpace
to Request.InitiatorAddressSpace. There are two local spaces, loopback and
local network. A loopback document may reach both. A local network
document may reach the local network, not loopback. Public and unknown
documents may reach neither without a grant. The zero value,
AddressUnknown, is strict. Each redirect limits the request to the space
of the server that sent it, so a redirect through a public server ends
the access. The space comes from the connected address, never the
hostname, so DNS rebinding gains nothing. Use the document's recorded
address space even if its hostname later resolves differently. Direct
HTTP responses report the connected peer. Proxy responses, cache hits and
non-network loads report unknown.

LocalAccess takes exact HTTP(S) origins or a wildcard for subdomains,
such as https://*.example.org. Grants apply to the initiating origin
across redirects. Policy can deny individual resolved addresses even
with a grant. A fresh transport for each transaction keeps a prior
connection from bypassing a policy change.

GuardRedirects applies the same rule to redirects of browser loads: after
a redirect from a non-local server, a local target needs a grant for the
redirecting origin. A refusal by this rule is a *LocalError.

Proxy selection uses Go's HTTP_PROXY, HTTPS_PROXY and NO_PROXY handling.
The client resolves both endpoints locally, checks them separately and
dials the checked proxy IP. It passes a numeric target to the proxy,
preserving the original Host and TLS server name. This requires local
DNS and a proxy that accepts IP targets. A proxy can ignore the target,
route traffic elsewhere or resolve the Host itself. The client cannot
verify the proxy's outgoing connection.

The pure-Go dependencies are andybalholm/brotli for br and
klauspost/compress/zstd for Zstandard. gzip and deflate use the standard
library. The default decoded limit is 64 MiB. Zstandard also has a
32 MiB window limit. Authentication retries once per hop with Basic or
Digest using auth or legacy no-qop challenges. Credentials are supplied
by the callback for each challenge. AuthAttempts allows more retries.
