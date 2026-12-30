#!/bin/sh
# Usage: build-deb.sh [--engine] [amd64|arm64 [BINARY]]
set -eu

name=bobo
if [ "${1:-}" = --engine ]; then
  name=bobo-engine
  shift
fi

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
cd "$root"

arch=${1:-$(dpkg --print-architecture)}
case $arch in
  amd64|arm64) ;;
  *) echo "unsupported arch: $arch (use amd64 or arm64)" >&2; exit 2 ;;
esac

# Version from packaging/version.sh. Debian form: tag-N-gSHA =>
# tag+N~gSHA (orders by N); -dirty => ~dirty. Keep only valid characters.
VERSION=$("$root/packaging/version.sh")
dver=$(printf '%s' "$VERSION" | sed -E \
  -e 's/-dirty$/~dirty/' \
  -e 's/-([0-9]+)-g([0-9a-f]+)/+\1~g\2/' \
  -e 's/-/~/g' \
  -e 's/[^A-Za-z0-9.+~:]/./g')
case $dver in
  [0-9]*) ;;
  *) dver=0.0.0~$dver ;;
esac

pkg=${name}_${dver}_${arch}
mkdir -p dist
stage=$(mktemp -d "$root/dist/.deb.XXXXXX")
trap 'rm -rf "$stage"' EXIT
chmod 0755 "$stage"
install -d -m 0755 "$stage/DEBIAN" "$stage/usr/bin" \
  "$stage/usr/share/doc/$name"

if [ "$#" -ge 2 ]; then
  install -m 0755 "$2" "$stage/usr/bin/$name"
else
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
    -o "$stage/usr/bin/$name" ./cmd/$name
  chmod 0755 "$stage/usr/bin/$name"
fi

if [ "$name" = bobo-engine ]; then
  sh packaging/engine/check-copyright.sh "$stage/usr/bin/$name"
  install -m 0644 packaging/engine/copyright "$stage/usr/share/doc/$name/copyright"
  fields="Depends: bobo (= $dver)
Description: sandboxed JavaScript engine for bobo
 Runs web pages in separate processes for bobo -engine bobo."
else
  install -d -m 0755 "$stage/usr/share/man/man1" "$stage/usr/share/info" \
    "$stage/usr/share/zsh/vendor-completions" \
    "$stage/usr/share/bash-completion/completions" \
    "$stage/usr/share/fish/vendor_completions.d"
  install -m 0644 README.md "$stage/usr/share/doc/bobo/README"
  install -m 0644 "$here/copyright" "$stage/usr/share/doc/bobo/copyright"
  gzip -9n -c "$root/man/bobo.1" > "$stage/usr/share/man/man1/bobo.1.gz"
  chmod 0644 "$stage/usr/share/man/man1/bobo.1.gz"
  gzip -9n -c "$root/man/bobo.info" > "$stage/usr/share/info/bobo.info.gz"
  chmod 0644 "$stage/usr/share/info/bobo.info.gz"
  # Generate with the build host Go toolchain; the package binary may target
  # another architecture and cannot necessarily run here.
  go run ./cmd/bobo -completion zsh > "$stage/usr/share/zsh/vendor-completions/_bobo"
  go run ./cmd/bobo -completion bash > "$stage/usr/share/bash-completion/completions/bobo"
  go run ./cmd/bobo -completion fish > "$stage/usr/share/fish/vendor_completions.d/bobo.fish"
  chmod 0644 "$stage/usr/share/zsh/vendor-completions/_bobo" \
    "$stage/usr/share/bash-completion/completions/bobo" \
    "$stage/usr/share/fish/vendor_completions.d/bobo.fish"
  test -s "$stage/usr/share/zsh/vendor-completions/_bobo"
  test -s "$stage/usr/share/bash-completion/completions/bobo"
  test -s "$stage/usr/share/fish/vendor_completions.d/bobo.fish"

  # Desktop entry and icons, for application menus and launchers.
  install -D -m 0644 "$here/bobo.desktop" "$stage/usr/share/applications/bobo.desktop"
  for size in 16 32 48 64 128 256 512; do
    install -D -m 0644 "$root/packaging/icons/bobo-$size.png" \
      "$stage/usr/share/icons/hicolor/${size}x${size}/apps/bobo.png"
  done
  install -D -m 0644 "$root/internal/brand/bobo.svg" \
    "$stage/usr/share/icons/hicolor/scalable/apps/bobo.svg"

  fields="Depends: chromium | chromium-browser | google-chrome-stable | chrome-headless-shell | bobo-engine (= $dver)
Recommends: poppler-utils
Suggests: 1password-cli
Description: reader-mode terminal browser using headless Chromium
 bobo opens pages in reader mode in the terminal. JavaScript runs in
 headless Chromium and Readability extracts the article. It offers
 keyboard navigation, numbered links, Org export and optional
 1Password login filling."
fi

find "$stage" -type d -exec chmod 0755 {} +
size=$(du -sk --exclude=DEBIAN "$stage" | cut -f1)
cat > "$stage/DEBIAN/control" <<CTL
Package: $name
Version: $dver
Section: web
Priority: optional
Architecture: $arch
Installed-Size: $size
Maintainer: Ari Turetzky <ari@turetzky.org>
Homepage: https://github.com/AriT93/bobo
$fields
CTL
chmod 0644 "$stage/DEBIAN/control"

dpkg-deb --root-owner-group --build "$stage" "$root/dist/$pkg.deb" >/dev/null
if [ "$name" = bobo ]; then
  contents=$(dpkg-deb --contents "$root/dist/$pkg.deb")
  printf '%s\n' "$contents" | grep -Fq '/usr/share/zsh/vendor-completions/_bobo'
  printf '%s\n' "$contents" | grep -Fq '/usr/share/bash-completion/completions/bobo'
  printf '%s\n' "$contents" | grep -Fq '/usr/share/fish/vendor_completions.d/bobo.fish'
fi
echo "dist/$pkg.deb"
