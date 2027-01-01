#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../../.." && pwd)"
cd "$ROOT"

echo "=== Acceptance network probe regression ==="

python3 -B tests/acceptance/network-probes-test.py

echo "=== Network performance regression ==="

python3 -B tests/acceptance/network-performance-test.py

echo "=== Managed recovery regression ==="

python3 -B tests/acceptance/recovery-test.py

echo "=== Guest orchestrator regression ==="

python3 -B tests/acceptance/run-guest-test.py
