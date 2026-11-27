#!/bin/sh
# Build dist/bobo_<version>_<arch>.deb. Usage: build-deb.sh [amd64|arm64]
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
cd "$root"

arch=${1:-$(dpkg --print-architecture)}
case $arch in
  amd64|arm64) ;;
  *) echo "unsupported arch: $arch (use amd64 or arm64)" >&2; exit 2 ;;
esac

# Version from git; strip leading "v".
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)
VERSION=${VERSION#v}
# Debian version: a bare sha has no tag => 0.0.0~g<sha>;
# tag-N-gSHA => tag+N~gSHA; -dirty => ~dirty. Keep only valid characters.
case $VERSION in
  [0-9]*) ;;
  *) VERSION=0.0.0~g$VERSION ;;
esac
dver=$(printf '%s' "$VERSION" | sed -E \
  -e 's/-dirty$/~dirty/' \
  -e 's/-([0-9]+)-g([0-9a-f]+)/+\1~g\2/' \
  -e 's/-/~/g' \
  -e 's/[^A-Za-z0-9.+~:]/./g')
case $dver in
  [0-9]*) ;;
  *) dver=0.0.0~$dver ;;
esac

pkg=bobo_${dver}_${arch}
stage=$root/dist/$pkg
rm -rf "$stage"
install -d -m 0755 "$stage/DEBIAN" "$stage/usr/bin" \
  "$stage/usr/share/doc/bobo" "$stage/usr/share/man/man1"

CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
  go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
  -o "$stage/usr/bin/bobo" .
chmod 0755 "$stage/usr/bin/bobo"

install -m 0644 README.md "$stage/usr/share/doc/bobo/README"
install -m 0644 "$here/copyright" "$stage/usr/share/doc/bobo/copyright"
gzip -9n -c "$here/bobo.1" > "$stage/usr/share/man/man1/bobo.1.gz"
chmod 0644 "$stage/usr/share/man/man1/bobo.1.gz"

find "$stage" -type d -exec chmod 0755 {} +
size=$(du -sk --exclude=DEBIAN "$stage" | cut -f1)
cat > "$stage/DEBIAN/control" <<CTL
Package: bobo
Version: $dver
Section: web
Priority: optional
Architecture: $arch
Installed-Size: $size
Maintainer: Ari Turetzky <ari@turetzky.org>
Depends: chromium | chromium-browser | google-chrome-stable | chrome-headless-shell
Suggests: 1password-cli
Homepage: https://git.turetzky.org/ari/bobo
Description: reader-mode terminal browser using headless Chromium
 bobo opens pages in reader mode in the terminal. JavaScript runs in
 headless Chromium and Readability extracts the article. It offers
 keyboard navigation, numbered links, Org export and optional
 1Password login filling.
CTL
chmod 0644 "$stage/DEBIAN/control"

dpkg-deb --root-owner-group --build "$stage" "$root/dist/$pkg.deb" >/dev/null
rm -rf "$stage"
echo "dist/$pkg.deb"
