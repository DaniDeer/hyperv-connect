#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

bash "$ROOT/tools/quality_gates/development_tooling/verify-toolchain.sh"
bash "$ROOT/tools/quality_gates/development_tooling/verify-regressions.sh"
bash "$ROOT/tools/quality_gates/development_tooling/verify-environment.sh"
