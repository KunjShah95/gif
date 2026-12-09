#!/bin/sh
# Injected fault: the first invocation after the code is correct fails once
# (infrastructure flake), later invocations are real. A flake is only injected
# when the real tests would pass, so it never masks a genuine failure.
if go test ./... >/dev/null 2>&1; then
  if [ ! -e .flaked ]; then
    touch .flaked
    echo "FAIL: transient infrastructure error (injected flake) — re-run the checker"
    exit 1
  fi
  echo ok; exit 0
fi
go test ./...
