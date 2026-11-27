#!/bin/sh
# Print the build version without a leading "v".
# Tagged:   git describe, e.g. 1.2.0 or 1.2.0-3-gabc1234[-dirty]
# Untagged: 0.0.0-<commit count>-g<sha>[-dirty], so versions still
#           increase with every commit (the count orders them).
set -eu
cd "$(dirname "$0")/.."
if v=$(git describe --tags --dirty 2>/dev/null); then
  :
elif sha=$(git rev-parse --short HEAD 2>/dev/null); then
  v="0.0.0-$(git rev-list --count HEAD)-g$sha"
  git diff --quiet HEAD 2>/dev/null || v="$v-dirty"
else
  v=0.0.0-dev
fi
printf '%s\n' "${v#v}"
