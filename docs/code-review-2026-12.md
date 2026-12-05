# Go code review · December 2026

Reviewed `d08cba3` with Go 1.27.4 on macOS arm64.

## Package layout

Keep the single command at the module root. Go's layout guide shows this
structure for one command with supporting packages under `internal/`.
The 39 root Go files include CLI tests. Browser, rendering, document
conversion, UI and socket transport already have package boundaries.
Moving the command would change the documented `go build -o bobo .`
entry point and the packaging and CI targets. The main readability gain
is available inside the existing package. [Go module layout](https://go.dev/doc/modules/layout#package-or-command-with-supporting-packages)

## Baseline checks

| Check | Result |
| --- | --- |
| `go vet ./...` | Passed. |
| `go run honnef.co/go/tools/cmd/staticcheck@latest ./...` | Staticcheck 2026.2.2 (v0.8.2) reported ten diagnostics. Six flag unused code or assignments. Four are listed under Leave. |
| `git ls-files -z '*.go' \| xargs -0 gofmt -l` | Listed `internal/browser/forms_test.go`. |
| `go mod tidy -diff` | Drops four stale checksum lines for older TOML and Ultraviolet versions. The module requirements are unchanged. |
| `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | v1.10.0 reported no vulnerabilities for this build. |

## Fix now

- `internal/browser/forms_test.go:5`, `go.sum:9`, `go.sum:23`.
  Apply gofmt to the test and drop the stale sums.
- `controls_dump_test.go:120`, `internal/ui/commands_test.go:101`,
  `internal/ui/commands_test.go:171`, `internal/ui/login.go:199`,
  `internal/ui/login_test.go:84`, `internal/ui/login_test.go:251`.
  Remove unused assignments and declarations while keeping the test calls.
- `main.go:288`, `serve.go:76`. Share selector compilation and its
  exit-code wrapper. The explicit presence bit still distinguishes an
  omitted selector from an explicitly empty one.
- `auth_dump_test.go:65`, `internal/browser/forms_test.go:41`. Share
  the Chrome launch guard and missing-binary skip in `internal/chrometest`.
  Keep browser discovery and the distinct launch paths in their callers.
- `warm_dump_test.go:39`, `internal/warm/warm_test.go:42`. Await the
  daemon's existing readiness callback. Socket polling can observe the
  socket before setup completes or connect to an earlier daemon.
- `internal/ui/model.go:51`, `internal/reader/reader.go:93`,
  `internal/warm/warm.go:100`. Add missing doc comments for the loader
  and extraction parser. Correct the sign-in protocol number in its
  helper comment.

## Fix later

- `main.go:52`, `main.go:231`, `main.go:376`, `serve.go:61`.
  `run` spans 422 lines and mixes flag validation, transport, and TUI
  setup. Separate execution from option parsing inside `package main`
  and use validated dump settings to reduce hand-mapping across the
  CLI and daemon, with parity tests for defaults and explicit flags.
- `main.go:835`, `main.go:948`. Single and batch dumps repeat page
  loading and output decisions. Keep existing blocked-page, warning,
  and exit-code tests as a contract if extracting shared steps.
- `serve.go:46`, `main.go:731`, `main.go:747`, `archive_dump.go:52`,
  `controls_dump.go:236`. The daemon passes a shutdown context to its
  handler, but dump operations create background contexts. Thread a
  request context through the dump path in a separate change and test
  cancellation during load, archive lookup, and form actions.
- `internal/warm/server_unix.go:194`, `internal/warm/server_unix.go:208`,
  `internal/warm/server_unix.go:227`. Shutdown joins connection
  goroutines. Socket reads and writes rely on deadlines, so a stalled
  peer can delay shutdown even after the request context is canceled.
- `internal/warm/server_unix.go:109`, `internal/warm/server_unix.go:236`.
  Report contention only for the lock error that means another process
  holds it. Preserve lock and decode error causes where callers can use them.
- `internal/browser/forms_test.go:137`, `sso_dump_test.go:79`.
  Use fixture signals for form submissions and approval steps so slower
  CI machines can drive these tests without fixed delays.
- `internal/docs/docs.go:146`, `internal/secrets/secrets.go:129`.
  The convenience converter supplies a background context to streaming
  converters. Review its callers before making the context explicit.
  Preserve the provider subprocess error cause when stderr is present
  while keeping the same diagnostic and redaction.

## Leave

- `internal/archive/archive.go:77`, `internal/archive/archive.go:85`,
  `internal/browser/visible_login.go:27`. Staticcheck's ST1005 flags
  the proper names Wayback and Chrome at the start of errors. Keep the
  product spelling and the existing diagnostics.
  [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments#error-strings)
- `internal/images/images.go:208`. The deprecated DialTLS field must
  be cleared on a cloned caller transport so HTTPS uses the checked
  dial path. Keep the explicit reset and document the Staticcheck exception.
- `internal/warm/warm.go:39`, `internal/ui/model.go:56`. Request is
  a versioned wire type and Config is a named-field startup bundle.
  Group fields when a new use calls for it. Cosmetic nesting would
  spread through transport compatibility code and test literals.
- `main.go:1083`, `main.go:1100`, `internal/warm/warm.go:34`.
  Keep the typed CLI error and the daemon fallback sentinel. Errors
  carry exit codes or support `errors.Is`. Explicit panic calls are
  confined to test helpers.
- `internal/render/render.go:18`, `internal/render/render.go:128`,
  `internal/reader/reader.go:21`, `internal/ui/model.go:56`.
  Names such as `render.Link`, `reader.Mode`, and `ui.Config` read
  clearly with their package qualifiers. Preserve the rendering API
  during the parallel rendering changes. [Effective Go](https://go.dev/doc/effective_go#names)
- `internal/warm/warm_test.go:218`, `internal/browser/auth_test.go:127`.
  These tests deliberately cross real deadlines to check idle and auth
  behavior. Keep the delay while the behavior uses the production clock.

## Verification after cleanup

Vet, the test suite, and Staticcheck passed. The formatting and module
tidy checks produced no diff. Govulncheck again reported no vulnerabilities.

Pre- and post-cleanup binaries produced identical stdout, stderr and exit
codes in 14 plain and JSON cases using `testdata/agent-dump.md`. The
cached-page selector test also matched the CLI and daemon handler
byte for byte.

The macOS Codex sandbox skipped 56 CLI cases and 45 browser cases that
launch Chromium, including the live daemon parity tests. The Unix
socket tests and the cached-page parity test ran in the sandbox.
