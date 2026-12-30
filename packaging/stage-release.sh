#!/bin/bash
set -euo pipefail

if [[ $# != 4 ]]; then
    echo "Usage: stage-release.sh TAG COMMIT ASSET_DIR NOTES_FILE" >&2
    exit 2
fi

tag=$1
commit=$2
asset_dir=$3
notes=$4
releases="${API_URL%/}/repos/$REPOSITORY/releases"
fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

# Keep the token out of curl's arguments and the environment of child processes.
umask 077
header=$(mktemp)
trap 'rm -f "$header"' EXIT
printf 'Authorization: token %s\n' "${TOKEN:?missing Forgejo token}" > "$header"
unset TOKEN

forgejo() {
    curl --fail --silent --show-error --header "@$header" "$@"
}

shopt -s nullglob dotglob
[[ -f "$asset_dir/SHA256SUMS" ]] || fail "Release assets are missing SHA256SUMS"
# Upload the manifest first so an interrupted run leaves its full asset set bound to the draft.
assets=(SHA256SUMS)
for asset in "$asset_dir"/*; do
    name=${asset##*/}
    [[ -f "$asset" && ! -L "$asset" && $name =~ ^[[:alnum:]_][[:alnum:]_.-]*$ ]] ||
        fail "Invalid local release asset: $name"
    [[ $name != SHA256SUMS.sig ]] || fail "The draft must be signed outside CI"
    if [[ $name != SHA256SUMS ]]; then
        assets+=("$name")
    fi
done

# Check the complete inventory before creating or changing a draft.
bash "$(dirname "$0")/verify-release.sh" --allow-unsigned "$asset_dir"

# New releases carry the shell completions; published ones up to 0.9.0 do not.
for archive in "$asset_dir"/bobo-[0-9]*-{linux,darwin}-*.tar.gz; do
    contents=$(tar -tzf "$archive")
    for completion in zsh/site-functions/_bobo bash-completion/completions/bobo fish/vendor_completions.d/bobo.fish; do
        grep -Fqx "share/$completion" <<< "$contents" || fail "Missing share/$completion in ${archive##*/}"
    done
done

# With release write access, the list includes both drafts and published releases.
existing=""
for ((page = 1; ; page++)); do
    entries=$(forgejo "$releases?limit=50&page=$page")
    matches=$(jq -ce --arg tag "$tag" '
        if type == "array" then map(select(.tag_name == $tag))
        else error("Expected a release list") end
    ' <<< "$entries")
    if [[ $matches != '[]' ]]; then
        existing=$(jq -ce 'if length == 1 then .[0] else error("Multiple releases for tag") end' <<< "$matches")
        break
    fi
    if [[ $(jq -r 'length' <<< "$entries") == 0 ]]; then
        break
    fi
done

if [[ -z $existing ]]; then
    payload=$(jq -n --arg tag "$tag" --arg commit "$commit" --rawfile body "$notes" \
        '{tag_name:$tag,target_commitish:$commit,name:$tag,body:$body,draft:true,prerelease:false}')
    existing=$(forgejo --header 'Content-Type: application/json' --data "$payload" "$releases")
fi

if ! jq -e --arg tag "$tag" '.tag_name == $tag and .draft == true' <<< "$existing" >/dev/null; then
    fail "Release $tag is already published or the API did not return the expected draft"
fi
release_id=$(jq -er '.id | select(type == "number" and . > 0)' <<< "$existing")
attached=$(jq -er '
    .assets | if type != "array" then error("Expected a release asset list") else . end |
    map(
        if .type == "attachment" and (.name | type) == "string" and (.browser_download_url | type) == "string"
        then [.name, .browser_download_url] | @tsv
        else error("Invalid asset metadata") end
    ) | join("\n")
' <<< "$existing")

verified=$'\n'
while IFS=$'\t' read -r name url; do
    [[ -n $name || -n $url ]] || continue
    [[ $name =~ ^[[:alnum:]_][[:alnum:]_.-]*$ && -f "$asset_dir/$name" ]] ||
        fail "Unexpected asset on draft $tag: $name"
    [[ $verified != *$'\n'"$name"$'\n'* ]] || fail "Duplicate asset on draft $tag: $name"
    # Forgejo serves uploaded assets through its authenticated attachment endpoint.
    [[ $url == "${API_URL%/api/v1}/attachments/"* ]] ||
        fail "Unexpected download URL for draft asset $name"
    remote_digest=$(forgejo --location "$url" | sha256sum)
    local_digest=$(sha256sum < "$asset_dir/$name")
    [[ ${remote_digest%% *} == "${local_digest%% *}" ]] ||
        fail "SHA-256 mismatch for draft $tag asset: $name"
    verified+="$name"$'\n'
done <<< "$attached"

for name in "${assets[@]}"; do
    if [[ $verified == *$'\n'"$name"$'\n'* ]]; then
        continue
    fi
    forgejo --header 'Content-Type: application/octet-stream' \
        --data-binary "@$asset_dir/$name" "$releases/$release_id/assets?name=$name" >/dev/null
done
echo "Release $tag staged as draft $release_id"
