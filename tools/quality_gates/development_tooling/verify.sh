#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Qualification toolchain regression ==="

bash tests/infrastructure/just-toolchain-test.sh

echo "=== Canonical Just recipe regression ==="

bash tests/infrastructure/just-recipes-test.sh
bash tests/infrastructure/just-development-test.sh

echo "=== Qualification runner regressions ==="
python3 -B -m unittest discover -s tools/qualification/tests -q

echo "=== Local qualification cache regressions ==="
python3 -B -m unittest discover -s tools/qualification_cache/tests -q

echo "=== Shared development support regressions ==="
python3 -B -m unittest discover -s tools/development_support/tests -q

echo "=== Quality gate module regressions ==="
python3 -B -m unittest discover -s tools/quality_gates/tests -q

echo "=== Targeted Nix store maintenance ==="
python3 -B tests/infrastructure/nix-store-maintenance-test.py
python3 -B tests/infrastructure/nix-store-maintenance-boundary-test.py

echo "=== Development environment contracts ==="
python3 -B tests/infrastructure/development-environment-test.py
python3 -B tests/infrastructure/development-environment-boundary-test.py
