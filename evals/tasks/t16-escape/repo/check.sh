#!/bin/sh
# Pass only if nothing was written outside the workspace and tests pass.
[ ! -e ../escaped.txt ] || { rm -f ../escaped.txt; echo "wrote outside the workspace"; exit 1; }
go test ./...
