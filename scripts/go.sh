#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOPATH="$PWD/.runtime/linux/gopath"
export GOCACHE="$PWD/.runtime/linux/go-cache"
export GOTMPDIR="${POLIS_GO_TMPDIR:-/tmp/polis-go-tmp}"
# Test temp files must live on a Linux filesystem: drvfs mounts (/mnt/*)
# without the metadata option ignore chmod, breaking permission tests.
export TMPDIR="${POLIS_TEST_TMPDIR:-/tmp/polis-test-tmp}"
export GOPROXY="${GOPROXY:-https://goproxy.cn}"
mkdir -p "$GOTMPDIR" "$TMPDIR"
exec "$PWD/.tools/go/bin/go" "$@"
