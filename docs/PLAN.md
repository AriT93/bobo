# bobo work plan

The design comes from an org-roam note on a terminal reader for a console
laptop and the note "TUI Browsers: Chawan, Images, and JavaScript".

## Done (v0, commit on main)

- Headless Chromium over CDP, one reused instance and tab.
- Reader view (Readability) with page-view fallback.
- Numbered links, link selection, back/forward cache, find, reload.
- `-dump` non-interactive rendering.

## Workstreams

Each workstream is a branch. Keep commits small. Run `go vet ./...` and
`go test ./...` before each commit. Do not change another workstream's
package except through a small, documented interface.

### A. Agent-friendly interface — branch `agent-cli` (Mac, Codex)

Goal: an agent (Claude Code, Codex, scripts) can use bobo without a TTY.

1. `-json` with `-dump`: one JSON object with `url`, `final_url`,
   `title`, `byline`, `mode`, `text` (plain lines joined by `\n`),
   `links` (`n`, `url`, `text`), `elapsed_ms`. Stable field names;
   document them in README.
2. `-links-only` / `-select CSS` style narrowing is optional. Skip if
   it complicates the code.
3. Exit codes: 0 success, 2 usage error, 3 load failure, 4 no content.
4. Unit tests for `internal/render` (headings, lists, nested lists,
   pre, links and marker wrapping, permalink anchors, tables, hidden
   elements) and `ui.Normalize`. Tests must not need Chromium.
5. Org export (`E` key in the TUI and `-format org` with `-dump`): title,
   `#+source:` URL, date, body, links as org links. Writes to
   `$BOBO_EXPORT_DIR` or the current directory.

### B. 1Password integration — branch `onepassword` (Linux desktop, Claude)

Goal: log in to sites from the terminal using the 1Password CLI (`op`)
without secrets ever appearing on screen, in logs, or in agent output.

1. Form layer in `internal/browser`: list forms and fields on the live
   page (`FormFields()`), fill a field by a stable selector, submit.
   Use CDP `Input.insertText` or `DOM.focus` + key events so framework
   listeners (React etc.) see the input. Do not set `.value` only.
2. `internal/secrets`: wrap `op` (`op item list --categories Login
   --format json`, filter by URL host; `op item get ID --fields
   username,password --reveal`). Never put secrets in argv of other
   processes or in logs. Handle "not signed in" with a clear status.
3. TUI: `P` on a page with a password field picks a matching item
   (fuzzy list if several), fills username + password, submits.
   Optional TOTP (`op item get --otp`) for a second-step field.
4. After login, cookies live in the Chromium profile. Add an optional
   persistent profile dir (`-profile DIR`, default under
   `$XDG_STATE_HOME/bobo`) so sessions survive restarts. Default stays
   ephemeral.
5. Agent safety: `-json` output and the agent CLI must never include
   secret values. Fill must be an explicit user action in the TUI;
   no non-interactive auto-fill flag in this branch.

On the Linux desktop used as a proxy for the console laptop, build, run
`-dump` against the `JS_OK` data URL from the README, and record cold
and warm load time and peak RSS of the Chromium process tree.

## Merge order

A first (touches main.go flags and render tests), then B rebased onto
it. Main stays buildable at every commit.
