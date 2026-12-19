#!/bin/bash
set -euo pipefail

if [[ $(uname -s) != Darwin ]]; then
    echo "This uninstaller requires macOS." >&2
    exit 1
fi
if [[ $EUID -ne 0 ]]; then
    echo "Run this script as root to remove /usr/local/bin/bobo, its man page and its receipt." >&2
    exit 1
fi
rm -f /usr/local/bin/bobo /usr/local/share/man/man1/bobo.1 /usr/local/share/info/bobo.info
# Older installers also wrote AppleDouble sidecars next to these files.
rm -f /usr/local/bin/._bobo /usr/local/share/man/man1/._bobo.1 /usr/local/share/info/._bobo.info
if pkgutil --pkg-info org.turetzky.bobo >/dev/null 2>&1; then
    pkgutil --forget org.turetzky.bobo
fi
