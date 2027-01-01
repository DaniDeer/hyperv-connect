#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Qualification runner regressions ==="
python3 -B -m unittest discover -s tools/qualification/tests -q

echo "=== Local qualification cache regressions ==="
python3 -B -m unittest discover -s tools/qualification_cache/tests -q

echo "=== Shared development support regressions ==="
python3 -B -m unittest discover -s tools/development_support/tests -q

echo "=== Quality gate module regressions ==="
python3 -B -m unittest discover -s tools/quality_gates/tests -q
