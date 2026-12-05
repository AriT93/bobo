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
   platform tarballs, Debian packages, macOS installer, and `SHA256SUMS`.
4. Check the workflow and release page. Confirm the assets and notes match the
   tag before announcing the release.

Verify a downloaded asset from the directory containing `SHA256SUMS`:

```sh
sha256sum --check SHA256SUMS
```

## Homebrew tap

Start with a separate `homebrew-tap` repository and a `Formula/bobo.rb` file.
The formula can download the macOS tarballs from the Forgejo release. The
`ari/bobo` repository is private, so users need access to the assets. Options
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
  homepage "https://git.turetzky.org/ari/bobo"
  version "VERSION"
  license "MIT"

  on_arm do
    url "https://git.turetzky.org/ari/bobo/releases/download/vVERSION/bobo-VERSION-darwin-arm64.tar.gz"
    sha256 "SHA256_ARM64"
  end

  on_intel do
    url "https://git.turetzky.org/ari/bobo/releases/download/vVERSION/bobo-VERSION-darwin-amd64.tar.gz"
    sha256 "SHA256_AMD64"
  end

  depends_on "poppler" => :optional

  def install
    bin.install "bobo"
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
