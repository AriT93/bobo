#!/bin/bash
set -euo pipefail

if [[ $# != 0 && $# != 2 ]]; then
    echo "Usage: build-pkg.sh [ARM64_BINARY AMD64_BINARY]" >&2
    exit 2
fi

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"
if [[ $(uname -s) != Darwin ]]; then
    echo "This package must be built on macOS." >&2
    exit 1
fi
for tool in go git lipo pkgbuild productbuild pkgutil lsbom mkbom cpio; do
    command -v "$tool" >/dev/null || { echo "Missing tool: $tool" >&2; exit 1; }
done

VERSION=$("$ROOT/packaging/version.sh")
# Keep filenames and the linker argument safe even with unconventional tags.
if [[ ! $VERSION =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]]; then
    echo "Unsupported version: $VERSION" >&2
    exit 1
fi
# Installer receipts use a numeric version; the binary retains git's full version.
# tag-N-gSHA becomes tag.N so receipts still increase between tags.
PKG_VERSION=0.0.0
if [[ $VERSION =~ ^([0-9]+\.[0-9]+\.[0-9]+)-([0-9]+)-g ]]; then
    PKG_VERSION=${BASH_REMATCH[1]}.${BASH_REMATCH[2]}
elif [[ $VERSION =~ ^([0-9]+\.[0-9]+\.[0-9]+)($|[-+]) ]]; then
    PKG_VERSION=${BASH_REMATCH[1]}
fi
mkdir -p "$ROOT/dist"
WORK=$(mktemp -d "$ROOT/dist/.macos-pkg.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/root/usr/local/bin" "$WORK/root/usr/local/share/man/man1" "$WORK/root/usr/local/share/info" "$WORK/packages"
install -m 0644 man/bobo.1 "$WORK/root/usr/local/share/man/man1/bobo.1"
install -m 0644 man/bobo.info "$WORK/root/usr/local/share/info/bobo.info"
BINARY="$WORK/root/usr/local/bin/bobo"
if [[ $# == 0 ]]; then
    for arch in arm64 amd64; do
        CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath \
            -ldflags "-X main.version=$VERSION" -o "$WORK/bobo-$arch" ./cmd/bobo
    done
    set -- "$WORK/bobo-arm64" "$WORK/bobo-amd64"
fi
lipo -create "$1" "$2" -output "$BINARY"
chmod 755 "$BINARY"
PRODUCT_ARGS=(--distribution "$WORK/distribution.xml")
if [[ -n ${PKG_SIGN_IDENTITY:-} && -n ${BIN_SIGN_IDENTITY:-} ]]; then
    codesign --force --options runtime --timestamp --sign "$BIN_SIGN_IDENTITY" "$BINARY"
    codesign --verify --strict --verbose=2 "$BINARY"
    PRODUCT_ARGS+=(--sign "$PKG_SIGN_IDENTITY" --timestamp)
else
    echo "Note: building unsigned; set both BIN_SIGN_IDENTITY (Developer ID Application)"
    echo "and PKG_SIGN_IDENTITY (Developer ID Installer) to sign the binary and installer."
fi

pkgbuild --root "$WORK/root" --identifier org.turetzky.bobo \
    --version "$PKG_VERSION" --install-location / --ownership recommended \
    "$WORK/packages/bobo-component.pkg"
# macOS tags every new file with com.apple.provenance, which cannot be removed.
# pkgbuild stores extended attributes as AppleDouble "._" entries, and the
# installer writes those next to the real files. Rebuild the component's
# payload with cpio (the odc format carries no extended attributes) and its
# Bom from pkgbuild's own listing (same owners and modes) without "._" lines.
COMPONENT="$WORK/packages/bobo-component.pkg"
pkgutil --expand "$COMPONENT" "$WORK/component"
lsbom "$WORK/component/Bom" | grep -v '/\._' > "$WORK/bom.txt"
rm "$WORK/component/Bom" "$COMPONENT"
mkbom -i "$WORK/bom.txt" "$WORK/component/Bom"
(cd "$WORK/root" && find . | LC_ALL=C sort | cpio -o --quiet --format odc -R 0:0 | gzip -9n) \
    > "$WORK/component/Payload"
pkgutil --flatten "$WORK/component" "$COMPONENT"
sed "s/@VERSION@/$PKG_VERSION/g" packaging/macos/distribution.xml > "$WORK/distribution.xml"
PACKAGE="$ROOT/dist/bobo-$VERSION.pkg"
productbuild "${PRODUCT_ARGS[@]}" \
    --resources "$ROOT/packaging/macos/resources" --package-path "$WORK/packages" \
    "$WORK/bobo.pkg"

# Inspect the payload without installing anything or requiring sudo.
lipo -info "$BINARY"
payload=$(pkgutil --payload-files "$WORK/bobo.pkg")
printf '%s\n' "$payload"
archived=$(gzip -dc "$WORK/component/Payload" | cpio -it --quiet)
if grep -q '/\._' <<<"$payload$archived"; then
    echo "error: the installer payload contains AppleDouble ._ files" >&2
    exit 1
fi
pkgutil --expand "$WORK/bobo.pkg" "$WORK/expanded"
"$BINARY" -version
cp "$BINARY" "$ROOT/dist/bobo-$VERSION"
mv "$WORK/bobo.pkg" "$PACKAGE"
echo "Built $PACKAGE"

# Optional notarization after a signed build (not performed by this script):
# xcrun notarytool store-credentials bobo-notary --apple-id APPLE_ID --team-id TEAM_ID --password APP_SPECIFIC_PASSWORD
# xcrun notarytool submit dist/bobo-VERSION.pkg --keychain-profile bobo-notary --wait
# xcrun stapler staple dist/bobo-VERSION.pkg
# xcrun stapler validate dist/bobo-VERSION.pkg
