#!/bin/bash
set -euo pipefail

if [[ $(uname -s) != Darwin ]]; then
    echo "This uninstaller requires macOS." >&2
    exit 1
fi
if [[ $EUID -ne 0 ]]; then
    echo "Run this script as root to remove /usr/local/bin/bobo and its receipt." >&2
    exit 1
fi
rm -f /usr/local/bin/bobo
if pkgutil --pkg-info org.turetzky.bobo >/dev/null 2>&1; then
    pkgutil --forget org.turetzky.bobo
fi
