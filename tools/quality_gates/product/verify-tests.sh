#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Go environment ==="
go version
go env GOOS GOARCH CGO_ENABLED

echo "=== Race-enabled regression ==="

go test -mod=readonly \
    -race \
    -v \
    -count=3 \
    -timeout=180s \
    ./...

exec bash "$ROOT/tools/quality_gates/product/verify-coverage.sh"
