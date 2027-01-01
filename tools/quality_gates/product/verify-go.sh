#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

export GOTOOLCHAIN=local

echo "=== Go environment ==="
go version
go env GOOS GOARCH

echo "=== Module integrity ==="
go mod verify

echo "=== Module consistency ==="
go mod tidy -diff

echo "=== Go formatting ==="
unformatted="$(gofmt -l cmd internal)"

if [[ -n "$unformatted" ]]; then
    printf '%s\n' "$unformatted"
    exit 1
fi

echo "=== Acceptance script syntax ==="
for script in \
    tests/acceptance/guest.sh \
    tests/acceptance/recovery.sh \
    tests/acceptance/start-guest.sh; do
    bash -n "$script"
done

echo "=== Static analysis ==="
go vet -mod=readonly ./...

echo "=== Race-enabled regression ==="
go test -mod=readonly -race -count=1 -timeout=120s ./...

echo "=== Windows host cross-build ==="
build_dir="$(mktemp -d)"
trap 'rm -rf "$build_dir"' EXIT

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -mod=readonly -trimpath \
    -o "$build_dir/hyperv-connect-host.exe" \
    ./cmd/host

echo "All Go qualification checks passed."
