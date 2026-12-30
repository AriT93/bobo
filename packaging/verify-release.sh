#!/bin/bash
set -euo pipefail

allow_unsigned=false
if [[ ${1:-} == --allow-unsigned ]]; then
    allow_unsigned=true
    shift
fi
if [[ $# != 1 ]]; then
    echo "Usage: verify-release.sh [--allow-unsigned] DIR" >&2
    exit 2
fi

root=$(cd -- "$(dirname -- "$0")/.." && pwd)
cd -- "$1"
asset_dir=$PWD

if [[ -e SHA256SUMS.sig ]]; then
    ssh-keygen -Y verify -f "$root/packaging/allowed_signers" \
        -I arit93@gmail.com -n file -s SHA256SUMS.sig < SHA256SUMS
elif [[ $allow_unsigned == true ]]; then
    echo "SHA256SUMS.sig is missing. Checking digests and provenance without signature verification." >&2
else
    echo "SHA256SUMS.sig is missing. Download the signed release or use --allow-unsigned for a local test." >&2
    exit 1
fi

if command -v sha256sum >/dev/null; then
    sha256sum -c SHA256SUMS
else
    shasum -a 256 -c SHA256SUMS
fi

# Every Linux and macOS bobo tarball must carry all generated shell files.
for archive in bobo-[0-9]*-linux-*.tar.gz bobo-[0-9]*-darwin-*.tar.gz; do
    [[ -f $archive ]] || continue
    contents=$(tar -tzf "$archive")
    for completion in \
        share/zsh/site-functions/_bobo \
        share/bash-completion/completions/bobo \
        share/fish/vendor_completions.d/bobo.fish; do
        grep -Fqx "$completion" <<<"$contents" || {
            echo "Missing $completion in $archive" >&2
            exit 1
        }
    done
done

shopt -s nullglob
provenance=(bobo-*.intoto.jsonl)
if [[ ${#provenance[@]} != 1 ]]; then
    echo "Expected one bobo-*.intoto.jsonl provenance file in $asset_dir" >&2
    exit 1
fi

cd "$root/internal/tools/provenance"
GO111MODULE=off GOWORK=off GOFLAGS= GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off \
    go run . -verify -dir "$asset_dir" -out "$asset_dir/${provenance[0]}"
