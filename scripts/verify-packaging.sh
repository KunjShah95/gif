#!/bin/sh
# Usage: scripts/verify-packaging.sh DIR CHECKSUMS
# Verifies rendered package-manager manifests (output of `gif packaging`):
# Homebrew formula parses as Ruby, Scoop manifest is valid JSON, Winget
# manifest is valid YAML, and every sha256 they contain appears in CHECKSUMS.
set -eu
dir="${1:?manifest dir}"; sums="${2:?checksums file}"
rb="$dir/homebrew/gif.rb"; sc="$dir/scoop/gif.json"; wg="$dir/winget/KunjShah95.Gif.yaml"
for f in "$rb" "$sc" "$wg"; do [ -s "$f" ] || { echo "missing or empty: $f" >&2; exit 1; }; done
ruby -c "$rb" >/dev/null
python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$sc"
python3 -c 'import yaml,sys; yaml.safe_load(open(sys.argv[1]))' "$wg"
n=0
for f in "$rb" "$sc" "$wg"; do
  for h in $(grep -oE '[0-9a-fA-F]{64}' "$f" | tr 'A-F' 'a-f' | sort -u); do
    grep -qi "$h" "$sums" || { echo "hash $h in $f is not in $sums" >&2; exit 1; }
    n=$((n+1))
  done
done
[ "$n" -gt 0 ] || { echo "no sha256 found in the manifests" >&2; exit 1; }
echo "packaging manifests OK ($n hashes verified)"
