#!/bin/bash
set -euo pipefail

if [[ $(uname -s) != Darwin ]]; then
    echo "This uninstaller requires macOS." >&2
    exit 1
fi
if [[ $EUID -ne 0 ]]; then
    echo "Run this script as root to remove bobo, bobo-engine, the manuals and receipts." >&2
    exit 1
fi
rm -f /usr/local/bin/bobo-engine /usr/local/share/doc/bobo-engine/copyright
rmdir /usr/local/share/doc/bobo-engine 2>/dev/null || true
rm -f /usr/local/bin/bobo /usr/local/share/man/man1/bobo.1 /usr/local/share/info/bobo.info \
  /usr/local/share/zsh/site-functions/_bobo \
  /usr/local/share/bash-completion/completions/bobo \
  /usr/local/share/fish/vendor_completions.d/bobo.fish
# Older installers also wrote AppleDouble sidecars next to these files.
rm -f /usr/local/bin/._bobo /usr/local/share/man/man1/._bobo.1 /usr/local/share/info/._bobo.info \
  /usr/local/share/zsh/site-functions/._bobo \
  /usr/local/share/bash-completion/completions/._bobo \
  /usr/local/share/fish/vendor_completions.d/._bobo.fish
for name in bobo-engine bobo; do
    if pkgutil --pkg-info "org.turetzky.$name" >/dev/null 2>&1; then
        pkgutil --forget "org.turetzky.$name"
    fi
done
