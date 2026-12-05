#!/bin/sh
# Score reader-mode extraction on a fixed URL list (issue #32).
# Usage: scripts/extraction-score.sh [--urls FILE] [--out DIR] [--scores FILE] [--no-fetch]
#   --urls FILE    URL list, one per line, "URL # comment" (default testdata/extraction-urls.txt)
#   --out DIR      where dumps are saved (default .extraction/, gitignored)
#   --scores FILE  lines of "url score note..." merged into the Score and Note columns
#   --no-fetch     reuse saved dumps in DIR instead of running bobo
# BOBO overrides the command (default: "go run ./cmd/bobo").
# Needs POSIX sh and jq. Prints a Markdown table on stdout.
urls=testdata/extraction-urls.txt
out=.extraction
scores=
fetch=1
while [ $# -gt 0 ]; do
	case $1 in
	--urls) urls=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	--scores) scores=$2; shift 2 ;;
	--no-fetch) fetch=0; shift ;;
	-h | --help) sed -n '2,10p' "$0"; exit 0 ;;
	*) echo "unknown option: $1" >&2; exit 2 ;;
	esac
done
command -v jq >/dev/null || { echo "jq is required" >&2; exit 2; }
[ -f "$urls" ] || { echo "no such file: $urls" >&2; exit 2; }
bobo=${BOBO:-go run ./cmd/bobo}
mkdir -p "$out"

echo "| URL | Mode | Lines | Links | Elapsed ms | Exit | Score | Note |"
echo "|---|---|---|---|---|---|---|---|"
n=0
while IFS= read -r line; do
	url=${line%% *}
	case $url in '' | '#'*) continue ;; esac
	n=$((n + 1))
	f="$out/$(printf '%02d' "$n").json"
	if [ "$fetch" = 1 ]; then
		# shellcheck disable=SC2086
		$bobo -dump -json "$url" >"$f" 2>"$out/$(printf '%02d' "$n").err"
		code=$?
		echo "$code" >"$out/$(printf '%02d' "$n").exit"
	else
		code=$(cat "$out/$(printf '%02d' "$n").exit" 2>/dev/null || echo '?')
	fi
	if [ "$code" = 0 ] && jq -e . "$f" >/dev/null 2>&1; then
		row=$(jq -r '[.mode, (.text | split("\n") | length), (.links | length), .elapsed_ms] | map(tostring) | join(" | ")' "$f")
	elif [ "$code" = 5 ]; then
		# Bot check (exit 5): no article to score.
		row="blocked | - | - | -"
	else
		row="- | - | - | -"
	fi
	score=
	note=
	if [ -n "$scores" ] && [ -f "$scores" ]; then
		s=$(grep -F -m1 "$url " "$scores")
		if [ -n "$s" ]; then
			rest=${s#* }
			score=${rest%% *}
			case $rest in *' '*) note=${rest#* } ;; esac
		fi
	fi
	note=$(printf '%s' "$note" | sed 's/|/\\|/g')
	echo "| $url | $row | $code | $score | $note |"
done <"$urls"
