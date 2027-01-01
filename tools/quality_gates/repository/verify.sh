#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

echo "=== GitHub Actions validation ==="

if [[ -d .github/workflows ]] &&
    [[ -n "$(find .github/workflows -maxdepth 1 -type f \
        \( -name '*.yml' -o -name '*.yaml' \) -print -quit)" ]]; then
    actionlint
else
    echo "SKIP: No GitHub Actions workflows found."
fi
