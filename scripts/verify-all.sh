#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

local_test_cache=false

if (($# > 0)); then
    if (($# != 1)) || [[ "$1" != "--local-test-cache" ]]; then
        echo "ERROR: Invalid qualification option" >&2
        exit 2
    fi

    local_test_cache=true
fi

export GOTOOLCHAIN=local
test "$(go env GOVERSION)" = "go1.26.12"
test "$(go env CGO_ENABLED)" = "1"

checks=(
    verify-infrastructure.sh
    verify-formatting.sh
    verify-code.sh
    verify-tests.sh
    verify-security.sh
    verify-documentation.sh
)

started_at=$SECONDS

for check in "${checks[@]}"; do
    printf '\n=== Running %s ===\n\n' "$check"

    check_started_at=$SECONDS

    if [[ "$local_test_cache" == true && "$check" == verify-tests.sh ]]; then
        python3 -B "$ROOT/scripts/qualification/cache_gate.py"
        continue
    fi

    "$ROOT/scripts/$check"

    printf '\nPASS: %s (%ds)\n' \
        "$check" "$((SECONDS - check_started_at))"
done

printf '\nAll %d quality gates passed in %ds.\n' \
    "${#checks[@]}" "$((SECONDS - started_at))"
