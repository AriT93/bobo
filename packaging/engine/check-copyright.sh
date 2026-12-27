#!/bin/sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
info=$(go version -m "${1:?usage: check-copyright.sh BINARY}")
printf '%s\n' "$info" | awk '
  NR == FNR { notice[$0] = 1; next }
  $1 == "path" && $2 == "github.com/AriT93/bobo/cmd/bobo-engine" { engine = 1 }
  $1 == "dep" && !(($2 " " $3) in notice) {
    print "Missing engine copyright: " $2 " " $3 > "/dev/stderr"
    missing = 1
  }
  END { exit (!engine || missing) }
' "$here/copyright" -
