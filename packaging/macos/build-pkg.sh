#!/bin/bash
set -euo pipefail

name=bobo
if [[ ${1:-} == --engine ]]; then
    name=bobo-engine
    shift
fi

if [[ $# != 0 && $# != 2 ]]; then
    echo "Usage: build-pkg.sh [--engine] [ARM64_BINARY AMD64_BINARY]" >&2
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
mkdir -p "$WORK/root/usr/local/bin" "$WORK/packages"
# Bash 3.2 of macOS calls an empty array unset, hence ${X[@]+...} below.
PKG_ARGS=()
if [[ $name == bobo-engine ]]; then
    install -d -m 0755 "$WORK/root/usr/local/share/doc/$name" "$WORK/scripts"
    install -m 0644 packaging/engine/copyright "$WORK/root/usr/local/share/doc/$name/copyright"
    sed "s/@VERSION@/$PKG_VERSION/g" packaging/macos/preinstall > "$WORK/scripts/preinstall"
    chmod 0755 "$WORK/scripts/preinstall"
    PKG_ARGS+=(--scripts "$WORK/scripts")
else
    mkdir -p "$WORK/root/usr/local/share/man/man1" "$WORK/root/usr/local/share/info" \
        "$WORK/root/usr/local/share/zsh/site-functions" \
        "$WORK/root/usr/local/share/bash-completion/completions" \
        "$WORK/root/usr/local/share/fish/vendor_completions.d"
    install -m 0644 man/bobo.1 "$WORK/root/usr/local/share/man/man1/bobo.1"
    install -m 0644 man/bobo.info "$WORK/root/usr/local/share/info/bobo.info"
    # Generate on the build host; package binaries target both macOS architectures.
    go run ./cmd/bobo -completion zsh > "$WORK/root/usr/local/share/zsh/site-functions/_bobo"
    go run ./cmd/bobo -completion bash > "$WORK/root/usr/local/share/bash-completion/completions/bobo"
    go run ./cmd/bobo -completion fish > "$WORK/root/usr/local/share/fish/vendor_completions.d/bobo.fish"
    chmod 0644 "$WORK/root/usr/local/share/zsh/site-functions/_bobo" \
        "$WORK/root/usr/local/share/bash-completion/completions/bobo" \
        "$WORK/root/usr/local/share/fish/vendor_completions.d/bobo.fish"
    test -s "$WORK/root/usr/local/share/zsh/site-functions/_bobo"
    test -s "$WORK/root/usr/local/share/bash-completion/completions/bobo"
    test -s "$WORK/root/usr/local/share/fish/vendor_completions.d/bobo.fish"
fi
BINARY="$WORK/root/usr/local/bin/$name"
if [[ $# == 0 ]]; then
    for arch in arm64 amd64; do
        CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath \
            -ldflags "-X main.version=$VERSION" -o "$WORK/$name-$arch" ./cmd/$name
    done
    set -- "$WORK/$name-arm64" "$WORK/$name-amd64"
fi
if [[ $name == bobo-engine ]]; then
    sh packaging/engine/check-copyright.sh "$1"
    sh packaging/engine/check-copyright.sh "$2"
fi
lipo -create "$1" "$2" -output "$BINARY"
chmod 755 "$BINARY"
PRODUCT_ARGS=(--distribution "$WORK/distribution.xml")
if [[ -n ${PKG_SIGN_IDENTITY:-} && -n ${BIN_SIGN_IDENTITY:-} ]]; then
    SIGN_ARGS=()
    if [[ $name == bobo-engine ]]; then
        SIGN_ARGS+=(--entitlements packaging/macos/bobo-engine.entitlements)
    fi
    codesign ${SIGN_ARGS[@]+"${SIGN_ARGS[@]}"} --force --options runtime --timestamp --sign "$BIN_SIGN_IDENTITY" "$BINARY"
    codesign --verify --strict --verbose=2 "$BINARY"
    PRODUCT_ARGS+=(--sign "$PKG_SIGN_IDENTITY" --timestamp)
else
    echo "Note: building unsigned; set both BIN_SIGN_IDENTITY (Developer ID Application)"
    echo "and PKG_SIGN_IDENTITY (Developer ID Installer) to sign the binary and installer."
fi

pkgbuild ${PKG_ARGS[@]+"${PKG_ARGS[@]}"} --root "$WORK/root" --identifier org.turetzky.$name \
    --version "$PKG_VERSION" --install-location / --ownership recommended \
    "$WORK/packages/$name-component.pkg"
# macOS tags every new file with com.apple.provenance, which cannot be removed.
# pkgbuild stores extended attributes as AppleDouble "._" entries, and the
# installer writes those next to the real files. Rebuild the component's
# payload with cpio (the odc format carries no extended attributes) and its
# Bom from pkgbuild's own listing (same owners and modes) without "._" lines.
COMPONENT="$WORK/packages/$name-component.pkg"
pkgutil --expand "$COMPONENT" "$WORK/component"
lsbom "$WORK/component/Bom" | grep -v '/\._' > "$WORK/bom.txt"
rm "$WORK/component/Bom" "$COMPONENT"
mkbom -i "$WORK/bom.txt" "$WORK/component/Bom"
(cd "$WORK/root" && find . | LC_ALL=C sort | cpio -o --quiet --format odc -R 0:0 | gzip -9n) \
    > "$WORK/component/Payload"
pkgutil --flatten "$WORK/component" "$COMPONENT"
welcome=welcome.txt
if [[ $name == bobo-engine ]]; then welcome=bobo-engine.txt; fi
sed -e "s/@VERSION@/$PKG_VERSION/g" -e "s/@NAME@/$name/g" -e "s/@WELCOME@/$welcome/g" packaging/macos/distribution.xml > "$WORK/distribution.xml"
PACKAGE="$ROOT/dist/$name-$VERSION.pkg"
productbuild "${PRODUCT_ARGS[@]}" \
    --resources "$ROOT/packaging/macos/resources" --package-path "$WORK/packages" \
    "$WORK/$name.pkg"

# Inspect the payload without installing anything or requiring sudo.
lipo -info "$BINARY"
payload=$(pkgutil --payload-files "$WORK/$name.pkg")
printf '%s\n' "$payload"
if [[ $name == bobo ]]; then
    for completion in \
        /usr/local/share/zsh/site-functions/_bobo \
        /usr/local/share/bash-completion/completions/bobo \
        /usr/local/share/fish/vendor_completions.d/bobo.fish; do
        grep -Fqx "$completion" <<<"$payload" || {
            echo "error: installer payload is missing $completion" >&2
            exit 1
        }
    done
fi
archived=$(gzip -dc "$WORK/component/Payload" | cpio -it --quiet)
if grep -q '/\._' <<<"$payload$archived"; then
    echo "error: the installer payload contains AppleDouble ._ files" >&2
    exit 1
fi
pkgutil --expand "$WORK/$name.pkg" "$WORK/expanded"
if [[ $name == bobo-engine ]]; then
    [[ $("$BINARY" version) == "$VERSION" ]]
    "$BINARY" check
else
    [[ $("$BINARY" -version) == "bobo $VERSION" ]]
fi
cp "$BINARY" "$ROOT/dist/$name-$VERSION"
mv "$WORK/$name.pkg" "$PACKAGE"
echo "Built $PACKAGE"

# Optional notarization after a signed build (not performed by this script):
# xcrun notarytool store-credentials bobo-notary --apple-id APPLE_ID --team-id TEAM_ID --password APP_SPECIFIC_PASSWORD
# xcrun notarytool submit dist/bobo-VERSION.pkg --keychain-profile bobo-notary --wait
# xcrun stapler staple dist/bobo-VERSION.pkg
# xcrun stapler validate dist/bobo-VERSION.pkg
