#!/bin/sh
# Measure bobo on this machine and print a Markdown table (issue #31).
#   scripts/measure.sh [-n RUNS] [-b BOBO] URL...
# Each run is a full `bobo -dump -json` process: wall = Chromium start + load +
# shutdown, load = bobo's own elapsed_ms. Peak PSS/RSS are sampled every 50 ms
# from /proc over bobo and all its descendants (the Chromium tree). If an Emacs
# server is running, the slowest `emacsclient -e t` round trip during each run
# is reported, to show whether Emacs stays responsive. Linux only; needs only
# POSIX sh, awk and /proc. Run 1 of the first URL is the coldest run; page
# cache is not dropped (that needs root).
set -eu
runs=3 bobo=bobo
while getopts n:b: o; do
  case $o in n) runs=$OPTARG ;; b) bobo=$OPTARG ;; *) exit 2 ;; esac
done
shift $((OPTIND - 1))
[ $# -gt 0 ] || { echo "usage: $0 [-n RUNS] [-b BOBO] URL..." >&2; exit 2; }
ms() { awk '{printf "%d", $1*1000}' /proc/uptime; }
tree() { # PIDs of $1 and all descendants
  echo "$1"; for c in $(cat /proc/"$1"/task/*/children 2>/dev/null); do tree "$c"; done; }
mem() { # "PSS_KiB RSS_KiB" summed over the tree of $1
  for p in $(tree "$1"); do
    awk '/^Pss:/{p=$2} /^Rss:/{r=$2} END{print p+0, r+0}' /proc/"$p"/smaps_rollup 2>/dev/null
  done | awk '{p+=$1; r+=$2} END{print p+0, r+0}'; }
have_emacs=no
command -v emacsclient >/dev/null 2>&1 && emacsclient -e t >/dev/null 2>&1 && have_emacs=yes
fails=0
echo "| URL | Run | Wall ms | Load ms | Peak PSS MiB | Peak RSS MiB | Max emacsclient ms | Exit |"
echo "|---|---|---|---|---|---|---|---|"
for url in "$@"; do
  i=1
  while [ "$i" -le "$runs" ]; do
    out=$(mktemp)
    t0=$(ms)
    "$bobo" -dump -json "$url" >"$out" 2>/dev/null &
    pid=$!
    pp=0 pr=0 em=0
    while kill -0 "$pid" 2>/dev/null; do
      set -- $(mem "$pid"); [ "$1" -gt "$pp" ] && pp=$1; [ "$2" -gt "$pr" ] && pr=$2
      if [ "$have_emacs" = yes ]; then
        e0=$(ms); emacsclient -e t >/dev/null 2>&1 || true; e=$(( $(ms) - e0 ))
        [ "$e" -gt "$em" ] && em=$e
      fi
      sleep 0.05
    done
    rc=0; wait "$pid" || rc=$?
    wall=$(( $(ms) - t0 ))
    load=$(sed -n 's/.*"elapsed_ms":\([0-9]*\).*/\1/p' "$out"); rm -f "$out"
    [ "$have_emacs" = yes ] || em=n/a
    status=$rc; [ "$rc" -eq 0 ] || { status="$rc FAILED"; fails=$((fails + 1)); }
    echo "| $url | $i | $wall | ${load:-n/a} | $((pp / 1024)) | $((pr / 1024)) | $em | $status |"
    i=$((i + 1))
  done
done
if [ "$fails" -gt 0 ]; then
  echo
  echo "$fails run(s) FAILED; their numbers are not measurements. Rerun one with: $bobo -dump URL" >&2
  exit 1
fi
