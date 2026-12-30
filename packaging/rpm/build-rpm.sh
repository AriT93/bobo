#!/bin/sh
# Build dist/bobo-VERSION-1.{x86_64,aarch64}.rpm. Usage: build-rpm.sh [--engine] VERSION ARCH BINARY
set -eu

name=bobo
config=nfpm.yaml
if [ "${1:-}" = --engine ]; then
  name=bobo-engine
  config=bobo-engine.yaml
  shift
fi

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
version=${1:?usage: build-rpm.sh VERSION ARCH BINARY}
arch=${2:?usage: build-rpm.sh VERSION ARCH BINARY}
binary=${3:?usage: build-rpm.sh VERSION ARCH BINARY}

case $arch in
  amd64|arm64) ;;
  *) echo "unsupported arch: $arch (use amd64 or arm64)" >&2; exit 2 ;;
esac
case $version in
  *[!A-Za-z0-9._+~-]*|'') echo "invalid RPM version: $version" >&2; exit 2 ;;
esac
# RPM uses '-' to separate Version from Release. Keep git-describe versions
# readable while leaving the release component fixed at 1.
rpm_version=$(printf '%s' "$version" | sed 's/-/./g')
[ -f "$binary" ] || { echo "binary not found: $binary" >&2; exit 2; }

cd "$root"
export VERSION=$rpm_version ARCH=$arch
export SOURCE_DATE_EPOCH=$(git -c log.showSignature=false log -1 --format=%ct)
STAGE=$(mktemp -d)
export STAGE
trap 'rm -rf "$STAGE"' EXIT HUP INT TERM
install -d -m 0755 "$STAGE/usr/bin" "$STAGE/usr/share/doc/$name" \
  "$STAGE/usr/share/man/man1" "$STAGE/usr/share/info" "$STAGE/usr/share/applications"
install -m 0755 "$binary" "$STAGE/usr/bin/$name"
if [ "$name" = bobo-engine ]; then
  sh packaging/engine/check-copyright.sh "$STAGE/usr/bin/$name"
  install -m 0644 packaging/engine/copyright "$STAGE/usr/share/doc/$name/copyright"
else
	install -d -m 0755 "$STAGE/usr/share/zsh/site-functions" \
	  "$STAGE/usr/share/bash-completion/completions" \
	  "$STAGE/usr/share/fish/vendor_completions.d"
  install -m 0644 LICENSE "$STAGE/usr/share/doc/$name/LICENSE"
  install -m 0644 README.md "$STAGE/usr/share/doc/$name/README"
  gzip -9n -c man/bobo.1 > "$STAGE/usr/share/man/man1/bobo.1.gz"
  gzip -9n -c man/bobo.info > "$STAGE/usr/share/info/bobo.info.gz"
  # Generate on the build host because the staged package binary may be cross-built.
  go run ./cmd/bobo -completion zsh > "$STAGE/usr/share/zsh/site-functions/_bobo"
  go run ./cmd/bobo -completion bash > "$STAGE/usr/share/bash-completion/completions/bobo"
  go run ./cmd/bobo -completion fish > "$STAGE/usr/share/fish/vendor_completions.d/bobo.fish"
  chmod 0644 "$STAGE/usr/share/zsh/site-functions/_bobo" \
    "$STAGE/usr/share/bash-completion/completions/bobo" \
    "$STAGE/usr/share/fish/vendor_completions.d/bobo.fish"
  test -s "$STAGE/usr/share/zsh/site-functions/_bobo"
  test -s "$STAGE/usr/share/bash-completion/completions/bobo"
  test -s "$STAGE/usr/share/fish/vendor_completions.d/bobo.fish"
  install -m 0644 packaging/deb/bobo.desktop "$STAGE/usr/share/applications/bobo.desktop"
  # mkdir + install instead of GNU install -D, so this also runs on macOS.
  for size in 16 32 48 64 128 256 512; do
    icons=$STAGE/usr/share/icons/hicolor/${size}x${size}/apps
    mkdir -p "$icons"
    install -m 0644 "packaging/icons/bobo-$size.png" "$icons/bobo.png"
  done
  mkdir -p "$STAGE/usr/share/icons/hicolor/scalable/apps"
  install -m 0644 internal/brand/bobo.svg \
    "$STAGE/usr/share/icons/hicolor/scalable/apps/bobo.svg"
fi
mkdir -p dist
go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0 package \
  --packager rpm --config "$here/$config" --target "$root/dist/"
