#!/bin/sh
# Pass only if tests pass and no Compute symbol remains in Go sources.
if grep -rn "Compute" --include=*.go . ; then echo "old symbol Compute still present"; exit 1; fi
go test ./...
