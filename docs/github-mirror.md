# GitHub mirror

The public GitHub mirror `AriT93/bobo` accepts issues. Forgejo Actions copies
them and their comments to the private development repository `bobo/bobo` three
times a day, at 02:07, 16:07 and 21:07 UTC. You can also dispatch **GitHub issue sync** manually. If either
secret is missing, the job logs a skip and succeeds.

The sync adds the `from-github` label and stores the GitHub issue number and
comment IDs in hidden markers in Forgejo. Preserve the label and the first
line of each imported body so future runs can recognize the copies. Imported
text is displayed as a literal quote with its GitHub author and URL. Mentions
and actionable reference keywords are neutralized, and long text is capped.

The sync acknowledges each imported issue on GitHub with its development
tracker number. When the Forgejo issue is closed, the sync leaves a short
comment and closes its open GitHub counterpart. Import runs cover both open
and closed issues. Reopens, edits, deletions and other Forgejo comments stay
on the forge where they occurred.

## Credentials

Set these repository Actions secrets in Forgejo. Forgejo rejects secret names
that start with `FORGEJO_`, `GITEA_` or `GITHUB_`. The workflow passes
`FJ_SYNC_TOKEN` to the tool as `FORGEJO_SYNC_TOKEN`.

- `GH_SYNC_TOKEN` is a GitHub fine-grained personal access token with access
  to `AriT93/bobo` only. Grant **Issues: Read and write**. Add **Pull requests:
  Read and write** only when using `-close-prs`. Rotate the token under the
  same GitHub account so the sync can recognize acknowledgments and closing
  comments already sent. [GitHub Issues REST permissions](https://docs.github.com/en/rest/issues/issues)
- `FJ_SYNC_TOKEN` is a Forgejo bot token restricted to `bobo/bobo` with
  the `write:issue` scope. Give the bot write access to that repository's
  Issues unit so it can create the label, issues and comments. [Forgejo token scopes](https://forgejo.org/docs/latest/user/authentication/token-scope/)

Pull requests are skipped by default. The mirror owner can add `-close-prs`
to the workflow command to ask people to open an issue and close their open
GitHub pull requests.

## Preview a run

Load both tokens into your environment, then run this from the repository
root.

```sh
GOTOOLCHAIN=go1.27.5 go run ./tools/gh-issue-sync -dry-run -since=168h
```

The preview reads both trackers and prints the actions it would take.
`-since` uses the GitHub issue creation time. With `-since=168h`, a first
import covers issues opened in the last seven days. Keep the flag on future
runs to maintain that age limit for issues awaiting their first import.
Already imported issues remain in sync at any age. Omitting the flag
makes all unmatched issues eligible. The age limit does not apply to
`-close-prs`.

Use `-github-host`, `-github-repo`, `-forgejo-host` and `-forgejo-repo` to
select other API hosts and repositories. Repository names use `owner/repo`.
The host flags default to HTTPS. Use dry runs alongside the scheduled job,
and run manual writes through the workflow's dispatch so the jobs share
its concurrency group.

## Releases

The Git push mirror copies tags. After the owner publishes a signed Forgejo
release, the **GitHub release** workflow verifies the assets and waits for
the matching tag on GitHub. It uploads the files to a GitHub draft and
publishes it after every asset passes verification. See the
[release procedure](release.md#cut-a-release) for the `GH_RELEASE_TOKEN` setup
and manual dispatch instructions.
