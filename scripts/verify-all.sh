#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

baseline=""

if (($# == 2)) && [[ "$1" == --baseline && -n "$2" ]]; then
    baseline="$2"
elif (($# != 0)); then
    echo "ERROR: Invalid qualification option" >&2
    exit 2
fi

# shellcheck source=scripts/lib/quality-gates.sh
source "$ROOT/scripts/lib/quality-gates.sh"

run_quality_gates "$ROOT" execute_quality_gate "$baseline"
