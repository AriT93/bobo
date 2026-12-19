# Releasing bobo

## Cut a release

1. Update `CHANGELOG.md`. Move the finished entries from Unreleased into a
   version section and add its release date.
2. Check the version and notes, then create and push an annotated tag:

   ```sh
   git tag -a vX.Y.Z -m "bobo X.Y.Z"
   git push origin vX.Y.Z
   ```

3. The tag workflow runs tests, race tests, lint, and packaging. It creates a
   Forgejo release from the matching changelog section and attaches the
   platform tarballs (including `bobo.1` and `bobo.info`), Debian packages, RPM packages, macOS installer, an
   experimental Windows/amd64 zip, five CycloneDX JSON SBOMs, an in-toto
   provenance statement, and `SHA256SUMS`. The Windows zip is
   compile-checked only, has not been run on Windows, and is unsupported.
4. Check the workflow and release page. Confirm the assets and notes match the
   tag before announcing the release.

## Signing

Releases are signed by the owner with the "bobo release signing" SSH key (ed25519, kept in 1Password).
The public key is in `packaging/allowed_signers`. The agent identity never signs releases.

Tag (from the owner's shell, 1Password asks for Touch ID):

```sh
git -c user.name=AriT93 -c user.email=arit93@gmail.com -c gpg.format=ssh \
    -c user.signingkey="$HOME/.ssh/bobo-release.pub" \
    -c gpg.ssh.program=/Applications/1Password.app/Contents/MacOS/op-ssh-sign \
    tag -s vX.Y.Z -m "bobo X.Y.Z"
git push origin vX.Y.Z
```

After the release publishes, sign the checksums and attach `SHA256SUMS.sig` to the release:

```sh
SSH_AUTH_SOCK="$HOME/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock" \
  ssh-keygen -Y sign -n file -f ~/.ssh/bobo-release.pub SHA256SUMS   # writes SHA256SUMS.sig
```

`ssh-keygen` needs the private key from the 1Password SSH agent. Without
`SSH_AUTH_SOCK` pointing at it, it fails with "No private key found for public
key".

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

Open the `bobo-VERSION-OS-ARCH.cdx.json` for your platform to inspect the main
module version, Go toolchain version, and dependencies. The Linux tarballs,
Debian packages, and RPM packages share the binary for their architecture.
The universal macOS installer combines the two binaries shipped in the macOS
tarballs.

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

The Linux runner rebuilds the shipped Linux/amd64 binary using a fresh Go
build cache. Publication requires an identical SHA-256 digest, and the release
notes record the result. The provenance timestamps span the start of the
earliest packaging job through the assembly of the release assets.

The publish job emits one in-toto Statement v1 with a SLSA provenance v1
predicate. Its subjects cover the archives, packages and SBOMs. `SHA256SUMS`
also covers the provenance file. The owner signs `SHA256SUMS` after
publication. This is SLSA Build L1 provenance.

## SLSA Build L2

Build L2 requires the build platform to sign the provenance. On Forgejo
that would require a build-platform signing key controlled by the runner or
Forgejo Actions OIDC with a compatible Sigstore service.
GitHub's `slsa-github-generator` depends on GitHub Actions and its OIDC
identity. Keep the owner signing key off all runners. See #166 for the
signed release gate and verification.

## Homebrew tap

Start with a separate `homebrew-tap` repository and a `Formula/bobo.rb` file.
The formula can download the macOS tarballs from the Forgejo release. The
`bobo/bobo` repository is private, so users need access to the assets. Options
are to make release assets publicly readable, publish a public mirror, or
provide a token that can read the repository. A token in a formula is private
to each user; do not commit a shared token.

The binary has no Homebrew dependencies. Chrome or Chromium is still required
at runtime and must be installed separately. `poppler` is optional and enables
PDF reading.

Draft formula (replace every placeholder for each release):

```ruby
class Bobo < Formula
  desc "Reader-mode terminal browser using headless Chromium"
  homepage "https://git.turetzky.org/bobo/bobo"
  version "VERSION"
  license "MIT"

  on_arm do
    url "https://git.turetzky.org/bobo/bobo/releases/download/vVERSION/bobo-VERSION-darwin-arm64.tar.gz"
    sha256 "SHA256_ARM64"
  end

  on_intel do
    url "https://git.turetzky.org/bobo/bobo/releases/download/vVERSION/bobo-VERSION-darwin-amd64.tar.gz"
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
