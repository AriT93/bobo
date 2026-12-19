#!/bin/bash
set -euo pipefail

if [[ $# != 2 ]]; then
    echo "Usage: verify-release-tag.sh TAG ALLOWED_SIGNERS" >&2
    exit 2
fi

tag=$1
signers=$2
ref="refs/tags/$tag"
if [[ ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "Expected a semantic version tag such as v1.2.3, got $tag" >&2
    exit 1
fi

if [[ $(git cat-file -t "$ref" 2>/dev/null) != tag ]]; then
    echo "Release tag $tag must be an annotated tag" >&2
    exit 1
fi

if [[ $(git for-each-ref --format='%(tag)' "$ref") != "$tag" ]]; then
    echo "Release tag $tag does not match the name in the signed tag object" >&2
    exit 1
fi

if ! git -c gpg.ssh.allowedSignersFile="$signers" -c gpg.ssh.program=ssh-keygen \
    -c gpg.openpgp.program=false -c gpg.x509.program=false verify-tag "$ref" >&2; then
    echo "Release tag $tag must have a valid owner SSH signature" >&2
    exit 1
fi

commit=$(git rev-parse --verify "$ref^{commit}")
if ! git merge-base --is-ancestor "$commit" refs/remotes/origin/main; then
    echo "Release tag $tag must point to a commit on origin/main" >&2
    exit 1
fi

printf '%s\n' "$commit"
