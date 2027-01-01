#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Native Go environment ==="
go version
go env GOOS GOARCH CGO_ENABLED GOTOOLCHAIN CC

if [[ "$(go env GOTOOLCHAIN)" != "local" ]]; then
    echo "ERROR: GOTOOLCHAIN must be local." >&2
    exit 1
fi

if [[ "$(go env CGO_ENABLED)" != "1" ]]; then
    echo "ERROR: CGO is required for race-enabled tests." >&2
    exit 1
fi

echo "=== Dependency integrity ==="
go mod verify

echo "=== Native build ==="
if [[ "$(go env GOOS)" == "windows" ]]; then
    go build -mod=readonly ./...
else
    go build -mod=readonly ./internal/...
fi

echo "=== Native static analysis ==="
go vet -mod=readonly ./...

echo "=== Native race-enabled regression ==="
go test -mod=readonly \
    -race \
    -v \
    -count=3 \
    -timeout=180s \
    ./...

echo "All native platform checks passed."
