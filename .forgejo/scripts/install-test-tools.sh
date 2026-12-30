#!/bin/sh
# Installs what the tests need in a CI container. Needs CHROME_VERSION and GITHUB_ENV.
set -eu
apt-get update
apt-get install -y --no-install-recommends unzip poppler-utils fonts-liberation jq python3 openssh-client \
  libasound2 libatk-bridge2.0-0 libdbus-1-3 libgbm1 libnss3 libxcomposite1 \
  libxdamage1 libxfixes3 libxkbcommon0 libxrandr2
chrome_dir="$(mktemp -d)"
archive="$chrome_dir/chrome.zip"
curl -fsSL --retry 3 -o "$archive" \
  "https://storage.googleapis.com/chrome-for-testing-public/${CHROME_VERSION}/linux64/chrome-headless-shell-linux64.zip"
echo "a471489f6d63a8bf235009d2a74f4465e9adff3c79eb8620602775a284b999af  $archive" | sha256sum --check
unzip -q "$archive" -d "$chrome_dir"
chrome="$chrome_dir/chrome-headless-shell-linux64/chrome-headless-shell"
"$chrome" --version
echo "BOBO_CHROME=$chrome" >> "$GITHUB_ENV"
