# Releasing bobo

## Cut a release

Before a release, run the [random input test](../internal/tools/randominput/README.md)
once. It takes about four minutes and needs Docker.

1. Move the finished entries from Unreleased into a dated version section in
   `CHANGELOG.md` and land it on `main`. Protect the `v*` tag pattern in Forgejo
   so only the owner can create or change release tags.
2. The owner signs the tag with the ed25519 “bobo release signing” key in
   1Password. Run this from the release commit on `main`. 1Password prompts for
   Touch ID.

   ```sh
   git -c user.name=AriT93 -c user.email=arit93@gmail.com -c gpg.format=ssh \
       -c user.signingkey="$HOME/.ssh/bobo-release.pub" \
       -c gpg.ssh.program=/Applications/1Password.app/Contents/MacOS/op-ssh-sign \
       tag -s vX.Y.Z -m "bobo X.Y.Z"
   git push origin vX.Y.Z
   ```

3. CI verifies the annotated tag's SSH signature with
   `packaging/allowed_signers` from `origin/main` and confirms the tagged commit
   is an ancestor of `origin/main`. It tests and builds that exact commit, then
   attaches packages, nine CycloneDX SBOMs, an in-toto provenance statement and
   `SHA256SUMS` to a Forgejo draft. The Windows/amd64 zip is experimental and
   build-checked only. There is no Windows helper because it lacks a sandbox.
4. After CI succeeds, download the draft's `SHA256SUMS` from Forgejo while signed
   in with release write access. The owner signs it through the 1Password SSH
   agent. This writes `SHA256SUMS.sig` alongside the downloaded file.

   ```sh
   SSH_AUTH_SOCK="$HOME/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock" \
     ssh-keygen -Y sign -n file -f ~/.ssh/bobo-release.pub SHA256SUMS
   ```

5. The agent verifies the signature against the manifest downloaded from the
   draft and the owner key in a trusted checkout. Run this command where the
   two downloaded files are located.

   ```sh
   ssh-keygen -Y verify -f /path/to/trusted/bobo/packaging/allowed_signers \
     -I arit93@gmail.com -n file -s SHA256SUMS.sig < SHA256SUMS
   ```

   On success, attach `SHA256SUMS.sig` to that same release and save it as a
   draft. Use the Forgejo release editor if a helper cannot find the draft
   through the by-tag API.
6. The owner confirms the draft matches the signed tag and includes
   `SHA256SUMS.sig`, then clicks **Publish**.
7. **GitHub release** verifies the signed Forgejo assets and waits up to five
   minutes for the GitHub tag to resolve to the same commit. It stages a GitHub
   draft on `AriT93/bobo` with the tagged changelog section as its release notes.
   After uploading and verifying every asset, it publishes the draft and marks
   it latest. If the run fails or the tag takes longer to mirror, open
   **Actions → GitHub release → Run workflow** in Forgejo, select `main`, and
   enter `vX.Y.Z` as the `tag` input. A retry finds an existing draft or
   published release, checks all existing assets before uploading missing ones,
   and stops if a checksum differs. Use the same dispatch procedure for releases
   tagged before the GitHub workflow was added.

Set the `GH_RELEASE_TOKEN` repository Actions secret in Forgejo to a GitHub
fine-grained personal access token restricted to `AriT93/bobo` with
**Contents: Read and write**. The GitHub release workflow skips publication
when the secret is unset.

Also set `FJ_RELEASE_TOKEN` to a Forgejo token with only the
`read:repository` scope, from an account that can read `bobo/bobo`. The
workflow downloads the published assets with it. The Actions job token can
upload release assets but gets HTTP 404 when downloading them from a private
repository.

A retry checks every asset already on the draft against the new run before
uploading any missing files. If the run produces different bytes, it stops
and leaves the draft for the owner to review. Archives and packages are not
byte-for-byte reproducible between runs, so a run that stopped after uploading
some assets usually ends this way. Delete the draft in Forgejo, keep the tag,
and re-run the workflow. Complete CI before editing or signing the draft.

The agent key signed the `v0.1.0` tag, so it fails verification against the
release key in `packaging/allowed_signers`. Tags from `v0.1.1` onward verify
against the release key.

## Verify a release

Download all assets for the release, including `SHA256SUMS.sig`, into a
directory of their own. From a trusted bobo checkout, run the verifier with
Bash, OpenSSH's `ssh-keygen`, a SHA-256 checksum utility, and a local Go
toolchain. It works offline.

```sh
./packaging/verify-release.sh /path/to/release-assets
```

The verifier checks the owner's SSH signature against
`packaging/allowed_signers`, checks each file against `SHA256SUMS`, checks the
provenance subject names and digests, and prints the source commit. Compare that
commit with `git rev-parse 'vX.Y.Z^{commit}'` in a checkout of the release tag.
For unsigned local test assets, `--allow-unsigned` skips the signature check
when the signature file is absent.

Open `bobo-VERSION-OS-ARCH.cdx.json` or `bobo-engine-VERSION-OS-ARCH.cdx.json`
for your platform to inspect the main module version, Go toolchain version,
and dependencies. The Linux tarballs,
Debian packages, and RPM packages share the binary for their architecture.
The universal macOS installer combines the two binaries shipped in the macOS
tarballs. Each program has its own archives and packages. The helper
requires the same version of bobo. Its package build checks each linked
module and version against `packaging/engine/copyright`.

For a single downloaded asset, verify its signature-backed checksum with:

```sh
ssh-keygen -Y verify -f packaging/allowed_signers -I arit93@gmail.com -n file -s SHA256SUMS.sig < SHA256SUMS
sha256sum -c --ignore-missing SHA256SUMS        # macOS: shasum -a 256 -c --ignore-missing SHA256SUMS
```

## Build type v1

The Forgejo Actions tag workflow in `.forgejo/workflows/release.yml` builds
the release from `externalParameters.workflow.ref`. The resolved source
dependency records the Git commit. The build uses the recorded Go toolchain,
`GOFLAGS` (`-trimpath -buildvcs=true`), `CGO_ENABLED=0`, and linker flags to
strip debug information and embed the release version.

The Linux runner rebuilds both shipped Linux/amd64 binaries using fresh Go
build caches. Publication requires identical SHA-256 digests, and the release
notes record the result. The provenance timestamps span the start of the
earliest packaging job through the assembly of the release assets.

The publish job emits one in-toto Statement v1 with a SLSA provenance v1
predicate. Its subjects cover the archives, packages and SBOMs. `SHA256SUMS`
also covers the provenance file. The owner signs `SHA256SUMS` while the release is a draft. This is SLSA Build L1 provenance.

## macOS helper

For signed builds, only bobo-engine gets
`com.apple.security.cs.allow-unsigned-executable-memory`. Wazero v1.12.0
[allocates writable anonymous memory](https://github.com/tetratelabs/wazero/blob/v1.12.0/internal/platform/mmap_other.go)
and [changes it to read-execute](https://github.com/tetratelabs/wazero/blob/v1.12.0/internal/platform/mmap_unix.go).
It uses no `MAP_JIT`, so `allow-jit` alone would not cover these mappings.
Check the signed helper on both architectures with `bobo-engine check` and
a page that compiles WebAssembly.

## SLSA Build L2

Build L2 requires the build platform to sign the provenance. On Forgejo
that would require a build-platform signing key controlled by the runner or
Forgejo Actions OIDC with a compatible Sigstore service.
GitHub's `slsa-github-generator` depends on GitHub Actions and its OIDC
identity. Keep the owner signing key off all runners. See #166 for the
signed release gate and verification.

## Homebrew tap

Start with a separate `homebrew-tap` repository and a `Formula/bobo.rb` file.
The formula downloads the macOS tarballs from the public GitHub release,
which the GitHub release workflow publishes with the same files as Forgejo.

The binary has no Homebrew dependencies. Chrome or Chromium is still required
at runtime and must be installed separately. `poppler` is optional and enables
PDF reading.

Draft formula (replace every placeholder for each release):

```ruby
class Bobo < Formula
  desc "Reader-mode terminal browser using headless Chromium"
  homepage "https://github.com/AriT93/bobo"
  version "VERSION"
  license "MIT"

  on_arm do
    url "https://github.com/AriT93/bobo/releases/download/vVERSION/bobo-VERSION-darwin-arm64.tar.gz"
    sha256 "SHA256_ARM64"
  end

  on_intel do
    url "https://github.com/AriT93/bobo/releases/download/vVERSION/bobo-VERSION-darwin-amd64.tar.gz"
    sha256 "SHA256_AMD64"
  end

  depends_on "poppler" => :optional

  def install
    bin.install "bobo"
    man1.install "bobo.1"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/bobo -version")
  end
end
```

For every release, update the version, both URLs, and both checksums. This can
be a manual change or a workflow step that opens a commit in the tap
repository.

Homebrew/core has higher adoption and public-source requirements, including
notability. A tap is the practical first step while the source or release
assets require access.
