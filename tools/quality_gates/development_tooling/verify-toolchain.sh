#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== Qualification toolchain regression ==="

bash tests/infrastructure/just-toolchain-test.sh

echo "=== Canonical Just recipe regression ==="

bash tests/infrastructure/just-recipes-test.sh
bash tests/infrastructure/just-development-test.sh
