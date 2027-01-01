#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

bash "$ROOT/tools/quality_gates/infrastructure/nix/verify.sh"
bash "$ROOT/tools/quality_gates/development_tooling/verify.sh"
bash "$ROOT/tools/quality_gates/infrastructure/shell/verify.sh"
bash "$ROOT/tools/quality_gates/infrastructure/acceptance/verify-python.sh"
bash "$ROOT/tools/quality_gates/infrastructure/acceptance/verify-powershell.sh"
bash "$ROOT/tools/quality_gates/repository/verify.sh"

echo "All infrastructure checks passed."
