# engine/csp

Content Security Policy, level 3, for what the engine has: requests for scripts
and data, inline scripts, `eval` and WebAssembly.

```go
list := csp.Parse(header)
list.Allows(csp.Request{URL: u, Self: page, Destination: "script", Nonce: n})
list.Inline("script-src-elem", nonce, source)
```

The broker uses it for requests and `engine/web` for the rest.

Not here: reports, `sandbox`, `frame-ancestors`, report-only policies and
hashes for external scripts.
