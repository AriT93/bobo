#!/bin/bash
set -euo pipefail
export LC_ALL=C

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

if [[ $# != 1 ]]; then
    echo "Usage: publish-github-release.sh TAG" >&2
    exit 2
fi
tag=$1
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "Expected a release tag of the form vX.Y.Z"
if [[ -z ${GH_RELEASE_TOKEN:-} ]]; then
    echo "Skipping GitHub release because GH_RELEASE_TOKEN is missing."
    exit 0
fi

# Keep tokens out of curl's arguments and the environment of child processes.
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf 'Authorization: token %s\n' "${TOKEN:?missing Forgejo token}" > "$work/forgejo-header"
printf 'Authorization: Bearer %s\n' "$GH_RELEASE_TOKEN" > "$work/github-header"
unset TOKEN GH_RELEASE_TOKEN

root=$(cd -- "$(dirname -- "$0")/.." && pwd)
forgejo_releases="${API_URL%/}/repos/$REPOSITORY/releases"
github_api=${GH_RELEASE_API_URL:-https://api.github.com}
github_repo="${github_api%/}/repos/AriT93/bobo"
github_upload=${GH_RELEASE_UPLOAD_URL:-https://uploads.github.com}
github_upload="${github_upload%/}/repos/AriT93/bobo/releases"
mirror_wait=${GH_RELEASE_MIRROR_WAIT:-300}
[[ $mirror_wait =~ ^(0|[1-9][0-9]{0,2})$ ]] || fail "Invalid GitHub mirror wait"

forgejo() {
    curl -q --fail --silent --show-error --header "@$work/forgejo-header" "$@"
}

github() {
    curl -q --silent --show-error --header "@$work/github-header" "$@"
}

sha256() {
    if command -v sha256sum >/dev/null; then
        sha256sum
    else
        shasum -a 256
    fi
}

# The authenticated list can include drafts. Check the release state even on dispatch.
release=""
for ((page = 1; ; page++)); do
    entries=$(forgejo "$forgejo_releases?limit=50&page=$page")
    matches=$(jq -ce --arg tag "$tag" '
        if type == "array" then map(select(.tag_name == $tag))
        else error("Expected a release list") end
    ' <<< "$entries")
    if [[ $matches != '[]' ]]; then
        release=$(jq -ce 'if length == 1 then .[0] else error("Multiple releases for tag") end' <<< "$matches")
        break
    fi
    [[ $(jq -r 'length' <<< "$entries") != 0 ]] || break
done
[[ -n $release ]] || fail "Forgejo release $tag was not found"
jq -e '.draft == false and .prerelease == false' <<< "$release" >/dev/null ||
    fail "Forgejo release $tag must be published and must not be a prerelease"

attached=$(jq -er '
    .assets | if type != "array" then error("Expected Forgejo release assets") else . end |
    map(
        if .type == "attachment" and (.name | type) == "string" and (.uuid | type) == "string"
        then [.name, .uuid] | @tsv
        else error("Invalid Forgejo asset metadata") end
    ) | join("\n")
' <<< "$release")
mkdir "$work/assets"
assets=()
server="${API_URL%/}"
server="${server%/api/v1}"
while IFS=$'\t' read -r name uuid; do
    [[ -n $name || -n $uuid ]] || continue
    [[ $name =~ ^[[:alnum:]_][[:alnum:]_.-]*$ && ! -e "$work/assets/$name" ]] ||
        fail "Invalid or duplicate Forgejo asset: $name"
    # Download by attachment UUID. In a private repository this needs a user
    # token with read:repository (FJ_RELEASE_TOKEN); the Actions job token
    # gets 404 from both /attachments/UUID and /releases/download/TAG/NAME.
    [[ $uuid =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] ||
        fail "Unexpected attachment ID for Forgejo asset $name"
    forgejo --location --proto-redir '=https' --output "$work/assets/$name" "$server/attachments/$uuid" ||
        fail "Could not download Forgejo asset $name (is FJ_RELEASE_TOKEN set with read:repository?)"
    assets+=("$name")
done <<< "$attached"
[[ -f "$work/assets/SHA256SUMS.sig" ]] || fail "Forgejo release $tag is missing SHA256SUMS.sig"

if ! verification=$(bash "$root/packaging/verify-release.sh" "$work/assets"); then
    fail "Forgejo release $tag failed verification"
fi
printf '%s\n' "$verification"
forgejo_commit=$(git -C "$root" rev-parse --verify "refs/tags/$tag^{commit}") ||
    fail "Forgejo tag $tag is missing from the checkout"
[[ $verification == *$'\n'"Source commit: $forgejo_commit" ]] ||
    fail "Verified provenance does not match Forgejo tag $tag ($forgejo_commit)"

# GitHub Git data refs can point directly to a commit or to one or more tag objects.
# 404 means the ref (or its object) is still missing from the mirror.
github_tag_commit() {
    local url="$github_repo/git/ref/tags/$tag" status object_type sha depth
    for ((depth = 0; depth < 16; depth++)); do
        status=$(github --max-time 10 --output "$work/tag.json" --write-out '%{http_code}' "$url") || return 1
        case $status in
            404) return 2 ;;
            200) ;;
            *) printf 'GitHub tag lookup returned HTTP %s\n' "$status" >&2; return 1 ;;
        esac
        sha=$(jq -er '.object.sha | select(type == "string" and test("^[a-f0-9]{40}$"))' "$work/tag.json") ||
            return 1
        object_type=$(jq -er '.object.type' "$work/tag.json") || return 1
        case $object_type in
            commit) printf '%s\n' "$sha"; return 0 ;;
            tag) url="$github_repo/git/tags/$sha" ;;
            *) return 1 ;;
        esac
    done
    return 1
}

deadline=$((SECONDS + mirror_wait))
while :; do
    if github_commit=$(github_tag_commit); then
        [[ $github_commit == "$forgejo_commit" ]] && break
        mirror_status="points to $github_commit on GitHub, expected $forgejo_commit"
    elif [[ $? == 2 ]]; then
        mirror_status="is missing on GitHub"
    else
        fail "Could not resolve GitHub tag $tag"
    fi
    remaining=$((deadline - SECONDS))
    ((remaining > 0)) || fail "Tag $tag $mirror_status after waiting for the mirror"
    sleep "$((remaining < 10 ? remaining : 10))"
done

version=${tag#v}
git -C "$root" show "$forgejo_commit:CHANGELOG.md" |
    awk -v version="$version" '
        index($0, "## [" version "]") == 1 { found=1; next }
        found && /^## / { found=0 }
        found { gsub(/ \(#[0-9]+\)/, ""); print }
    ' > "$work/notes"
[[ -s "$work/notes" ]] || fail "CHANGELOG.md at $tag has no section for $version"
cat >> "$work/notes" <<NOTES

### Verify a download

Download all release assets and run \`packaging/verify-release.sh DIR\` from a
trusted checkout. The script checks \`SHA256SUMS.sig\` against the release key
in \`packaging/allowed_signers\` and verifies the asset checksums and build
provenance. See the
[verification instructions](https://github.com/AriT93/bobo/blob/$tag/docs/release.md#verify-a-release)
for checking a single asset.
NOTES

# The by-tag endpoint only finds published releases. List with write access so
# an interrupted run can reuse a draft and verify its existing assets.
for ((page = 1; ; page++)); do
    github --fail --output "$work/releases.json" "$github_repo/releases?per_page=100&page=$page"
    matches=$(jq -ce --arg tag "$tag" '
        if type == "array" then map(select(.tag_name == $tag))
        else error("Expected a GitHub release list") end
    ' "$work/releases.json")
    if [[ $matches != '[]' ]]; then
        jq -ce 'if length == 1 then .[0] else error("Multiple GitHub releases for tag") end' \
            <<< "$matches" > "$work/release.json"
        break
    fi
    [[ $(jq -r 'length' "$work/releases.json") == 100 ]] || break
done
if [[ ! -f "$work/release.json" ]]; then
    jq -n --arg tag "$tag" --arg commit "$forgejo_commit" --arg name "bobo $version" \
        --rawfile body "$work/notes" \
        '{tag_name:$tag,target_commitish:$commit,name:$name,body:$body,draft:true,prerelease:false}' \
        > "$work/create.json"
    github --fail --header 'Content-Type: application/json' --data-binary "@$work/create.json" \
        --output "$work/release.json" "$github_repo/releases"
    jq -e '.draft == true' "$work/release.json" >/dev/null ||
        fail "GitHub did not confirm creation of a draft for $tag"
fi
release_id=$(jq -er --arg tag "$tag" '
    select(.tag_name == $tag and (.draft | type) == "boolean" and .prerelease == false) |
    .id | select(type == "number" and . > 0 and floor == .)
' "$work/release.json") || fail "Expected a stable GitHub release for $tag"

check_asset() {
    local name=$1 id=$2 digest=$3 wanted actual
    wanted=$(sha256 < "$work/assets/$name")
    if [[ -n $digest ]]; then
        [[ $digest == "sha256:${wanted%% *}" ]] ||
            fail "SHA-256 mismatch for GitHub release $tag asset: $name"
    else
        github --fail --location --proto-redir '=https' --header 'Accept: application/octet-stream' \
            --output "$work/github-asset" "$github_repo/releases/assets/$id"
        actual=$(sha256 < "$work/github-asset")
        [[ ${actual%% *} == "${wanted%% *}" ]] ||
            fail "SHA-256 mismatch for GitHub release $tag asset: $name"
    fi
}

# Check the entire GitHub inventory before uploading any missing assets.
verified=$'\n'
for ((page = 1; ; page++)); do
    github --fail --output "$work/assets.json" "$github_repo/releases/$release_id/assets?per_page=100&page=$page"
    attached=$(jq -er '
        if type != "array" then error("Expected GitHub release assets") else . end |
        map(
            if (.name | type) == "string" and (.id | type) == "number" and
                (.id | . > 0 and floor == .) and ((.digest // "") | type) == "string"
            then [.name, .id, (.digest // "")] | @tsv
            else error("Invalid GitHub asset metadata") end
        ) | join("\n")
    ' "$work/assets.json")
    while IFS=$'\t' read -r name id digest; do
        [[ -n $name || -n $id ]] || continue
        [[ $name =~ ^[[:alnum:]_][[:alnum:]_.-]*$ && -f "$work/assets/$name" ]] ||
            fail "Unexpected GitHub asset on release $tag: $name"
        [[ $verified != *$'\n'"$name"$'\n'* ]] || fail "Duplicate GitHub asset on release $tag: $name"
        check_asset "$name" "$id" "$digest"
        verified+="$name"$'\n'
    done <<< "$attached"
    [[ $(jq -r 'length' "$work/assets.json") == 100 ]] || break
done

for name in "${assets[@]}"; do
    [[ $verified != *$'\n'"$name"$'\n'* ]] || continue
    github --fail --header 'Content-Type: application/octet-stream' \
        --data-binary "@$work/assets/$name" --output "$work/upload.json" \
        "$github_upload/$release_id/assets?name=$name"
    id=$(jq -er --arg name "$name" '
        select(.name == $name and .state == "uploaded") |
        .id | select(type == "number" and . > 0 and floor == .)
    ' "$work/upload.json") || fail "GitHub did not confirm upload of $name"
    digest=$(jq -er '(.digest // "") | select(type == "string")' "$work/upload.json")
    check_asset "$name" "$id" "$digest"
done

if jq -e '.draft == true' "$work/release.json" >/dev/null; then
    github --fail --request PATCH --header 'Content-Type: application/json' \
        --data '{"draft":false,"make_latest":"true"}' --output "$work/published.json" \
        "$github_repo/releases/$release_id"
    jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false and .prerelease == false' \
        "$work/published.json" >/dev/null || fail "GitHub did not confirm publication of $tag"
fi
echo "GitHub release $tag has all verified assets"
