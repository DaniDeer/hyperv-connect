#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Targeted Nix store maintenance ==="
python3 -B tests/infrastructure/nix-store-maintenance-test.py
python3 -B tests/infrastructure/nix-store-maintenance-boundary-test.py

echo "=== Development environment contracts ==="
python3 -B tests/infrastructure/development-environment-test.py
python3 -B tests/infrastructure/development-environment-boundary-test.py
