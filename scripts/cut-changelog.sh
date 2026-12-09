#!/bin/sh
# Usage: scripts/cut-changelog.sh 0.12.0 [CHANGELOG.md]
# Moves the content of "## Unreleased" under a new "## <version> - <date>"
# heading and leaves an empty Unreleased section. Fails if Unreleased is empty.
set -eu
ver="${1:?version required, e.g. 0.12.0}"
ver="${ver#v}"
file="${2:-CHANGELOG.md}"
case "$ver" in [0-9]*.[0-9]*.[0-9]*) ;; *) echo "bad version: $ver" >&2; exit 2;; esac
grep -q "^## $ver " "$file" && { echo "$file already has $ver" >&2; exit 1; }
body=$(awk '/^## Unreleased/{f=1;next} /^## /{f=0} f' "$file" | tr -d ' \n\t')
[ -n "$body" ] || { echo "Unreleased section is empty; nothing to release" >&2; exit 1; }
date=$(date -u +%Y-%m-%d)
awk -v v="$ver" -v d="$date" '/^## Unreleased/{print; print ""; print "## " v " - " d; next} {print}' "$file" > "$file.tmp"
mv "$file.tmp" "$file"
