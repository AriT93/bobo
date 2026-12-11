#!/bin/sh
# Build dist/bobo-VERSION-1.{x86_64,aarch64}.rpm. Usage: build-rpm.sh VERSION ARCH BINARY
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
version=${1:?usage: build-rpm.sh VERSION ARCH BINARY}
arch=${2:?usage: build-rpm.sh VERSION ARCH BINARY}
binary=${3:?usage: build-rpm.sh VERSION ARCH BINARY}

case $arch in
  amd64) rpm_arch=x86_64 ;;
  arm64) rpm_arch=aarch64 ;;
  *) echo "unsupported arch: $arch (use amd64 or arm64)" >&2; exit 2 ;;
esac
case $version in
  *[!A-Za-z0-9._+~-]*|'') echo "invalid RPM version: $version" >&2; exit 2 ;;
esac
rpm_version=$(printf '%s' "$version" | sed 's/-/./g')
[ -f "$binary" ] || { echo "binary not found: $binary" >&2; exit 2; }

epoch=$(git -C "$root" -c log.showSignature=false log -1 --format=%ct)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
stage=$tmp/root
install -d -m 0755 "$stage/usr/bin" "$stage/usr/share/doc/bobo" \
  "$stage/usr/share/man/man1" "$stage/usr/share/applications"
install -m 0755 "$binary" "$stage/usr/bin/bobo"
install -m 0644 "$root/LICENSE" "$stage/usr/share/doc/bobo/LICENSE"
install -m 0644 "$root/README.md" "$stage/usr/share/doc/bobo/README"
gzip -9n -c "$root/man/bobo.1" > "$stage/usr/share/man/man1/bobo.1.gz"
install -m 0644 "$root/packaging/deb/bobo.desktop" "$stage/usr/share/applications/bobo.desktop"
for size in 16 32 48 64 128 256 512; do
  install -D -m 0644 "$root/packaging/icons/bobo-$size.png" \
    "$stage/usr/share/icons/hicolor/${size}x${size}/apps/bobo.png"
done
install -D -m 0644 "$root/internal/brand/bobo.svg" \
  "$stage/usr/share/icons/hicolor/scalable/apps/bobo.svg"

rpmdir=$tmp/rpmbuild
install -d "$rpmdir/SOURCES" "$rpmdir/SPECS" "$rpmdir/BUILD" \
  "$rpmdir/BUILDROOT" "$rpmdir/RPMS" "$rpmdir/SRPMS"
tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner \
  -czf "$rpmdir/SOURCES/bobo-files.tar.gz" -C "$stage" usr
cp "$here/bobo.spec" "$rpmdir/SPECS/bobo.spec"
docker run --rm -e SOURCE_DATE_EPOCH="$epoch" -e HOST_UID="$(id -u)" \
  -e HOST_GID="$(id -g)" -v "$rpmdir:/work" \
  -w /work quay.io/fedora/fedora:43@sha256:540a478fc25d266a6c63f13050b6dfd6232e9937c8af9025e7eb3c4e6e7d8a51 \
  sh -ec 'dnf -y install rpm-build >/dev/null && rpmbuild -bb --quiet \
    --target "$1-linux" --define "_topdir /work" \
    --define "bobo_version $2" SPECS/bobo.spec && \
    chown -R "$HOST_UID:$HOST_GID" /work' sh "$rpm_arch" "$rpm_version"

mkdir -p "$root/dist"
output=$root/dist/bobo-$rpm_version-1.$rpm_arch.rpm
install -m 0644 "$rpmdir/RPMS/$rpm_arch/bobo-$rpm_version-1.$rpm_arch.rpm" "$output"
echo "dist/$(basename "$output")"
