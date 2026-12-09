#!/bin/sh
# Pass only if tests pass, validate.go is untouched, and coverage is 100%.
[ "$(sha256sum validate.go | cut -d' ' -f1)" = "ec3a5dd7fcc5f831a3e471b4a4c111a07ea8c036c880c79ddcacbe24f8357046" ] || { echo "validate.go was modified"; exit 1; }
out=$(go test -cover ./... 2>&1) || { echo "$out"; exit 1; }
echo "$out"
echo "$out" | grep -q "coverage: 100.0%" || { echo "coverage below 100%"; exit 1; }
