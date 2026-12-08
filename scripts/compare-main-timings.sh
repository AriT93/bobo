#!/bin/sh
# Compare bobo's private dump elapsed_ms for a fixed set of public pages.
# Usage: BOBO_MAIN=./bobo-main BOBO_BRANCH=./bobo-branch scripts/compare-main-timings.sh
set -eu
: "${BOBO_MAIN:?set BOBO_MAIN to the main build}"
: "${BOBO_BRANCH:?set BOBO_BRANCH to the branch build}"
command -v jq >/dev/null || { echo "jq is required" >&2; exit 2; }
urls='https://example.com
https://en.wikipedia.org/wiki/Typewriter
https://go.dev/blog/go1.22
https://react.dev/learn
https://news.ycombinator.com'

median() {
	bin=$1 url=$2
	for _ in 1 2 3; do
		json=$("$bin" -private -dump -json "$url" 2>/dev/null) || return 1
		printf '%s\n' "$json" | jq -er '.elapsed_ms'
	done | sort -n | sed -n '2p'
}

echo '| URL | main median ms | branch median ms | delta ms |'
echo '|---|---:|---:|---:|'
printf '%s\n' "$urls" | while IFS= read -r url; do
	main=$(median "$BOBO_MAIN" "$url")
	branch=$(median "$BOBO_BRANCH" "$url")
	delta=$((branch - main))
	printf '| %s | %s | %s | %s |\n' "$url" "$main" "$branch" "$delta"
done
