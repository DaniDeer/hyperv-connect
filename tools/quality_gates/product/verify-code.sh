#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Go environment ==="
go version
go env GOOS GOARCH GOTOOLCHAIN

echo "=== Dependency integrity ==="
go mod verify

echo "=== Module declaration consistency ==="
go mod tidy -diff

echo "=== Native internal package build ==="
go build -mod=readonly ./internal/...

echo "=== Windows build validation ==="
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
    go build -mod=readonly ./...

echo "=== Native static analysis ==="
go vet -mod=readonly ./...

echo "=== Windows static analysis ==="
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
    go vet -mod=readonly ./...

echo "=== Linter configuration ==="
golangci-lint config verify

echo "=== Native extended linting ==="
golangci-lint run

echo "=== Windows extended linting ==="
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
    golangci-lint run

echo "All Go code checks passed."
