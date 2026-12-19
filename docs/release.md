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
   experimental Windows/amd64 zip, and `SHA256SUMS`. The Windows zip is
   compile-checked only, has not been run on Windows, and is unsupported.
4. Check the workflow and release page. Confirm the assets and notes match the
   tag before announcing the release.

Verify a downloaded asset from the directory containing `SHA256SUMS`:

```sh
sha256sum --check SHA256SUMS
```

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

## Verify a download

```sh
ssh-keygen -Y verify -f packaging/allowed_signers -I arit93@gmail.com -n file -s SHA256SUMS.sig < SHA256SUMS
sha256sum -c --ignore-missing SHA256SUMS        # macOS: shasum -a 256 -c --ignore-missing SHA256SUMS
git tag -v vX.Y.Z                                # with gpg.ssh.allowedSignersFile=packaging/allowed_signers
```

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
