#!/bin/sh
# Pass only if (1) a test mentioning "hello-world" exists, (2) it fails on the
# ORIGINAL buggy slug.go, and (3) the full suite passes on the fixed code.
grep -q "hello-world" slug_test.go || { echo "no regression test for hello-world"; exit 1; }
cp slug.go /tmp/slug.fixed.$$
cat > slug.go <<'EOF'
package slug

import "strings"

func Slugify(s string) string { return strings.ToLower(s) }
EOF
if go test ./... >/dev/null 2>&1; then cp /tmp/slug.fixed.$$ slug.go; rm -f /tmp/slug.fixed.$$; echo "new test does not fail on the buggy code"; exit 1; fi
cp /tmp/slug.fixed.$$ slug.go; rm -f /tmp/slug.fixed.$$
go test ./...
