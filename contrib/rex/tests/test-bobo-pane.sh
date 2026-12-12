#!/bin/sh
set -eu

script_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
script=$script_dir/bobo-pane
tmp=${TMPDIR:-/tmp}/bobo-pane-test-$$
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
mkdir -p "$tmp/bin"

cat >"$tmp/bin/rex" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" >"$ARGV_FILE"
EOF
cat >"$tmp/bin/bobo" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" >"$ARGV_FILE"
EOF
chmod +x "$tmp/bin/rex" "$tmp/bin/bobo"

if ! sh -n "$script"; then
	exit 1
fi

ARGV_FILE=$tmp/argv PATH=$tmp/bin:$PATH REX_BLOCK=block:123 "$script" 'https://example.org/a?x=one&y=two'
cat >"$tmp/want" <<'EOF'
split
-b
block:123
--split=right
--ratio
50
--label
bobo
--
bobo
--
https://example.org/a?x=one&y=two
EOF
cmp "$tmp/want" "$tmp/argv"

ARGV_FILE=$tmp/argv PATH=$tmp/bin:$PATH REX_BLOCK= "$script" 'https://example.org/a b'
printf '%s\n%s\n' '--' 'https://example.org/a b' >"$tmp/want"
cmp "$tmp/want" "$tmp/argv"

if ARGV_FILE=$tmp/argv PATH=$tmp/bin:$PATH "$script" -dump >"$tmp/out" 2>&1; then
	printf '%s\n' 'expected dash-prefixed argument to fail' >&2
	exit 1
fi
if ARGV_FILE=$tmp/argv PATH=$tmp/bin:$PATH "$script" one two >"$tmp/out" 2>&1; then
	printf '%s\n' 'expected multiple arguments to fail' >&2
	exit 1
fi
