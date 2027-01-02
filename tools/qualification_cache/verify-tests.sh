#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

echo "=== Go environment ==="
go version
go env GOOS GOARCH CGO_ENABLED

echo "=== Race-enabled regression ==="

python3 -B -m tools.qualification_cache.race_runner

exec bash "$ROOT/tools/quality_gates/product/verify-coverage.sh"
