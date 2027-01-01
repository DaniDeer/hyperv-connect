#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

if (($# != 0)); then
    echo "ERROR: Invalid cached qualification option" >&2
    exit 2
fi

# shellcheck source=scripts/lib/quality-gates.sh
source "$ROOT/scripts/lib/quality-gates.sh"

execute_cached_quality_gate() {
    local root="$1"
    local check="$2"
    local script="$3"
    local policy="$4"
    local gate

    if [[ "$policy" == local &&
        "$check" == verify-tests.sh &&
        "$script" == scripts/verify-tests.sh ]]; then
        python3 -B -m tools.qualification_cache.gate
    elif [[ "$policy" == local &&
        "$check" != verify-tests.sh &&
        -f "$root/qualification-cache.toml" &&
        -f "$root/tools/qualification_cache/generic_gate.py" ]]; then
        gate="${check#verify-}"
        gate="${gate%.sh}"

        python3 -B -m tools.qualification_cache.generic_gate \
            "$gate" "$script"
    else
        execute_quality_gate "$root" "$check" "$script" "$policy"
    fi
}

run_quality_gates "$ROOT" execute_cached_quality_gate
